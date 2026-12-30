package server

import (
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"
)

func TestMagicPacket(t *testing.T) {
	hw, _ := net.ParseMAC(mac1)
	p := magicPacket(hw)
	if len(p) != 102 || !bytes.Equal(p[:6], []byte{255, 255, 255, 255, 255, 255}) || !bytes.Equal(p[6:], bytes.Repeat(hw, 16)) {
		t.Errorf("% x", p)
	}
}

func TestWake(t *testing.T) {
	ts := withTool(t)
	c, path := ts.loggedIn(t), "/api/v1/machines/"+mac1
	var sent []string
	var fails error
	ts.app.sendWake = func(ifname string, macs ...string) error {
		sent = append(sent, ifname+" "+strings.Join(macs, " "))
		return fails
	}
	ts.want(t, http.DefaultClient, "POST", path+"/wake", "", 401, "")
	ts.want(t, c, "POST", path+"/wake", "", 404, "no machine")
	ts.next(t, mac1, "efi")
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"off":false`)
	ts.want(t, c, "POST", path+"/wake", "", 204, "") // a dev server: nothing goes out
	if sent != nil {
		t.Fatalf("sent %q", sent)
	}

	ts.app.about.PXE = true
	change := func(f func(c *client)) {
		ts.app.clients.mu.Lock()
		defer ts.app.clients.mu.Unlock()
		f(ts.app.clients.byMAC[mac1])
	}
	change(func(c *client) { c.LastSeen, c.woken = time.Now().Add(-time.Hour).Unix(), time.Time{} })
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"off":true}`)
	fails = errors.New("network is down")
	ts.want(t, c, "POST", path+"/wake", "", 502, "network is down")
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"off":true}`)
	fails = nil
	ts.want(t, c, "PUT", path, `{"next":"tool"}`, 204, "")
	ts.want(t, c, "POST", path+"/wake", "", 204, "")
	if want := "eth0 " + mac1; !slices.Equal(sent, []string{want, want}) {
		t.Errorf("sent %q", sent)
	}
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"came":""`)

	hw, _ := net.ParseMAC(mac1)
	asks := func(file string, mods ...dhcpv4.Modifier) {
		req, _ := dhcpv4.NewDiscovery(hw, mods...)
		ts.app.clients.sawDHCP(req, file)
	}
	pxe := dhcpv4.WithOption(dhcpv4.OptClassIdentifier("PXEClient:Arch:00007"))
	asks("", pxe) // not answered, but it is the firmware
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"came":""`)
	asks("")
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"off":false,"wake":{`)
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"came":"disk"`)
	asks("snponly.efi", pxe)
	asks("")
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"came":"network"`)
	if s := ts.next(t, mac1, "efi"); s != noWish+"set target tool\n" {
		t.Errorf("the next boot: %q", s)
	}
	if _, body := ts.call(t, c, "GET", "/api/v1/machines", ""); strings.Contains(body, `"wake"`) {
		t.Errorf("in the menu: %s", body)
	}

	// nothing picked: the menu waits for who turned it on in the browser, once, and not for a script
	const holds = "set hold 600000\n"
	ts.want(t, c, "POST", path+"/wake", "", 204, "")
	if s := ts.next(t, mac1, "efi"); s != noWish+holds {
		t.Errorf("turned on in the browser: %q", s)
	}
	if s := ts.next(t, mac1, "efi"); s != noWish {
		t.Errorf("the start after that: %q", s)
	}
	ts.want(t, withToken(ts.newToken(t, c, `{"name":"script","kind":"control"}`).Token), "POST", path+"/wake", "", 204, "")
	if s := ts.next(t, mac1, "efi"); s != noWish {
		t.Errorf("turned on by a script: %q", s)
	}
	ts.typedLinux(t, mac1, "nas")
	ts.want(t, c, "POST", path+"/wake", "", 409, "is on")
}

