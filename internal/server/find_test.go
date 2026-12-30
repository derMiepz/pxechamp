package server

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"
	"golang.org/x/sys/unix"
)

func parseNet(t *testing.T, s string) *net.IPNet {
	t.Helper()
	ip, n, err := net.ParseCIDR(s)
	if err != nil {
		t.Fatal(err)
	}
	return &net.IPNet{IP: ip.To4(), Mask: n.Mask}
}

// A large network is searched only around the address of PXEChamp.
func TestSearched(t *testing.T) {
	for _, c := range []struct {
		own, in, first, last string
		hosts                int
	}{
		{"192.168.1.20/24", "192.168.1.0/24", "192.168.1.1", "192.168.1.254", 254},
		{"10.20.31.7/16", "10.20.30.0/23", "10.20.30.1", "10.20.31.254", 510},
		{"255.255.255.253/30", "255.255.255.252/30", "255.255.255.253", "255.255.255.254", 2},
		{"10.0.0.1/31", "10.0.0.0/31", "", "", 0},
		{"10.0.0.1/32", "10.0.0.1/32", "", "", 0},
	} {
		in := searched(parseNet(t, c.own))
		list := hosts(in)
		if in.String() != c.in || len(list) != c.hosts {
			t.Errorf("%s: %s with %d addresses, want %s with %d", c.own, in, len(list), c.in, c.hosts)
		} else if len(list) > 0 && (list[0].String() != c.first || list[len(list)-1].String() != c.last) {
			t.Errorf("%s: from %s to %s, want %s to %s", c.own, list[0], list[len(list)-1], c.first, c.last)
		}
	}
}

// Linux remembers for days who was there once. That is no sign that it is there now.
func TestReadNeighbours(t *testing.T) {
	now := time.Now()
	entry := func(ifindex uint32, state uint16, ip, mac string, seconds uint32) syscall.NetlinkMessage {
		b := binary.NativeEndian.AppendUint32([]byte{unix.AF_INET, 0, 0, 0}, ifindex)
		b = append(binary.NativeEndian.AppendUint16(b, state), 0, 0)
		add := func(kind uint16, v []byte) {
			b = binary.NativeEndian.AppendUint16(b, uint16(4+len(v)))
			b = append(binary.NativeEndian.AppendUint16(b, kind), v...)
			b = append(b, make([]byte, -len(b)&3)...)
		}
		add(unix.NDA_DST, net.ParseIP(ip).To4())
		if hw, err := net.ParseMAC(mac); err == nil {
			add(unix.NDA_LLADDR, hw)
		}
		add(unix.NDA_CACHEINFO, append(binary.NativeEndian.AppendUint32(nil, seconds*100), make([]byte, 12)...))
		return syscall.NetlinkMessage{Header: syscall.NlMsghdr{Type: unix.RTM_NEWNEIGH}, Data: b}
	}
	list := []syscall.NetlinkMessage{
		entry(2, unix.NUD_STALE, "192.168.1.100", mac2, 3600),
		entry(2, unix.NUD_REACHABLE, "192.168.1.9", mac1, 0),
		entry(2, unix.NUD_REACHABLE, "192.168.1.10", mac1, 0),
		entry(2, unix.NUD_INCOMPLETE, "192.168.1.11", "", 0),
		entry(2, unix.NUD_FAILED, "192.168.1.12", "52:54:00:99:00:03", 9),
		entry(3, unix.NUD_DELAY, "172.17.0.2", "52:54:00:99:00:04", 9),
		{Header: syscall.NlMsghdr{Type: unix.NLMSG_DONE}, Data: make([]byte, 4)},
		{Header: syscall.NlMsghdr{Type: unix.RTM_NEWNEIGH}, Data: []byte{2}},
	}
	got, waits := readNeighbours(list, 2, now, now.Add(-5*time.Second))
	if want := []neighbour{{mac: mac1, ip: "192.168.1.9", at: now}, {mac: mac2, ip: "192.168.1.100", at: now.Add(-time.Hour)}}; !slices.Equal(got, want) || waits {
		t.Errorf("got %v, waits %v, want %v", got, waits, want)
	}
	moved := []syscall.NetlinkMessage{entry(2, unix.NUD_STALE, "10.0.0.5", mac1, 3*3600), entry(2, unix.NUD_REACHABLE, "10.0.0.9", mac1, 0)}
	if got, _ := readNeighbours(moved, 2, now, now); len(got) != 1 || got[0].ip != "10.0.0.9" {
		t.Errorf("a machine with a new address: %v", got)
	}
	for _, state := range []uint16{unix.NUD_DELAY, unix.NUD_PROBE} {
		if _, waits := readNeighbours(append(list, entry(2, state, "192.168.1.13", "52:54:00:99:00:05", 60)), 2, now, now.Add(-5*time.Second)); !waits {
			t.Errorf("state %#x: does not wait for the answer", state)
		}
		if _, waits := readNeighbours(append(list, entry(2, state, "192.168.1.13", "52:54:00:99:00:05", 3)), 2, now, now.Add(-5*time.Second)); waits {
			t.Errorf("state %#x: waits for one that has answered", state)
		}
	}
}

