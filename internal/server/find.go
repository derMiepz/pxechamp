package server

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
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
	"strconv"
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

	searchEvery = 30 * time.Second // while somebody looks, however many they are and however often they come back
	searchNow   = 10 * time.Second // the button Search
	lately      = 15 * time.Minute // of its kind, who was there since then comes first

	maxDevices = 5000 // anyone in the LAN can make up MACs, and phones have a new one now and then
)

// device is something in the network that is not in the list of machines. Only in memory.
type device struct {
	hostname, ip string
	at           time.Time // when it was there last
	class        string    // what it says in its DHCP requests about its system
	router       bool
}

// makers of PCs and of what is in them. ASUS makes routers, too, and HP printers: this only sorts, nobody gets to read it.
var pcMakers = regexp.MustCompile(`(?i)^(acer$|asrock|asus|biostar|clevo|compal info|compulab|dell|elitegroup|framework|fujitsu|gigabyte|hp|hpe|intel|lcfc|lenovo|microsoft|msi|parallels|pcs systemtechnik|pegatron|proxmox|qemu|quanta computer|realtek|shuttle|supermicro|vmware|wistron)\b`)

// kind tells what is certain about a device ("" = nothing), and its place in the list: likely PCs come first.
func (d *device) kind(mac, maker string) (string, int) {
	hw, _ := net.ParseMAC(mac)
	switch {
	case strings.HasPrefix(d.class, "PXEClient"), strings.HasPrefix(d.class, "HTTPClient"):
		return "netboot", 0
	case d.router:
		return "router", 5
	case d.class == "MSFT 5.0":
		return "windows", 1
	case strings.HasPrefix(d.class, "android-dhcp"):
		return "android", 4
	case maker == "" && len(hw) > 0 && hw[0]&2 != 0: // phones make one up for each Wi-Fi
		return "random", 3
	case pcMakers.MatchString(maker):
		return "", 1
	}
	return "", 2
}

type neighbour struct {
	mac, ip, hostname string
	at                time.Time // when it answered last
	router            bool
}

