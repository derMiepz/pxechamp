package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"
	"github.com/wubbl0rz/pxechamp/internal/oui"
	"golang.org/x/sys/unix"
)

// Machines that never booted from here: PXEChamp looks who is in the network, or somebody types a MAC. What it finds
// can be anything, a phone too, so nothing becomes a machine until somebody adds it.

const (
	searchBits = 23              // no more addresses than such a network has: the kernel remembers 1024 neighbours, for all networks together
	perSocket  = 128             // packets that wait for an answer to ARP fill the buffer of their socket
	answersIn  = 2 * time.Second // the kernel asks again after one
	settlesIn  = 9 * time.Second // one that it knows from before it asks only after 5, up to three times
	namesIn    = 2 * time.Second
)

// device is something in the network that is not in the list of machines. Only in memory.
type device struct {
	hostname, ip string
	at           time.Time // when it was there last
}

type neighbour struct {
	mac, ip, hostname string
	at                time.Time // when it answered last
}

// device returns what is known of a MAC that was there at this time, a new one is added: when there is no room, for the
// oldest. The caller holds mu.
func (cs *clients) device(mac string, at time.Time) *device {
	d := cs.devices[mac]
	if d == nil {
		if len(cs.devices) >= maxClients {
			oldest := ""
			for m, o := range cs.devices {
				if oldest == "" || o.at.Before(cs.devices[oldest].at) {
					oldest = m
				}
			}
			delete(cs.devices, oldest)
		}
		d = &device{}
		cs.devices[mac] = d
	}
	if at.After(d.at) {
		d.at = at
	}
	return d
}

// heard notes who asks for an address and is not in the list. The caller holds mu.
func (cs *clients) heard(req *dhcpv4.DHCPv4) {
	mac := parseMAC(req.ClientHWAddr.String())
	if mac == "" {
		return
	}
	d := cs.device(mac, time.Now())
	if h := req.HostName(); hostnameRE.MatchString(h) {
		d.hostname = h
	}
	if ip := req.RequestedIPAddress(); ip != nil && req.MessageType() == dhcpv4.MessageTypeRequest {
		d.ip = ip.String()
	}
}

// answers notes when a machine that was added, and has not booted from here yet, was there. The caller holds mu.
func (cs *clients) answers(c *client, at time.Time) {
	if c.Added && at.After(c.answered) {
		c.answered = at
		cs.tell(c.MAC)
	}
}

// bindTo makes a socket send on this interface only: the address alone does not tell it, Ethernet and Wi-Fi can be in
// the same subnet.
func bindTo(ifname string) func(_, _ string, c syscall.RawConn) error {
	return func(_, _ string, c syscall.RawConn) (err error) {
		if e := c.Control(func(fd uintptr) { err = syscall.BindToDevice(int(fd), ifname) }); e != nil {
			return e
		}
		return err
	}
}

// searched is the part of a network that is searched, mostly all of it.
func searched(n *net.IPNet) *net.IPNet {
	bits, _ := n.Mask.Size()
	mask := net.CIDRMask(max(bits, searchBits), 32)
	return &net.IPNet{IP: n.IP.Mask(mask), Mask: mask}
}

// hosts are the addresses of a network, without its own and that for everyone.
func hosts(n *net.IPNet) (list []net.IP) {
	bits, _ := n.Mask.Size()
	first, count := binary.BigEndian.Uint32(n.IP.To4()), uint32(1)<<(32-bits)
	for i := uint32(1); i+1 < count; i++ {
		list = append(list, binary.BigEndian.AppendUint32(nil, first+i))
	}
	return list
}

// knock sends an empty packet to each address, so that the kernel asks for their MACs (ARP). To ask by itself PXEChamp
// would need more rights.
func knock(ifname string, from net.IP, to []net.IP) error {
	lc, sent := net.ListenConfig{Control: bindTo(ifname)}, 0
	var failed error
	for some := range slices.Chunk(to, perSocket) {
		conn, err := lc.ListenPacket(context.Background(), "udp4", net.JoinHostPort(from.String(), "0"))
		if err != nil {
			return err
		}
		conn.SetWriteDeadline(time.Now().Add(answersIn))
		for _, ip := range some {
			if _, err := conn.WriteTo(nil, &net.UDPAddr{IP: ip, Port: 9}); err != nil { // the port that throws all away
				failed = err
			} else {
				sent++
			}
			time.Sleep(time.Millisecond) // a flood gets lost, above all on Wi-Fi
		}
		defer conn.Close() // what still waits in it goes out
	}
	if sent > 0 {
		return nil
	}
	return failed
}