func TestTypedMAC(t *testing.T) {
	for typed, want := range map[string]string{
		"52:54:00:99:00:01": mac1, " 52-54-00-99-00-01\n": mac1, "5254.0099.0001": mac1, "525400990001": mac1, "BC2411ABCDEF": "bc:24:11:ab:cd:ef",
		"": "", "nas": "", "52540099000": "", "ffffffffffff": "", "000000000000": "", "01005e000001": "", "52:54:00:99:00:01:02:03": "",
	} {
		if got := typedMAC(typed); got != want {
			t.Errorf("%q: %q, want %q", typed, got, want)
		}
	}
}

// finds lets the search find these.
func (ts *testApp) finds(t *testing.T, near ...neighbour) {
	ts.app.findAt = time.Time{}
	ts.app.search = func(string, bool) ([]neighbour, *net.IPNet, error) {
		return near, parseNet(t, "10.0.0.0/24"), nil
	}
}

func TestFind(t *testing.T) {
	ts := newTestApp(t)
	c, find := ts.loggedIn(t), "/api/clients/find"
	ts.want(t, http.DefaultClient, "POST", find, "", 401, "")
	ts.want(t, http.DefaultClient, "POST", "/api/clients", `{"mac":"`+mac1+`"}`, 401, "")
	ts.want(t, http.DefaultClient, "GET", find, "", 401, "")

	// a dev server sends nothing
	var asked []string
	ts.app.search = func(ifname string, quiet bool) ([]neighbour, *net.IPNet, error) {
		asked = append(asked, fmt.Sprint(ifname, " ", quiet))
		return nil, nil, errors.New("network is down")
	}
	ts.want(t, c, "POST", find, "", 502, "network is down")
	ts.app.about.PXE = true
	ts.want(t, c, "GET", find, "", 502, "network is down") // only a POST sends something
	ts.app.findAt = time.Time{}
	ts.want(t, c, "POST", find, "", 502, "network is down")
	if !slices.Equal(asked, []string{"eth0 true", "eth0 true", "eth0 false"}) {
		t.Errorf("asked %q", asked)
	}

	ts.finds(t)
	ts.want(t, c, "POST", find, "", 200, `"devices":[],"network":"10.0.0.0/24"}`)
	ts.finds(t, neighbour{mac: mac2, ip: "10.0.0.100", at: time.Unix(1800000000, 0)}, neighbour{mac: mac1, ip: "10.0.0.9", hostname: "from-dns", at: time.Now()})
	ts.want(t, c, "POST", find, "", 200, `"devices":[{"mac":"`+mac1+`","hostname":"from-dns","ip":"10.0.0.9","maker":"QEMU","last_seen":"`)
	ts.want(t, c, "POST", find, "", 200, `{"mac":"`+mac2+`","hostname":"","ip":"10.0.0.100","maker":"QEMU","last_seen":"2027-01-15T08:00:00Z"`) // not now
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, "[]")                                                                                     // nothing is added by itself

	ts.next(t, mac1, "efi") // it boots: a machine now
	if _, body := ts.call(t, c, "POST", find, ""); strings.Contains(body, mac1) || !strings.Contains(body, mac2) {
		t.Errorf("a machine is still found: %s", body)
	}
}

