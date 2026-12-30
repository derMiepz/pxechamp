package server

import (
	"bytes"
	"errors"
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

// A machine counts as off 5 minutes after its last word, also one whose Linux showed its screen.
func TestOff(t *testing.T) {
	for _, c := range []struct {
		what  string
		quiet time.Duration
		o     *console
		i     *installNow
		off   bool
	}{
		{"a Linux, just gone", time.Minute, nil, nil, false},
		{"gone for long", 6 * time.Minute, nil, nil, true},
		{"it has a connection", 6 * time.Minute, &console{}, nil, false},
		{"an installation", 6 * time.Minute, nil, &installNow{State: "writing"}, false},
		{"that is through", 6 * time.Minute, nil, &installNow{State: "done"}, true},
	} {
		since := time.Now().Add(-c.quiet)
		if got := (&client{pass: &pass{HostKey: "x"}, since: since, LastSeen: since.Unix()}).off(c.o, c.i); got != c.off {
			t.Errorf("%s: off %v", c.what, got)
		}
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
	// one that has a connection is on, but not when its other end is gone
	is := func(there bool) {
		t.Helper()
		for start := time.Now(); (ts.app.consoles.get(mac1) != nil) != there; time.Sleep(10 * time.Millisecond) {
			if time.Since(start) > 5*time.Second {
				t.Fatalf("a console: not %v", there)
			}
		}
	}
	menu := ts.remote(t, mac1)
	is(true)
	ts.want(t, c, "POST", path+"/wake", "", 409, "is on")
	ts.app.consoles.get(mac1).over.Store(true) // iPXE has started a kernel
	ts.want(t, c, "POST", path+"/wake", "", 204, "")
	change(func(c *client) { c.found = &found{State: "menu"} })
	ts.want(t, c, "POST", path+"/wake", "", 409, "is on")
	change(func(c *client) { c.found = nil })
	menu.Close()
	is(false)
	ts.typedLinux(t, mac1, "nas")
	ts.want(t, c, "POST", path+"/wake", "", 409, "is on")
	o := ts.app.consoles.get(mac1)
	o.mu.Lock()
	o.scr.linux.seen = time.Now().Add(-4 * time.Second)
	o.mu.Unlock()
	ts.want(t, c, "POST", path+"/wake", "", 204, "")
}
