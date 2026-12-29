package server

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"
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

func TestReadARP(t *testing.T) {
	got := readARP(strings.NewReader(`IP address       HW type     Flags       HW address            Mask     Device
192.168.1.100    0x1         0x2         52:54:00:99:00:02     *        eth0
192.168.1.9      0x1         0x2         52:54:00:99:00:01     *        eth0
192.168.1.10     0x1         0x2         52:54:00:99:00:01     *        eth0
192.168.1.11     0x1         0x0         00:00:00:00:00:00     *        eth0
192.168.1.12     0x1         0x0         52:54:00:99:00:03     *        eth0
172.17.0.2       0x1         0x2         52:54:00:99:00:04     *        docker0
`), "eth0")
	if want := []neighbour{{mac: mac1, ip: "192.168.1.9"}, {mac: mac2, ip: "192.168.1.100"}}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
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
	ts.app.search = func(string, bool) ([]neighbour, *net.IPNet, error) {
		return near, parseNet(t, "10.0.0.0/24"), nil
	}
}

func TestFind(t *testing.T) {
	ts := newTestApp(t)
	c, find := ts.loggedIn(t), "/api/clients/find"
	ts.want(t, http.DefaultClient, "POST", find, "", 401, "")
	ts.want(t, http.DefaultClient, "POST", "/api/clients", `{"mac":"`+mac1+`"}`, 401, "")

	// a dev server sends nothing
	var asked []string
	ts.app.search = func(ifname string, quiet bool) ([]neighbour, *net.IPNet, error) {
		asked = append(asked, fmt.Sprint(ifname, " ", quiet))
		return nil, nil, errors.New("network is down")
	}
	ts.want(t, c, "POST", find, "", 502, "network is down")
	ts.app.about.PXE = true
	ts.want(t, c, "POST", find, "", 502, "network is down")
	if !slices.Equal(asked, []string{"eth0 true", "eth0 false"}) {
		t.Errorf("asked %q", asked)
	}

	ts.finds(t)
	ts.want(t, c, "POST", find, "", 200, `{"devices":[],"network":"10.0.0.0/24"}`)
	ts.finds(t, neighbour{mac2, "10.0.0.100", ""}, neighbour{mac1, "10.0.0.9", "from-dns"})
	ts.want(t, c, "POST", find, "", 200, `{"devices":[{"mac":"`+mac1+`","hostname":"from-dns","ip":"10.0.0.9","maker":"QEMU","last_seen":"`)
	ts.want(t, c, "POST", find, "", 200, `{"mac":"`+mac2+`","hostname":"","ip":"10.0.0.100","maker":"QEMU"`)
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, "[]") // nothing is added by itself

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
	ts.finds(t, neighbour{mac1, "10.0.0.10", "pc-9"})
	ts.want(t, c, "POST", "/api/clients/find", "", 200, `"hostname":"gaming-pc","ip":"10.0.0.10"`)

	// anyone can make up MACs
	cs.mu.Lock()
	defer cs.mu.Unlock()
	cs.devices[mac1].at = time.Now().Add(-time.Hour)
	for i := range maxClients {
		cs.device(fmt.Sprintf("52:54:00:98:%02x:%02x", i>>8, i&255))
	}
	if len(cs.devices) != maxClients || cs.devices[mac1] != nil {
		t.Errorf("%d devices, the oldest is there: %v", len(cs.devices), cs.devices[mac1] != nil)
	}
}

// A machine that was added has its name, its next boot and Turn on before it has ever booted from here.
func TestAddMachine(t *testing.T) {
	ts := withTool(t)
	c, cs := ts.loggedIn(t), ts.app.clients
	events := ts.listen(t, c)
	ts.want(t, c, "POST", "/api/clients", `{"mac":"nas"}`, 422, `"field":"mac"`)
	ts.finds(t, neighbour{mac1, "10.0.0.9", "gaming-pc"})
	ts.want(t, c, "POST", "/api/clients/find", "", 200, mac1)
	ts.want(t, c, "POST", "/api/clients", `{"mac":"525400990001","name":" Living room\n"}`, 204, "")
	waitEvent(t, events, "machine", mac1)
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"mac":"`+mac1+`","hostname":"gaming-pc","ip":"10.0.0.9","arch":""`)
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"name":"Living room","notes":"","macs":[],"added":true,"off":true}`)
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
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"added":true,"off":true,"wake":{`)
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