// Who asks for an address is known without a search, and what it calls itself goes before the name in the DNS.
func TestHeard(t *testing.T) {
	ts := newTestApp(t)
	c, cs := ts.loggedIn(t), ts.app.clients
	asks := func(mac, host string, mods ...dhcpv4.Modifier) {
		hw, _ := net.ParseMAC(mac)
		req, _ := dhcpv4.New(append(mods, dhcpv4.WithHwAddr(hw), dhcpv4.WithOption(dhcpv4.OptHostName(host)))...)
		cs.sawDHCP(req, "")
	}
	ts.finds(t)
	asks(mac1, "gaming-pc", dhcpv4.WithMessageType(dhcpv4.MessageTypeRequest), dhcpv4.WithOption(dhcpv4.OptRequestedIPAddress(net.IPv4(10, 0, 0, 9))))
	asks(mac2, "<b>x</b>", dhcpv4.WithMessageType(dhcpv4.MessageTypeDiscover), dhcpv4.WithOption(dhcpv4.OptRequestedIPAddress(net.IPv4(10, 0, 0, 5)))) // only a wish
	ts.want(t, c, "POST", "/api/clients/find", "", 200, `"mac":"`+mac1+`","hostname":"gaming-pc","ip":"10.0.0.9"`)
	ts.want(t, c, "POST", "/api/clients/find", "", 200, `"mac":"`+mac2+`","hostname":"","ip":""`)
	ts.finds(t, neighbour{mac: mac1, ip: "10.0.0.10", hostname: "pc-9", at: time.Now()})
	ts.want(t, c, "POST", "/api/clients/find", "", 200, `"hostname":"gaming-pc","ip":"10.0.0.10"`)

	// an old address that the kernel still has does not take the place of the one it has named since
	asks(mac1, "gaming-pc", dhcpv4.WithMessageType(dhcpv4.MessageTypeRequest), dhcpv4.WithOption(dhcpv4.OptRequestedIPAddress(net.IPv4(10, 0, 0, 11))))
	ts.want(t, c, "GET", "/api/clients/find", "", 200, `"hostname":"gaming-pc","ip":"10.0.0.11"`)
	ts.finds(t, neighbour{mac: mac1, ip: "10.0.0.12", at: time.Now()}) // it has answered there since
	ts.want(t, c, "GET", "/api/clients/find", "", 200, `"hostname":"gaming-pc","ip":"10.0.0.12"`)

	// anyone can make up MACs
	cs.mu.Lock()
	defer cs.mu.Unlock()
	cs.devices[mac1].at = time.Now().Add(-time.Hour)
	for i := range maxDevices {
		cs.device(fmt.Sprintf("52:54:00:98:%02x:%02x", i>>8, i&255), time.Now())
	}
	if len(cs.devices) != maxDevices || cs.devices[mac1] != nil {
		t.Errorf("%d devices, the oldest is there: %v", len(cs.devices), cs.devices[mac1] != nil)
	}
}

