package server

import (
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"
	"github.com/insomniacslk/dhcp/iana"
)

const mac2 = "52:54:00:99:00:02"

var logDur = regexp.MustCompile(` in [0-9][0-9a-z.]*$`)

// lines returns the log of a machine, "SOURCE text", bad ones with a "!", without how long it took.
func (cs *clients) lines(mac string) []string {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	var s []string
	for _, l := range cs.byMAC[mac].log {
		bad := map[bool]string{true: "!"}[l.Bad]
		s = append(s, l.Source+" "+bad+logDur.ReplaceAllString(l.Text, ""))
	}
	return s
}

func (cs *clients) wantLines(t *testing.T, mac string, want ...string) {
	t.Helper()
	if got := cs.lines(mac); !slices.Equal(got, want) {
		t.Errorf("log of %s:\n%s\nwant\n%s", mac, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// asks sends the DHCP requests of a machine: for a boot file, then for the address ip.
func (cs *clients) asks(mac, ip, file string) {
	hw, _ := net.ParseMAC(mac)
	mods := []dhcpv4.Modifier{dhcpv4.WithHwAddr(hw), pxe(), arch(iana.EFI_X86_64)}
	if strings.HasSuffix(file, "boot.ipxe") {
		mods = append(mods, dhcpv4.WithOption(dhcpv4.OptGeneric(dhcpv4.OptionUserClassInformation, []byte("iPXE"))))
	}
	req, _ := dhcpv4.New(append(mods, dhcpv4.WithMessageType(dhcpv4.MessageTypeDiscover))...)
	cs.sawDHCP(req, file)
	cs.sawDHCP(req, file) // nobody was fast enough
	cs.leases(mac, ip, true)
}

// leases is the request for an address, offered by a server or remembered from last time.
func (cs *clients) leases(mac, ip string, offered bool) {
	hw, _ := net.ParseMAC(mac)
	req, _ := dhcpv4.New(dhcpv4.WithHwAddr(hw), dhcpv4.WithMessageType(dhcpv4.MessageTypeRequest),
		dhcpv4.WithOption(dhcpv4.OptRequestedIPAddress(net.ParseIP(ip))))
	if offered {
		req.UpdateOption(dhcpv4.OptServerIdentifier(net.IPv4(10, 0, 0, 1)))
	}
	cs.sawDHCP(req, "")
}

const (
	efiAsks  = "DHCP UEFI firmware asked for a boot file: snponly.efi"
	ipxeAsks = "DHCP iPXE asked for a boot file: boot.ipxe"
	menuURL  = "http://10.0.0.2/boot.ipxe"
)

func TestBootLog(t *testing.T) {
	ts := withTool(t)
	c := ts.loggedIn(t)
	writeCustom(t, ts.app.about.Data, map[string]string{"uefi-shell/flash.efi": "0123456789"})
	cs, boot := ts.app.clients, ts.app.upd.entry("tool").Boot
	kernel, initrd := boot.Kernel, boot.Initrd[0].File
	get := func(path string, status int) { t.Helper(); ts.want(t, http.DefaultClient, "GET", path, "", status, "") }

	cs.asks(mac1, "127.0.0.1", "snponly.efi")
	cs.sending("127.0.0.1", "TFTP", "snponly.efi", 100, false)(0) // the firmware only wants the size
	cs.sending("127.0.0.1", "TFTP", "snponly.efi", 100, false)(100)
	cs.asks(mac1, "127.0.0.1", menuURL)
	ts.menu(t)
	ts.next(t, mac1, "efi")
	ts.pick(t, "tool")
	get("/files/tool/"+kernel, 200)
	get("/files/tool/"+initrd, 200)
	get("/files/tool/nope", 404)
	get("/custom/uefi-shell/%3Cb%3E%0A", 404)
	get("/custom/uefi-shell/flash.efi", 200)
	for i := range 5 { // sanboot
		req, _ := http.NewRequest("GET", ts.URL+"/files/tool/"+kernel, nil)
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", i*10, i*10+9))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	k, i := filepath.Base(kernel), filepath.Base(initrd)
	time.Sleep(50 * time.Millisecond) // a handler ends after its answer
	cs.wantLines(t, mac1, efiAsks, "TFTP snponly.efi sent, 100 B", ipxeAsks, "MENU Menu loaded", "MENU Menu choice: Tool 1.0",
		"HTTP "+k+" sent, 100 B", "HTTP "+i+" sent, 50 B", "HTTP !nope is missing on the server", "HTTP !<b> is missing on the server",
		"HTTP flash.efi sent, 10 B", "HTTP "+k+": 50 B sent in parts")
	ts.want(t, c, "GET", "/api/v1/machines/"+mac1+"/log", "", 200, `"source":"DHCP","text":"UEFI firmware asked for a boot file: snponly.efi","bad":false}`)
	ts.want(t, c, "GET", "/api/v1/machines/"+mac2+"/log", "", 404, "no machine")
	ts.want(t, ts.browser(), "GET", "/api/v1/machines/"+mac1+"/log", "", 401, "")

	// the machine is reset: a new log, and a file of the boot before does not get into it
	late := cs.sending("127.0.0.1", "HTTP", initrd, 50, false)
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"tool"}`, 204, "")
	setEnabled(ts.app.db, "tool", false)
	cs.asks(mac1, "127.0.0.1", "snponly.efi")
	late(20)
	ts.next(t, mac1, "efi")
	cs.wantLines(t, mac1, efiAsks, "MENU !Next boot skipped: Tool 1.0 is not in the menu")
}

// The network card of a VM is an iPXE itself: a reset looks like a system from the menu that asks
// again, until the menu comes.
func TestBootLogIPXE(t *testing.T) {
	ts := withTool(t)
	cs := ts.app.clients
	boot := func() {
		cs.asks(mac1, "127.0.0.1", menuURL)
		ts.menu(t)
		cs.sending("127.0.0.1", "TFTP", "undionly.kpxe", 9, false)(9)
		cs.asks(mac1, "127.0.0.1", menuURL)
		ts.menu(t)
		ts.next(t, mac1, "pcbios")
		ts.pick(t, "tool")
	}
	want := []string{ipxeAsks, "MENU Menu loaded", "TFTP undionly.kpxe sent, 9 B", ipxeAsks, "MENU Menu loaded", "MENU Menu choice: Tool 1.0"}
	for range 3 {
		boot()
		cs.wantLines(t, mac1, want...)
	}
	cs.asks(mac1, "127.0.0.1", menuURL) // netboot.xyz
	cs.wantLines(t, mac1, append(want, ipxeAsks)...)
	cs.byMAC[mac1].logged = time.Now().Add(-2 * bootPause)
	cs.asks(mac1, "127.0.0.1", menuURL)
	cs.wantLines(t, mac1, ipxeAsks)
}

// A file goes into the log of the machine that has the address now, or into none.
func TestBootLogTwoMachines(t *testing.T) {
	cs := newTestApp(t).app.clients
	send := func(ip, name string) { cs.sending(ip, "HTTP", name, 5, false)(5) }
	var wg sync.WaitGroup
	for i, mac := range []string{mac1, mac2} {
		wg.Go(func() {
			ip := fmt.Sprintf("10.0.0.%d", 11+i)
			cs.asks(mac, ip, "snponly.efi")
			for n := range 20 {
				send(ip, fmt.Sprintf("m%d-%d", i, n))
			}
		})
	}
	wg.Wait()
	for i, mac := range []string{mac1, mac2} {
		l := cs.lines(mac)
		if len(l) != 21 || slices.ContainsFunc(l[1:], func(s string) bool { return !strings.HasPrefix(s, fmt.Sprintf("HTTP m%d-", i)) }) {
			t.Errorf("log of %s: %q", mac, l)
		}
	}

	last := func(mac string) string { l := cs.lines(mac); return l[len(l)-1] }
	cs.leases(mac2, "10.0.0.11", true) // got the address of the other one
	send("10.0.0.11", "second")
	send("10.0.0.12", "nobody")
	cs.leases("52:54:00:99:00:03", "10.0.0.11", true) // not a client
	send("10.0.0.11", "phone")
	if a, b := last(mac1), last(mac2); a != "HTTP m0-19 sent, 5 B" || b != "HTTP second sent, 5 B" {
		t.Errorf("%q, %q", a, b)
	}
	cs.leases(mac1, "10.0.0.11", false) // asks for an old address: it may be refused
	send("10.0.0.11", "unsure")
	if a := last(mac1); a != "HTTP m0-19 sent, 5 B" {
		t.Errorf("%q", a)
	}
}

func TestBootLogLimits(t *testing.T) {
	cs := newTestApp(t).app.clients
	ch, stop := cs.ev.subscribe()
	defer stop()
	cs.asks(mac1, "10.0.0.11", "snponly.efi")
	for i := range 3 * maxLogLines {
		cs.sending("10.0.0.11", "HTTP", fmt.Sprint(i, strings.Repeat("ä", 5000)), -1, false)
	}
	l := cs.lines(mac1)
	if len(l) != maxLogLines || !strings.HasPrefix(l[len(l)-1], "HTTP !299") {
		t.Errorf("%d lines, the last one %.20q", len(l), l[len(l)-1])
	}
	for _, s := range l {
		if len([]rune(s)) > 220 {
			t.Fatalf("a line of %d characters", len([]rune(s)))
		}
	}
	if n := len(ch); n > 2 {
		t.Errorf("%d events at once", n)
	}
	time.Sleep(1100 * time.Millisecond)
	if n := len(ch); n != 2 {
		t.Errorf("%d events, want the first and one for the rest", n)
	}
}

func pxe() dhcpv4.Modifier {
	return dhcpv4.WithOption(dhcpv4.OptClassIdentifier("PXEClient:Arch:00000:UNDI:002001"))
}

func arch(a iana.Arch) dhcpv4.Modifier {
	return dhcpv4.WithOption(dhcpv4.OptClientArch(a))
}