// Turn on comes when a machine does not answer twice in a row, while somebody looks at its page.
func TestAsk(t *testing.T) {
	ts := newTestApp(t)
	c, cs, path := ts.loggedIn(t), ts.app.clients, "/api/clients/"+mac1+"/ask"
	var asked []string
	got, fits, fails := "", true, error(nil)
	ts.app.ask = func(ifname, addr string) (string, bool, error) {
		asked = append(asked, ifname+" "+addr)
		return got, fits, fails
	}
	change := func(f func(c *client)) {
		cs.mu.Lock()
		defer cs.mu.Unlock()
		f(cs.byMAC[mac1])
	}
	ask := func(times int) {
		t.Helper()
		for range times {
			change(func(c *client) {
				c.asked = time.Time{}
				if old := time.Now().Add(-2 * linkUp); c.logged.After(old) {
					c.logged, c.LastSeen = old, min(c.LastSeen, old.Unix())
				}
			})
			ts.want(t, c, "POST", path, "", 204, "")
		}
	}
	off := func(what string, want bool) {
		t.Helper()
		if _, body := ts.call(t, c, "GET", "/api/v1/machines", ""); strings.Contains(body, `"off":true`) != want {
			t.Errorf("%s: off is not %v: %s", what, want, body)
		}
	}
	ts.want(t, http.DefaultClient, "POST", path, "", 401, "")
	ts.want(t, c, "POST", path, "", 404, "no machine")
	ts.next(t, mac1, "efi")
	change(func(c *client) { c.IP, c.addr = "10.0.0.9", "" })
	ask(3) // a dev server sends nothing
	ts.app.about.PXE = true
	change(func(c *client) { c.IP = "" })
	ask(3)
	if off("nobody was asked", false); asked != nil {
		t.Fatalf("asked %q", asked)
	}

	change(func(c *client) { c.IP, c.addr = "10.0.0.9", "10.0.0.10" }) // the one it uses now
	ask(1)
	ts.want(t, c, "POST", path, "", 204, "") // another tab, right after it
	if off("silent once", false); !slices.Equal(asked, []string{"eth0 10.0.0.10"}) {
		t.Errorf("asked %q", asked)
	}
	events := ts.listen(t, c)
	ask(1)
	off("silent twice", true)
	waitEvent(t, events, "machine", mac1)
	got = mac1
	ask(1)
	off("it answers", false)
	got = mac2
	ask(2)
	off("something puts its own MAC in place of others", false)
	cs.mu.Lock()
	cs.device(mac2, time.Now()).ip = "10.0.0.1"
	cs.mu.Unlock()
	ask(2)
	off("the same, and it is known at its own address", false)
	cs.mu.Lock()
	cs.devices[mac2].ip = "10.0.0.10"
	cs.mu.Unlock()
	ask(2)
	off("another machine has its address", true)
	change(func(c *client) { c.MACs = []string{mac2} })
	ask(1)
	off("its other network card", false)

	got = ""
	fits = false
	ask(3)
	off("its address is in another network", false)
	fits, fails = true, errors.New("network is down")
	change(func(c *client) { c.asked = time.Time{} })
	ts.want(t, c, "POST", path, "", 502, "network is down")
	fails = nil
	ask(1)
	hw, _ := net.ParseMAC(mac1)
	req, _ := dhcpv4.NewDiscovery(hw)
	cs.sawDHCP(req, "")
	ask(1)
	off("it asked for an address in between", false)

	// not while nobody can answer yet
	ago := time.Now().Add(-time.Minute)
	linux := &pass{HostKey: "x"}
	for _, s := range []struct {
		what string
		set  func(c *client)
		off  bool
	}{
		{"it was turned on", func(c *client) { c.woken = ago }, false},
		{"it starts something", func(c *client) { c.since = ago }, false},
		{"a Linux whose screen has not come yet", func(c *client) { c.since, c.pass = ago, &pass{} }, false},
		{"its Linux has gone", func(c *client) { c.since, c.pass = ago, linux }, true},
		{"its Linux was rebooted", func(c *client) { c.since, c.pass, c.restart = ago, linux, "order" }, false},
		{"it was installed", func(c *client) { c.since, c.pass, c.LastResult = ago, linux, "installed" }, false},
		{"Windows Setup has gone", func(c *client) { c.since, c.pass = ago, &pass{HostKey: "x", Windows: true} }, false},
		{"it is being installed", func(c *client) { c.installer = ago }, false},
	} {
		change(func(c *client) {
			c.woken, c.since, c.installer, c.pass, c.restart, c.LastResult = time.Time{}, time.Time{}, time.Time{}, nil, "", ""
			s.set(c)
		})
		ask(2)
		off(s.what, s.off)
	}

	// an answer is no proof that it is on
	got = mac1
	change(func(c *client) { c.installer, c.LastSeen = time.Time{}, time.Now().Add(-2*quiet).Unix() })
	ask(2)
	off("a network card in standby", true)
	change(func(c *client) { c.Added, c.answered = true, time.Now().Add(-2*quiet) })
	ask(2)
	off("the same of one that was added", true)
	change(func(c *client) { c.answered = time.Now() })
	ask(1)
	off("added, answered just now", false)
	got = ""
	ask(2)
	off("added, gone", true)
	ts.finds(t, neighbour{mac: mac1, ip: "10.0.0.9", at: time.Now().Add(-time.Minute)})
	ts.want(t, c, "GET", "/api/clients/find", "", 200, "") // what the kernel knew before that
	off("added, gone, the search has nothing new", true)
	ts.finds(t, neighbour{mac: mac1, ip: "10.0.0.9", at: time.Now()})
	ts.want(t, c, "POST", "/api/clients/find", "", 200, "")
	off("added, a search has found it", false)

	// Quick install that never comes up counts for an hour, but not as a machine that is on
	for ago, want := range map[time.Duration]bool{8 * time.Minute: false, 12 * time.Minute: true} {
		at := time.Now().Add(-ago)
		change(func(c *client) { c.Added, c.LastSeen, c.since, c.installer = false, at.Unix(), at, at })
		off("Quick install began to start "+ago.String()+" ago", want)
	}
}