// What is likely a PC comes first, and only what is certain gets a word.
func TestKinds(t *testing.T) {
	ts := newTestApp(t)
	c, cs := ts.loggedIn(t), ts.app.clients
	for mac, class := range map[string]string{
		"bc:24:11:00:00:07": "PXEClient:Arch:00011:UNDI:003000",
		"3c:5a:b4:00:00:03": "MSFT 5.0",
		"3c:5a:b4:00:00:05": "android-dhcp-14",
		"3c:5a:b4:00:00:06": "MSFT 5.0 XBOX",
	} {
		hw, _ := net.ParseMAC(mac)
		req, _ := dhcpv4.New(dhcpv4.WithHwAddr(hw), dhcpv4.WithOption(dhcpv4.OptClassIdentifier(class)))
		cs.sawDHCP(req, "")
	}
	ts.finds(t, neighbour{mac: "bc:24:11:00:00:01", ip: "10.0.0.1", router: true}, neighbour{mac: "da:a1:19:00:00:02", ip: "10.0.0.2"},
		neighbour{mac: "3c:5a:b4:00:00:03", ip: "10.0.0.3"}, neighbour{mac: "bc:24:11:00:00:04", ip: "10.0.0.4"}, neighbour{mac: "3c:5a:b4:00:00:05", ip: "10.0.0.5"},
		neighbour{mac: "3c:5a:b4:00:00:06", ip: "10.0.0.6"}, neighbour{mac: "bc:24:11:00:00:07", ip: "10.0.0.7"})
	_, body := ts.call(t, c, "GET", "/api/clients/find", "")
	var got struct{ Devices []deviceJSON }
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	list := ""
	for _, d := range got.Devices {
		list += strings.TrimPrefix(d.IP, "10.0.0.") + d.Kind + " "
	}
	if want := "7netboot 3windows 4 6 2random 5android 1router "; list != want {
		t.Errorf("got %s, want %s", list, want)
	}
}

// The addresses in here go to no public DNS server, also not by way of systemd-resolved.
func TestPrivateDNS(t *testing.T) {
	dir := t.TempDir()
	conf, resolved := filepath.Join(dir, "resolv.conf"), filepath.Join(dir, "resolved")
	for _, c := range []struct{ conf, resolved, want string }{
		{"# home\nsearch lan\nnameserver 192.168.1.1\n", "", "192.168.1.1"},
		{"nameserver 1.1.1.1\nnameserver 2606:4700:4700::1111\nnameserver 100.100.100.100\n", "", ""},
		{"nameserver 9.9.9.9\nnameserver fd00::1\n", "", "fd00::1"},
		{"nameserver fe80::1%eth0", "", "fe80::1%eth0"},
		{"nameserver 127.0.0.1\n", "", "127.0.0.1"},
		{"nameserver 127.0.0.53\n", "nameserver 8.8.8.8\n", ""},
		{"nameserver 127.0.0.53\n", "nameserver 8.8.8.8\nnameserver 10.0.0.1\n", "10.0.0.1"},
		{"nameserver 127.0.0.53\n", "nameserver 127.0.0.53\n", ""},
		{"nameserver 127.0.0.11\n", "", ""},
		{"nameserver\nnameserver x\n", "", ""},
	} {
		os.WriteFile(conf, []byte(c.conf), 0o600)
		os.WriteFile(resolved, []byte(c.resolved), 0o600)
		if got := privateDNS(conf, resolved); got != c.want {
			t.Errorf("%q, %q: %q, want %q", c.conf, c.resolved, got, c.want)
		}
	}
	if got := privateDNS(filepath.Join(dir, "none"), resolved); got != "" {
		t.Errorf("no file: %q", got)
	}
}

func TestGateway(t *testing.T) {
	hex := func(a, b, c, d byte) string {
		return fmt.Sprintf("%08X", binary.NativeEndian.Uint32([]byte{a, b, c, d}))
	}
	routes := "Iface\tDestination\tGateway\tFlags\nwlan0\t00000000\t" + hex(10, 0, 0, 1) + "\t0003\neth0\t" + hex(192, 168, 1, 0) + "\t00000000\t0001\neth0\t00000000\t" + hex(192, 168, 1, 254) + "\t0003\n"
	for ifname, want := range map[string]string{"eth0": "192.168.1.254", "wlan0": "10.0.0.1", "eth1": ""} {
		if got := gateway(routes, ifname); got != want {
			t.Errorf("%s: %q, want %q", ifname, got, want)
		}
	}
}