// neighbours asks the kernel who is known on an interface. waits: it still asks one that has not answered since then,
// which may be gone: without a word the kernel remembers them for days.
func neighbours(ifindex int, since time.Time) (list []neighbour, waits bool, err error) {
	b, err := syscall.NetlinkRIB(unix.RTM_GETNEIGH, unix.AF_INET)
	if err != nil {
		return nil, false, err
	}
	msgs, err := syscall.ParseNetlinkMessage(b)
	if err != nil {
		return nil, false, err
	}
	list, waits = readNeighbours(msgs, ifindex, time.Now(), since)
	return list, waits, nil
}

// readNeighbours reads the answer of the kernel. One that answers for many addresses, like some routers do, is there once.
func readNeighbours(msgs []syscall.NetlinkMessage, ifindex int, now, since time.Time) (list []neighbour, waits bool) {
	for _, m := range msgs {
		// struct ndmsg: family, 3 bytes of nothing, ifindex (4), state (2), flags, type. Then the attributes
		if m.Header.Type != unix.RTM_NEWNEIGH || len(m.Data) < unix.SizeofNdMsg || int(binary.NativeEndian.Uint32(m.Data[4:])) != ifindex {
			continue
		}
		state := binary.NativeEndian.Uint16(m.Data[8:])
		if state&(unix.NUD_INCOMPLETE|unix.NUD_FAILED|unix.NUD_NOARP) != 0 || state == unix.NUD_NONE {
			continue
		}
		var n neighbour
		for b := m.Data[unix.SizeofNdMsg:]; len(b) >= unix.SizeofRtAttr; {
			size := int(binary.NativeEndian.Uint16(b))
			if size < unix.SizeofRtAttr || size > len(b) {
				break
			}
			switch v := b[unix.SizeofRtAttr:size]; binary.NativeEndian.Uint16(b[2:]) {
			case unix.NDA_DST:
				n.ip = net.IP(v).String()
			case unix.NDA_LLADDR:
				n.mac = parseMAC(net.HardwareAddr(v).String())
			case unix.NDA_CACHEINFO: // the first of its numbers: hundredths of a second since the last answer
				if len(v) >= 4 {
					n.at = now.Add(-time.Duration(binary.NativeEndian.Uint32(v)) * 10 * time.Millisecond)
				}
			}
			b = b[min((size+3)&^3, len(b)):]
		}
		if state&(unix.NUD_DELAY|unix.NUD_PROBE) != 0 && n.at.Before(since) {
			waits = true
		}
		if n.mac != "" && n.ip != "" {
			list = append(list, n)
		}
	}
	slices.SortFunc(list, func(a, b neighbour) int { return compareIP(a.ip, b.ip) })
	seen := map[string]bool{}
	return slices.DeleteFunc(list, func(n neighbour) bool {
		again := seen[n.mac]
		seen[n.mac] = true
		return again
	}), waits
}

// compareIP sorts addresses by their numbers, those without one last.
func compareIP(a, b string) int {
	if a == "" || b == "" {
		return cmp.Compare(len(b), len(a))
	}
	return bytes.Compare(net.ParseIP(a), net.ParseIP(b))
}

// privateDNS finds the first DNS server that is in a private network: a public one shall not learn the addresses in here.
// resolved is the file with the servers behind the one of systemd-resolved, which passes all on to them. That of Docker does
// it, too, and nobody tells to whom.
func privateDNS(conf, resolved string) string {
	b, _ := os.ReadFile(conf)
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) < 2 || f[0] != "nameserver" {
			continue
		}
		ip, err := netip.ParseAddr(f[1])
		if err != nil {
			continue
		}
		if s := ip.String(); s == "127.0.0.53" || s == "127.0.0.54" || s == "127.0.0.11" {
			if resolved == "" {
				continue
			}
			if s := privateDNS(resolved, ""); s != "" {
				return s
			}
		} else if ip = ip.Unmap(); ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			return ip.String()
		}
	}
	return ""
}

// lookupNames asks the DNS server for the names: that of a home is mostly the router, which knows them.
func lookupNames(list []neighbour) {
	server := privateDNS("/etc/resolv.conf", "/run/systemd/resolve/resolv.conf")
	if server == "" {
		return
	}
	resolver := net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, network, net.JoinHostPort(server, "53"))
	}}
	ctx, cancel := context.WithTimeout(context.Background(), namesIn)
	defer cancel()
	var wg sync.WaitGroup
	room := make(chan struct{}, 32)
	for i := range list {
		wg.Go(func() {
			room <- struct{}{}
			defer func() { <-room }()
			names, err := resolver.LookupAddr(ctx, list[i].ip)
			if err != nil || len(names) == 0 {
				return
			}
			if name, _, _ := strings.Cut(names[0], "."); hostnameRE.MatchString(name) {
				list[i].hostname = name
			}
		})
	}
	wg.Wait()
}