// device returns what is known of a MAC that was there at this time, a new one is added: when there is no room, for the
// oldest. The caller holds mu.
func (cs *clients) device(mac string, at time.Time) *device {
	d := cs.devices[mac]
	if d == nil {
		if len(cs.devices) >= maxDevices {
			oldest, since := "", time.Time{}
			for m, o := range cs.devices {
				if oldest == "" || o.at.Before(since) {
					oldest, since = m, o.at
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
	d.class = req.ClassIdentifier()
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

// readNeighbours reads the answer of the kernel. Each is there once, with the address where it answered last:
// some routers answer for many, and the kernel keeps the old address of a machine for days.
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
	slices.SortFunc(list, func(a, b neighbour) int { return cmp.Or(b.at.Compare(a.at), compareIP(a.ip, b.ip)) })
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

// gateway reads the address of the router from the routes of the kernel (/proc/net/route), "" = none on this interface.
func gateway(routes, ifname string) string {
	for line := range strings.Lines(routes) {
		f := strings.Fields(line)
		if len(f) < 3 || f[0] != ifname || f[1] != "00000000" {
			continue
		}
		if n, err := strconv.ParseUint(f[2], 16, 32); err == nil && n != 0 {
			return net.IP(binary.NativeEndian.AppendUint32(nil, uint32(n))).String()
		}
	}
	return ""
}

// search looks who is in the network of an interface, and tells which one that is. quiet: sends nothing, so it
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
	routes, _ := os.ReadFile("/proc/net/route")
	router := gateway(string(routes), ifname)
	mark := func(list []neighbour) {
		for i := range list {
			list[i].router = list[i].ip == router
		}
	}
	if quiet {
		list, _, err := neighbours(iface.Index, time.Time{})
		mark(list)
		return list, n, err
	}
	began := time.Now()
	if err := knock(ifname, n.IP, slices.DeleteFunc(hosts(searched(n)), n.IP.Equal)); err != nil {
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
	mark(list)
	lookupNames(list)
	return list, n, nil
}

type deviceJSON struct {
	MAC      string     `json:"mac"`
	Hostname string     `json:"hostname"`
	IP       string     `json:"ip"`
	Maker    string     `json:"maker"`
	LastSeen *time.Time `json:"last_seen"`
	Kind     string     `json:"kind,omitempty"` // netboot (it asked for that), windows, android, random (its MAC), router
	rank     int
}

// warnLarge says when only a part of the network is searched: at the start and for another network, not each time.
func (app *webApp) warnLarge(ifname string, own *net.IPNet) {
	in, all, large := searched(own), &net.IPNet{IP: own.IP.Mask(own.Mask), Mask: own.Mask}, ""
	if !bytes.Equal(in.Mask, own.Mask) && app.about.PXE { // a dev server searches nothing
		large = ifname + " " + in.String()
	}
	if large != "" && large != app.large {
		slog.Warn("only a part of this network is searched for new machines. Others are found when they ask for an address (DHCP), or type their MAC in Add machine",
			"interface", ifname, "network", all, "searched", in)
	}
	app.large = large
}

// automaticScan is the setting Automatic scan, on until somebody turns it off, and how often.
func automaticScan(db *sql.DB) (bool, time.Duration) {
	s, err := strconv.Atoi(settingOr(db, "scan_every", "600"))
	if err != nil {
		s = 600
	}
	return settingOr(db, "automatic_scan", "true") == "true", time.Duration(s) * time.Second
}

// searchAlways searches soon after the start and then again and again, so that Add machine knows who is there when it opens.
// Another interface or another setting counts soon, too.
func (app *webApp) searchAlways() {
	for range time.Tick(5 * time.Second) {
		app.searchIdle()
	}
}

func (app *webApp) searchIdle() {
	on, every := automaticScan(app.db)
	app.findMu.Lock()
	due := on && (app.findOn != app.net.Load().Interface || time.Since(app.findAt) >= every)
	app.findMu.Unlock()
	if due {
		app.look(context.Background(), every)
	}
}

// look notes who is in the network. It searches when that was not done for so long, whoever asked for it; 0: never, it only takes
// what the kernel knows. One that ran while this waited counts, too. again: when the next search for a dialog is due.
func (app *webApp) look(ctx context.Context, least time.Duration) (own *net.IPNet, again time.Duration, err error) {
	n, search := app.net.Load().Interface, false
	if least > 0 {
		came := time.Now()
		app.findMu.Lock()
		defer app.findMu.Unlock()
		if err := ctx.Err(); err != nil { // nobody waits for it any more
			return nil, 0, err
		}
		if search = app.findOn != n || time.Since(app.findAt) >= least && app.findEnd.Before(came); search {
			app.findOn, app.findAt = n, time.Now()
			defer func() { app.findEnd = time.Now() }()
		}
		defer func() { again = max(searchEvery-time.Since(app.findAt), 0) }()
	}
	near, own, err := app.search(n, !search || !app.about.PXE) // a dev server sends nothing into the network
	if err != nil {
		if !search || app.findSaid != err.Error() {
			slog.Error("find machines", "interface", n, "err", err)
		}
		if search {
			app.findSaid = err.Error()
		}
		return nil, 0, err
	}
	cs := app.clients
	cs.mu.Lock()
	for _, o := range near {
		old := cs.devices[o.mac]
		newer := old == nil || old.ip == "" || !o.at.Before(old.at) // else it has said another address since
		d := cs.device(o.mac, o.at)
		if newer {
			d.ip, d.router = o.ip, o.router
		}
		d.hostname = cmp.Or(d.hostname, o.hostname) // what it calls itself is better
		if c := cs.find(o.mac); c != nil {
			cs.answers(c, o.at)
		}
	}
	known := len(cs.devices)
	cs.mu.Unlock()
	if said := fmt.Sprint(n, searched(own), known); search && app.findSaid != said { // not each time
		app.findSaid = said
		slog.Info("find machines", "interface", n, "network", searched(own), "found", len(near), "known", known)
	}
	return own, 0, nil
}

// handleFind lists who was in the network since the start of PXEChamp and is no machine yet. A POST looks for more first, which
// takes some seconds. now=1: somebody clicked. Only that sends something when Automatic scan is off.
func (app *webApp) handleFind(w http.ResponseWriter, r *http.Request) {
	least := time.Duration(0)
	if on, _ := automaticScan(app.db); r.Method == http.MethodPost && r.URL.Query().Has("now") {
		least = searchNow
	} else if r.Method == http.MethodPost && on {
		least = searchEvery
	}
	own, again, err := app.look(r.Context(), least)
	if err != nil {
		problem(w, http.StatusBadGateway, "the network could not be searched: "+err.Error())
		return
	}
	in := searched(own)
	cs, list := app.clients, []deviceJSON{}
	cs.mu.Lock()
	var macs []string
	for mac, d := range cs.devices {
		if cs.find(mac) == nil {
			macs = append(macs, mac)
			list = append(list, deviceJSON{MAC: mac, Hostname: d.hostname, IP: d.ip, LastSeen: unixTime(d.at.Unix())})
		}
	}
	makers := oui.Makers(macs)
	for i := range list {
		l := &list[i]
		l.Maker = makers[l.MAC]
		d := cs.devices[l.MAC]
		l.Kind, l.rank = d.kind(l.MAC, l.Maker)
		if l.rank *= 2; time.Since(d.at) > lately { // of its kind those that are there come first
			l.rank++
		}
	}
	cs.mu.Unlock()
	slices.SortFunc(list, func(a, b deviceJSON) int {
		return cmp.Or(a.rank-b.rank, compareIP(a.IP, b.IP), strings.Compare(a.MAC, b.MAC))
	})
	answer := map[string]any{"network": in.String(), "devices": list}
	if least > 0 { // else nothing was searched
		answer["again"] = again.Milliseconds()
	}
	writeJSON(w, answer)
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