// A machine that was added has its name, its next boot and Turn on before it has ever booted from here.
func TestAddMachine(t *testing.T) {
	ts := withTool(t)
	c, cs := ts.loggedIn(t), ts.app.clients
	events := ts.listen(t, c)
	ts.want(t, c, "POST", "/api/clients", `{"mac":"nas"}`, 422, `"field":"mac"`)
	ts.finds(t, neighbour{mac: mac1, ip: "10.0.0.9", hostname: "gaming-pc", at: time.Now()})
	ts.want(t, c, "POST", "/api/clients/find", "", 200, mac1)
	ts.want(t, c, "POST", "/api/clients", `{"mac":"525400990001","name":" Living room\n"}`, 204, "")
	waitEvent(t, events, "machine", mac1)
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"mac":"`+mac1+`","hostname":"gaming-pc","ip":"10.0.0.9","arch":""`)
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"name":"Living room","notes":"","macs":[],"added":true,"off":false}`) // it has just answered
	cs.mu.Lock()
	cs.byMAC[mac1].answered = time.Now().Add(-2 * quiet)
	cs.mu.Unlock()
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"added":true,"off":true}`)
	ts.want(t, c, "POST", "/api/clients", `{"mac":"`+mac1+`"}`, 422, "Living room is in the list already")

	again, err := newClients(ts.app.db, ts.app.upd.ev)
	if err != nil {
		t.Fatal(err)
	}
	if o := again.byMAC[mac1]; o == nil || !o.Added || o.Name != "Living room" {
		t.Errorf("after a restart: %+v", o)
	}

	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"tool"}`, 204, "")
	ts.want(t, c, "POST", "/api/v1/machines/"+mac1+"/wake", "", 204, "")
	hw, _ := net.ParseMAC(mac1)
	req, _ := dhcpv4.NewDiscovery(hw)
	cs.sawDHCP(req, "") // it started from its disk
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"added":true,"off":false,"wake":{`)
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"came":"disk"`)

	cs.sawDHCP(req, "snponly.efi") // the network is first now. The IP comes with the menu, as for all machines
	if _, body := ts.call(t, c, "GET", "/api/v1/machines", ""); strings.Contains(body, `"added"`) || !strings.Contains(body, `"ip":""`) || !strings.Contains(body, "Living room") {
		t.Errorf("it booted: %s", body)
	}
	if s := ts.next(t, mac1, "efi"); s != noWish+"set target tool\n" {
		t.Errorf("the next boot: %q", s)
	}
}

// Made-up MACs do not push out what somebody added.
func TestAddedStays(t *testing.T) {
	ts := newTestApp(t)
	c, cs := ts.loggedIn(t), ts.app.clients
	ts.want(t, c, "POST", "/api/clients", `{"mac":"`+mac1+`"}`, 204, "")
	cs.mu.Lock()
	cs.byMAC[mac1].LastSeen = 1
	for i := range maxClients + 5 {
		cs.seen(fmt.Sprintf("52:54:00:98:%02x:%02x", i>>8, i&255), "")
	}
	if len(cs.byMAC) != maxClients || cs.byMAC[mac1] == nil {
		t.Errorf("%d machines, the added one is there: %v", len(cs.byMAC), cs.byMAC[mac1] != nil)
	}
	for _, o := range cs.byMAC {
		o.Name = "x"
	}
	cs.mu.Unlock()
	ts.want(t, c, "POST", "/api/clients", `{"mac":"`+mac2+`"}`, 409, "no room")
}

