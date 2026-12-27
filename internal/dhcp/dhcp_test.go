package dhcp

import (
	"net"
	"testing"

	"github.com/insomniacslk/dhcp/dhcpv4"
	"github.com/insomniacslk/dhcp/iana"
)

func TestProxyReply(t *testing.T) {
	ip, router := net.IPv4(10, 99, 0, 2), net.IPv4(10, 99, 0, 1)
	base := "http://10.99.0.2"
	ipxeOpt := dhcpv4.WithOption(dhcpv4.OptGeneric(dhcpv4.GenericOptionCode(175), []byte{1}))
	ipxeUser := dhcpv4.WithOption(dhcpv4.OptGeneric(dhcpv4.OptionUserClassInformation, []byte("iPXE")))
	tests := []struct {
		name string
		mt   dhcpv4.MessageType
		mods []dhcpv4.Modifier
		want string // boot file, "" = no answer
	}{
		{"bios", dhcpv4.MessageTypeDiscover, []dhcpv4.Modifier{pxe(), arch(iana.INTEL_X86PC)}, "undionly.kpxe"},
		{"uefi bc", dhcpv4.MessageTypeDiscover, []dhcpv4.Modifier{pxe(), arch(iana.EFI_BC)}, "snponly.efi"},
		{"uefi x64 on 4011", dhcpv4.MessageTypeRequest, []dhcpv4.Modifier{pxe(), arch(iana.EFI_X86_64)}, "snponly.efi"},
		{"ipxe option 175", dhcpv4.MessageTypeDiscover, []dhcpv4.Modifier{pxe(), arch(iana.INTEL_X86PC), ipxeOpt}, base + "/boot.ipxe"},
		{"ipxe user class", dhcpv4.MessageTypeDiscover, []dhcpv4.Modifier{pxe(), arch(iana.EFI_X86_64), ipxeUser}, base + "/boot.ipxe"},
		{"arm64", dhcpv4.MessageTypeDiscover, []dhcpv4.Modifier{pxe(), arch(iana.EFI_ARM64)}, ""},
		{"no arch", dhcpv4.MessageTypeDiscover, []dhcpv4.Modifier{pxe()}, ""},
		{"not pxe", dhcpv4.MessageTypeDiscover, []dhcpv4.Modifier{arch(iana.INTEL_X86PC)}, ""},
		{"request to router", dhcpv4.MessageTypeRequest, []dhcpv4.Modifier{pxe(), arch(iana.INTEL_X86PC), dhcpv4.WithOption(dhcpv4.OptServerIdentifier(router))}, ""},
		{"release", dhcpv4.MessageTypeRelease, []dhcpv4.Modifier{pxe(), arch(iana.INTEL_X86PC)}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := dhcpv4.New(append(tt.mods, dhcpv4.WithMessageType(tt.mt),
				dhcpv4.WithHwAddr(net.HardwareAddr{0x52, 0x54, 0, 0x99, 0, 1}),
				dhcpv4.WithOption(dhcpv4.OptGeneric(dhcpv4.OptionClientMachineIdentifier, []byte{0, 1, 2, 3})))...)
			if err != nil {
				t.Fatal(err)
			}
			resp := proxyReply(req, ip, base, "snponly.efi")
			if tt.want == "" {
				if resp != nil {
					t.Fatalf("answered with %q, want no answer", resp.BootFileName)
				}
				return
			}
			if resp == nil {
				t.Fatal("no answer")
			}
			wantMT := dhcpv4.MessageTypeOffer
			if tt.mt == dhcpv4.MessageTypeRequest {
				wantMT = dhcpv4.MessageTypeAck
			}
			switch {
			case resp.BootFileName != tt.want:
				t.Errorf("file %q, want %q", resp.BootFileName, tt.want)
			case resp.MessageType() != wantMT:
				t.Errorf("type %s, want %s", resp.MessageType(), wantMT)
			case !resp.YourIPAddr.IsUnspecified():
				t.Errorf("yiaddr %s, want 0.0.0.0", resp.YourIPAddr)
			case !resp.ServerIPAddr.Equal(ip) || !resp.ServerIdentifier().Equal(ip):
				t.Errorf("siaddr %s, server id %s, want %s", resp.ServerIPAddr, resp.ServerIdentifier(), ip)
			case resp.ClassIdentifier() != "PXEClient":
				t.Errorf("class %q", resp.ClassIdentifier())
			case string(resp.Options.Get(dhcpv4.OptionVendorSpecificInformation)) != "\x06\x01\x08\xff":
				t.Errorf("option 43 %x", resp.Options.Get(dhcpv4.OptionVendorSpecificInformation))
			case len(resp.Options.Get(dhcpv4.OptionClientMachineIdentifier)) != 4:
				t.Error("option 97 not copied")
			case resp.TransactionID != req.TransactionID:
				t.Error("xid not copied")
			}
		})
	}
}

func pxe() dhcpv4.Modifier {
	return dhcpv4.WithOption(dhcpv4.OptClassIdentifier("PXEClient:Arch:00000:UNDI:002001"))
}

func arch(a iana.Arch) dhcpv4.Modifier {
	return dhcpv4.WithOption(dhcpv4.OptClientArch(a))
}

func TestReplyTo(t *testing.T) {
	peer := &net.UDPAddr{IP: net.IPv4(10, 99, 0, 100), Port: 4011}
	for _, c := range []struct {
		port  int
		relay net.IP
		want  string
	}{{4011, net.IPv4zero, "10.99.0.100:4011"}, {67, net.IPv4zero, "255.255.255.255:68"}, {67, net.IPv4(10, 5, 0, 1), "10.5.0.1:67"}} {
		req, _ := dhcpv4.New(dhcpv4.WithGatewayIP(c.relay))
		if got := replyTo(c.port, peer, req).String(); got != c.want {
			t.Errorf("port %d, relay %s: %s, want %s", c.port, c.relay, got, c.want)
		}
	}
}