// search looks who is in the network of an interface, and tells which part of it that was. quiet: sends nothing, so it
// finds only who the kernel knows already.
func search(ifname string, quiet bool) ([]neighbour, *net.IPNet, error) {
	n, err := interfaceNet(ifname)
	if err != nil {
		return nil, nil, err
	}
	iface, err := net.InterfaceByName(ifname)
	if err != nil {
		return nil, nil, err
	}
	in := searched(n)
	if quiet {
		list, _, err := neighbours(iface.Index, time.Time{})
		return list, in, err
	}
	began := time.Now()
	if err := knock(ifname, n.IP, slices.DeleteFunc(hosts(in), n.IP.Equal)); err != nil {
		return nil, nil, err
	}
	time.Sleep(answersIn)
	list, waits, err := neighbours(iface.Index, began)
	for err == nil && waits && time.Since(began) < settlesIn {
		time.Sleep(200 * time.Millisecond)
		list, waits, err = neighbours(iface.Index, began)
	}
	if err != nil {
		return nil, nil, err
	}
	lookupNames(list)
	return list, in, nil
}

type deviceJSON struct {
	MAC      string     `json:"mac"`
	Hostname string     `json:"hostname"`
	IP       string     `json:"ip"`
	Maker    string     `json:"maker"`
	LastSeen *time.Time `json:"last_seen"`
}

// handleFind looks who is in the network now, and lists those that are no machines yet, with those that asked for an
// address since the start of PXEChamp. It takes some seconds.
func (app *webApp) handleFind(w http.ResponseWriter, r *http.Request) {
	app.findMu.Lock()
	defer app.findMu.Unlock()
	if r.Context().Err() != nil { // nobody waits for it any more
		return
	}
	n := app.net.Load().Interface
	near, in, err := app.search(n, !app.about.PXE) // a dev server sends nothing into the network
	if err != nil {
		slog.Error("find machines", "interface", n, "err", err)
		problem(w, http.StatusBadGateway, "the network could not be searched: "+err.Error())
		return
	}
	slog.Info("find machines", "interface", n, "network", in, "found", len(near))
	cs, list := app.clients, []deviceJSON{}
	cs.mu.Lock()
	for _, o := range near {
		d := cs.device(o.mac, o.at)
		d.ip, d.hostname = o.ip, cmp.Or(d.hostname, o.hostname) // what it calls itself is better
		if c := cs.find(o.mac); c != nil {
			cs.answers(c, o.at)
		}
	}
	var macs []string
	for mac, d := range cs.devices {
		if cs.find(mac) == nil {
			macs = append(macs, mac)
			list = append(list, deviceJSON{mac, d.hostname, d.ip, "", unixTime(d.at.Unix())})
		}
	}
	cs.mu.Unlock()
	makers := oui.Makers(macs)
	for i := range list {
		list[i].Maker = makers[list[i].MAC]
	}
	slices.SortFunc(list, func(a, b deviceJSON) int {
		return cmp.Or(compareIP(a.IP, b.IP), strings.Compare(a.MAC, b.MAC))
	})
	writeJSON(w, map[string]any{"network": in.String(), "devices": list})
}

var bareMAC = regexp.MustCompile(`^[0-9A-Fa-f]{12}$`)

// typedMAC is parseMAC for what stands on a sticker, too: without anything between the digits.
func typedMAC(s string) string {
	s = strings.TrimSpace(s)
	if bareMAC.MatchString(s) {
		s = s[:4] + "." + s[4:8] + "." + s[8:]
	}
	return parseMAC(s)
}

// handleAddClient adds a machine that has not booted from here yet.
func (app *webApp) handleAddClient(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MAC  string `json:"mac"`
		Name string `json:"name"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	cs, mac := app.clients, typedMAC(req.MAC)
	cs.mu.Lock()
	defer cs.mu.Unlock()
	var bad fieldErrors
	if mac == "" {
		bad.add("mac", errors.New("enter the MAC of a network card, like 52:54:00:12:34:56"))
	} else if c := cs.find(mac); c != nil {
		bad.add("mac", fmt.Errorf("%s is in the list already", cmp.Or(c.Name, c.Hostname, c.Model, c.MAC)))
	}
	if bad.refused(w) {
		return
	}
	if len(cs.byMAC) >= maxClients && !cs.evict() {
		problem(w, http.StatusConflict, "there is no room for one more machine, delete another one first")
		return
	}
	c := &client{MAC: mac, LastSeen: time.Now().Unix(), profile: profile{Name: plainText(req.Name, 64), Added: true}}
	if d := cs.devices[mac]; d != nil {
		c.Hostname, c.IP, c.answered = d.hostname, d.ip, d.at
	}
	cs.byMAC[mac] = c
	if err := cs.flush(mac); err != nil {
		delete(cs.byMAC, mac)
		internal(w, err)
		return
	}
	cs.tell(mac)
	slog.Info("machine added", "mac", mac, "name", cmp.Or(c.Name, c.Hostname))
	w.WriteHeader(http.StatusNoContent)
}