// The dialog can be opened and closed as wildly as somebody likes, in many tabs: a search that is young is not sent again.
func TestFindNotTooOften(t *testing.T) {
	ts := newTestApp(t)
	c, find := ts.loggedIn(t), "/api/clients/find"
	ts.app.about.PXE = true
	var sent, at, most atomic.Int32
	own := "10.0.0.2/24"
	ts.app.search = func(_ string, quiet bool) ([]neighbour, *net.IPNet, error) {
		if !quiet {
			sent.Add(1)
			most.Store(max(most.Load(), at.Add(1)))
			time.Sleep(50 * time.Millisecond)
			at.Add(-1)
		}
		return []neighbour{{mac: mac1, ip: "10.0.0.9", at: time.Now()}}, parseNet(t, own), nil
	}
	ago := func(d time.Duration) {
		ts.app.findMu.Lock()
		defer ts.app.findMu.Unlock()
		ts.app.findAt = time.Now().Add(-d)
	}
	many := func(path string) {
		var wg sync.WaitGroup
		for range 20 {
			wg.Go(func() { ts.want(t, c, "POST", path, "", 200, mac1) }) // each gets what is known
		}
		wg.Wait()
	}
	for _, s := range []struct {
		what string
		ago  time.Duration
		path string
		sent int32
	}{
		{"never searched", time.Hour, find, 1},
		{"by itself, 29 seconds later", 29 * time.Second, find, 0},
		{"by itself, 30 seconds later", 30 * time.Second, find, 1},
		{"a click, 9 seconds later", 9 * time.Second, find + "?now=1", 0},
		{"a click, 10 seconds later", 10 * time.Second, find + "?now=1", 1},
		{"by itself, 10 seconds later", 10 * time.Second, find, 0},
	} {
		sent.Store(0)
		ago(s.ago)
		if many(s.path); sent.Load() != s.sent {
			t.Errorf("%s: %d searches, not %d", s.what, sent.Load(), s.sent)
		}
	}
	if most.Load() != 1 {
		t.Errorf("%d searches at the same time", most.Load())
	}
	// a click while a search runs that takes long joins that one
	sent.Store(0)
	ago(time.Hour)
	ts.app.findMu.Lock()
	done := make(chan struct{})
	go func() { ts.want(t, c, "POST", find+"?now=1", "", 200, mac1); close(done) }()
	time.Sleep(100 * time.Millisecond)
	ts.app.findAt, ts.app.findEnd = time.Now().Add(-11*time.Second), time.Now()
	ts.app.findMu.Unlock()
	if <-done; sent.Load() != 0 {
		t.Error("a click while a search ran: one more search")
	}
	ago(20 * time.Second)
	if _, body := ts.call(t, c, "POST", find, ""); !strings.Contains(body, `"again":99`) && !strings.Contains(body, `"again":10000`) {
		t.Errorf("when to ask again: %s", body)
	}
	ts.app.findOn = "eth1" // another network since then
	sent.Store(0)
	ts.want(t, c, "POST", find, "", 200, `"network":"10.0.0.0/24"`)
	own = "10.0.5.2/16"
	ts.want(t, c, "GET", find, "", 200, `"network":"10.0.4.0/23"`)
	if sent.Load() != 1 {
		t.Errorf("another interface: %d searches", sent.Load())
	}
}

