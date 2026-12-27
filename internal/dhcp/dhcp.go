// Package dhcp answers PXE clients beside the DHCP server of the network: it tells the boot file, never an address.
package dhcp

import (
	"log/slog"
	"net"
	"strings"

	"github.com/insomniacslk/dhcp/dhcpv4"
	"github.com/insomniacslk/dhcp/dhcpv4/server4"
	"github.com/insomniacslk/dhcp/iana"
)

// New makes a ProxyDHCP server.
// uefi tells the boot file for UEFI. saw gets every request after its answer, with the boot file ("" = no answer).
func New(ifname string, port int, ip net.IP, base string, uefi func() string, saw func(req *dhcpv4.DHCPv4, file string)) (*server4.Server, error) {
	return server4.NewServer(ifname, &net.UDPAddr{Port: port}, func(conn net.PacketConn, peer net.Addr, req *dhcpv4.DHCPv4) {
		resp := proxyReply(req, ip, base, uefi())
		if resp == nil {
			saw(req, "")
			return
		}
		defer saw(req, resp.BootFileName)
		if _, err := conn.WriteTo(resp.ToBytes(), replyTo(port, peer, req)); err != nil {
			slog.Error("dhcp reply", "mac", req.ClientHWAddr.String(), "err", err)
			return
		}
		slog.Info("dhcp", "port", port, "mac", req.ClientHWAddr.String(), "arch", req.ClientArch(), "ipxe", IsIPXE(req), "file", resp.BootFileName)
	})
}

// replyTo is where an answer goes: back to the client on 4011, else to the relay that passed
// the request on, else to everyone (the client has no address yet).
func replyTo(port int, peer net.Addr, req *dhcpv4.DHCPv4) net.Addr {
	switch {
	case port != 67:
		return peer
	case !req.GatewayIPAddr.IsUnspecified():
		return &net.UDPAddr{IP: req.GatewayIPAddr, Port: 67}
	}
	return &net.UDPAddr{IP: net.IPv4bcast, Port: 68}
}

// proxyReply builds the answer to a PXE request, or nil when there is none to give.
func proxyReply(req *dhcpv4.DHCPv4, ip net.IP, base, uefi string) *dhcpv4.DHCPv4 {
	if !strings.HasPrefix(req.ClassIdentifier(), "PXEClient") {
		return nil
	}
	var mt dhcpv4.MessageType
	switch req.MessageType() {
	case dhcpv4.MessageTypeDiscover:
		mt = dhcpv4.MessageTypeOffer
	case dhcpv4.MessageTypeRequest:
		// A REQUEST for the router lease is not ours.
		if sid := req.ServerIdentifier(); sid != nil && !sid.Equal(ip) {
			return nil
		}
		mt = dhcpv4.MessageTypeAck
	default:
		return nil
	}
	file := ""
	if IsIPXE(req) {
		file = base + "/boot.ipxe"
	} else if arch := req.ClientArch(); len(arch) > 0 {
		switch arch[0] {
		case iana.INTEL_X86PC:
			file = "undionly.kpxe"
		case iana.EFI_BC, iana.EFI_X86_64:
			file = uefi
		}
	}
	if file == "" {
		return nil
	}
	resp, err := dhcpv4.NewReplyFromRequest(req,
		dhcpv4.WithMessageType(mt),
		dhcpv4.WithServerIP(ip),
		dhcpv4.WithOption(dhcpv4.OptServerIdentifier(ip)),
		dhcpv4.WithOption(dhcpv4.OptClassIdentifier("PXEClient")),
		// PXE discovery control 8: the boot file is in this packet, no boot server menu.
		dhcpv4.WithOption(dhcpv4.OptGeneric(dhcpv4.OptionVendorSpecificInformation, []byte{6, 1, 8, 255})),
		dhcpv4.WithOptionCopied(req, dhcpv4.OptionClientMachineIdentifier),
	)
	if err != nil {
		return nil
	}
	resp.BootFileName = file
	return resp
}

func IsIPXE(req *dhcpv4.DHCPv4) bool {
	return req.Options.Has(dhcpv4.GenericOptionCode(175)) ||
		strings.Contains(string(req.Options.Get(dhcpv4.OptionUserClassInformation)), "iPXE")
}