// Behind a Wi-Fi repeater each answer has the MAC of that. The connection of a machine in its menu stays.
func TestAskInMenu(t *testing.T) {
	ts := newTestApp(t)
	c, cs := ts.loggedIn(t), ts.app.clients
	ts.app.about.PXE = true
	got := mac2
	ts.app.ask = func(string, string) (string, bool, error) { return got, true, nil }
	ts.next(t, mac1, "efi")
	conn := ts.remote(t, mac1)
	cs.mu.Lock()
	cs.device(mac2, time.Now()).ip = "10.0.0.9" // the worst case: it is known at this address
	cs.mu.Unlock()
	ask := func() {
		cs.mu.Lock()
		o := cs.byMAC[mac1]
		o.asked, o.IP, o.addr, o.logged = time.Time{}, "10.0.0.9", "", time.Now().Add(-2*linkUp)
		cs.mu.Unlock()
		cs.save() // twice a minute: an open menu is no sign of life
		ts.want(t, c, "POST", "/api/clients/"+mac1+"/ask", "", 204, "")
	}
	open := func() bool {
		conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		_, err := io.Copy(io.Discard, conn)
		e, ok := err.(net.Error)
		return ok && e.Timeout()
	}
	for range 3 {
		ask()
	}
	if !open() {
		t.Error("the menu was closed, but somebody answers")
	}
	got = ""
	ask()
	ask()
	if open() {
		t.Error("nobody answers, and the menu is still open")
	}
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"off":true`)
}

// Not for a machine that has just asked for the network, and when that is long enough ago the page learns it at once.
func TestAskStarting(t *testing.T) {
	ts := newTestApp(t)
	c, cs := ts.loggedIn(t), ts.app.clients
	ts.app.about.PXE = true
	ts.app.ask = func(string, string) (string, bool, error) { return "", true, nil }
	hw, _ := net.ParseMAC(mac1)
	req, _ := dhcpv4.NewDiscovery(hw, dhcpv4.WithOption(dhcpv4.OptClassIdentifier("PXEClient:Arch:00007")))
	cs.sawDHCP(req, "snponly.efi")
	ask := func() {
		cs.mu.Lock()
		cs.byMAC[mac1].asked, cs.byMAC[mac1].IP = time.Time{}, "10.0.0.9"
		cs.mu.Unlock()
		ts.want(t, c, "POST", "/api/clients/"+mac1+"/ask", "", 204, "")
	}
	ask()
	ask()
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"off":false`)
	cs.mu.Lock()
	cs.byMAC[mac1].logged = time.Now().Add(-2 * linkUp) // the time runs out between two questions
	cs.mu.Unlock()
	time.Sleep(1200 * time.Millisecond) // the event of the DHCP request is through
	events := ts.listen(t, c)
	ask()
	waitEvent(t, events, "machine", mac1)
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"off":true`)
}