// By itself it searches soon after the start, then every 10 minutes, and says so once. What was there once stays in the list.
func TestFindAlways(t *testing.T) {
	ts := newTestApp(t)
	c, cs := ts.loggedIn(t), ts.app.clients
	ts.app.about.PXE = true
	var said bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&said, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	sent, near, fails := 0, []neighbour{{mac: mac1, ip: "10.0.0.9", at: time.Now()}}, error(nil)
	ts.app.search = func(_ string, quiet bool) ([]neighbour, *net.IPNet, error) {
		if !quiet {
			sent++
		}
		return near, parseNet(t, "10.0.0.2/24"), fails
	}
	step := func(what string, ago time.Duration, searches, lines int) {
		t.Helper()
		sent = 0
		said.Reset()
		if ts.app.findAt = time.Now().Add(-ago); ago == 0 {
			ts.app.findAt = time.Time{}
		}
		ts.app.searchIdle()
		if n := strings.Count(said.String(), "find machines"); sent != searches || n != lines {
			t.Errorf("%s: %d searches and %d lines, not %d and %d: %s", what, sent, n, searches, lines, &said)
		}
	}
	step("start", 0, 1, 1)
	step("9 minutes later", 9*time.Minute, 0, 0)
	step("10 minutes later, nothing new", 10*time.Minute, 1, 0)
	near = []neighbour{{mac: mac2, ip: "10.0.0.3", at: time.Now()}}
	step("one has gone, one has come", 10*time.Minute, 1, 1)
	fails = errors.New("network is down")
	step("no network", 10*time.Minute, 1, 1)
	step("still none", 10*time.Minute, 1, 0)
	fails = nil
	step("back", 10*time.Minute, 1, 1)
	ts.app.findOn = "eth1"
	step("another interface", time.Minute, 1, 0)

	// the setting counts at once
	set := func(json string, status int, want string) {
		t.Helper()
		ts.want(t, c, "PUT", "/api/settings", `{"update_time":"04:00","menu_timeout":5,`+json+`}`, status, want)
	}
	set(`"scan_every":29`, 400, "every 30 to 86400 seconds")
	set(`"scan_every":40`, 204, "")
	step("30 seconds later, every 40", 30*time.Second, 0, 0)
	step("40 seconds later, every 40", 40*time.Second, 1, 0)
	set(`"automatic_scan":false`, 204, "") // and keeps the 40
	step("turned off", time.Hour, 0, 0)
	step("turned off, just started", 0, 0, 0)
	ts.want(t, c, "POST", "/api/clients/find", "", 200, mac2)
	if sent != 0 {
		t.Errorf("turned off, a dialog is open: %d searches", sent)
	}
	ts.want(t, c, "POST", "/api/clients/find?now=1", "", 200, mac2)
	if sent != 1 {
		t.Errorf("turned off, a click: %d searches", sent)
	}
	set(`"automatic_scan":true`, 204, "")
	step("on again", time.Minute, 1, 0)

	// both are there without a search, the one that has gone comes last
	cs.mu.Lock()
	cs.devices[mac1].at = time.Now().Add(-time.Hour)
	cs.mu.Unlock()
	sent = 0
	ts.want(t, c, "GET", "/api/clients/find", "", 200, `"devices":[{"mac":"`+mac2)
	ts.want(t, c, "GET", "/api/clients/find", "", 200, `{"mac":"`+mac1)
	if sent != 0 {
		t.Error("a GET has searched")
	}
}

// A network larger than what is searched is worth one warning, at the start and for each other network.
func TestWarnLarge(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	var said bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&said, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	warn := func(ifname, own, want string) {
		t.Helper()
		said.Reset()
		ts.app.warnLarge(ifname, parseNet(t, own))
		if got := said.String(); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%s %s: %q, want %q", ifname, own, got, want)
		}
	}
	warn("eth0", "10.0.5.2/16", "") // a dev server
	ts.app.about.PXE = true
	warn("eth0", "10.0.5.2/24", "")
	warn("eth0", "10.0.5.2/23", "")
	warn("eth0", "10.0.5.2/22", "level=WARN")
	warn("eth0", "10.0.5.9/22", "") // only a new address
	warn("eth1", "10.0.5.2/16", "interface=eth1 network=10.0.0.0/16 searched=10.0.4.0/23")
	warn("eth0", "10.0.5.2/24", "")
	warn("eth1", "10.0.5.2/16", "level=WARN")

	// by the setting: lo has a /8
	ts.app.startPXE = func(string, net.IP, string) (func(), error) { return func() {}, nil }
	said.Reset()
	for range 2 {
		ts.want(t, c, "PUT", "/api/settings", `{"update_time":"04:00","menu_timeout":5,"interface":"lo"}`, 204, "")
		ts.app.followAddress()
	}
	if n := strings.Count(said.String(), "network=127.0.0.0/8 searched=127.0.0.0/23"); n != 1 {
		t.Errorf("%d warnings for lo: %s", n, &said)
	}
}

func BenchmarkDeviceNoRoom(b *testing.B) {
	cs := &clients{devices: map[string]*device{}}
	for i := 0; b.Loop(); i++ {
		if i == 0 {
			for j := range maxDevices {
				cs.device(fmt.Sprintf("52:54:00:98:%02x:%02x", j>>8, j&255), time.Unix(int64(j), 0))
			}
		}
		cs.device(fmt.Sprintf("52:54:01:%02x:%02x:%02x", i>>16&255, i>>8&255, i&255), time.Unix(int64(maxDevices+i), 0))
	}
}
