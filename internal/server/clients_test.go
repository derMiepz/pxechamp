package server

import (
	"database/sql"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"
	"github.com/insomniacslk/dhcp/iana"
)

const (
	mac1   = "52:54:00:99:00:01"
	noWish = "#!ipxe\n"
	// Pixie, before an image loads
	loading = "isset ${scan} && imgfetch --timeout 2000 --name pixie ${server}/loading.png?mac=${netX/mac} && set pixie 1 && console --picture pixie --left 32 --right 232 --top 32 --bottom 32 ||\n"
)

// next asks like the menu does and returns the script, without the line for Pixie (TestLoading).
func (ts *testApp) next(t *testing.T, mac, platform string) string {
	t.Helper()
	status, body := ts.call(t, http.DefaultClient, "GET", "/client/next?mac="+mac+"&platform="+platform, "")
	if status != 200 {
		t.Fatalf("next: %d %s", status, body)
	}
	return strings.Replace(body, loading, "", 1)
}

// withTool is a test app with the entry tool on and installed: a kernel of 100 bytes, an initrd
// of 50 that has a name of its own in the initramfs (like the ISO of Proxmox VE).
func withTool(t *testing.T) *testApp {
	entries, _ := loadEntries("")
	yaml := strings.Replace(toolYAML, "[boot/initrd.img]", "[{file: boot/initrd.img, as: /tool.iso}]", 1)
	ts := newTestApp(t, append(entries, testEntry(t, "http://unused", yaml))...)
	data := ts.app.about.Data
	install(t, data, "tool", "1.0")
	e := ts.app.upd.entry("tool")
	for name, size := range map[string]int{e.Boot.Kernel: 100, e.Boot.Initrd[0].File: 50} {
		p := filepath.Join(data, "entries/tool/1.0", name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, make([]byte, size), 0o644)
	}
	setEnabled(ts.app.db, "tool", true)
	return ts
}

// pick tells the server what was chosen in the menu, like the menu does.
func (ts *testApp) pick(t *testing.T, id string) {
	t.Helper()
	ts.want(t, http.DefaultClient, "GET", "/client/picked?mac="+mac1+"&entry="+id, "", 200, noWish)
}

func TestNextBoot(t *testing.T) {
	ts := withTool(t)
	c := ts.loggedIn(t)
	events := ts.listen(t, c)
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"tool"}`, 404, "no machine")
	if s := ts.next(t, mac1, "pcbios"); s != noWish {
		t.Fatalf("no wish, but %q", s)
	}
	waitEvent(t, events, "machine", mac1)
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"mac":"`+mac1+`","hostname":"","ip":"127.0.0.1","arch":"bios","maker":"QEMU"`)

	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"tool"}`, 204, "")
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"next":{"id":"tool","label":"Tool","problem":""`)
	for range 2 { // a foreign iPXE fetches the menu, chains ours, ours fetches it again
		ts.menu(t)
	}
	if s := ts.next(t, "52:54:00:99:00:02", "pcbios"); s != noWish {
		t.Errorf("another machine got the wish: %q", s)
	}
	if s := ts.next(t, strings.ToUpper(mac1), "pcbios"); s != "#!ipxe\nset target tool\n" {
		t.Errorf("wish: %q", s)
	}
	if !strings.Contains(ts.menu(t), "\n:tool\n") {
		t.Error("the menu has no section tool to go to")
	}
	// used up on disk before it was handed out: a crash now must not install twice
	var next string
	if ts.app.db.QueryRow(`SELECT next FROM clients WHERE mac = ?`, mac1).Scan(&next); next != "" {
		t.Errorf("the database still has the wish %q", next)
	}
	if s := ts.next(t, mac1, "pcbios"); s != noWish {
		t.Errorf("the wish was handed out twice: %q", s)
	}

	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"tool"}`, 204, "")
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":""}`, 204, "")
	if s := ts.next(t, mac1, "pcbios"); s != noWish {
		t.Errorf("the wish was taken back, but %q", s)
	}
}

// Somebody rebooted the machine in the browser and picked nothing: its menu waits, once, and not a day later.
func TestWaitMenu(t *testing.T) {
	ts := withTool(t)
	c := ts.loggedIn(t)
	path := "/api/v1/machines/" + mac1
	ts.want(t, c, "PUT", path, `{"next":"/wait"}`, 404, "")
	reboot := func() {
		t.Helper()
		ts.next(t, mac1, "pcbios")
		conn, _ := ts.typedLinux(t, mac1, "nas")
		ts.want(t, c, "POST", path+"/restart", "", 204, "")
		conn.Close()
		for ts.app.consoles.get(mac1) != nil {
			time.Sleep(10 * time.Millisecond)
		}
	}
	const waits = "#!ipxe\nset hold 600000\n"
	reboot()
	ts.want(t, http.DefaultClient, "GET", "/client/next?mac="+mac1+"&platform=pcbios&now=1", "", 200, noWish)
	if s := ts.next(t, mac1, "pcbios"); s != waits {
		t.Errorf("wait: %q", s)
	}
	ts.want(t, c, "GET", path+"/log", "", 200, "The menu waits")
	if s := ts.next(t, mac1, "pcbios"); s != noWish {
		t.Errorf("it waits twice: %q", s)
	}
	reboot()
	ts.want(t, c, "PUT", path, `{"next":"tool"}`, 204, "") // takes its place
	if s := ts.next(t, mac1, "pcbios"); !strings.HasSuffix(s, "set target tool\n") || strings.Contains(s, "hold") {
		t.Errorf("wish: %q", s)
	}
	if s := ts.next(t, mac1, "pcbios"); s != noWish {
		t.Errorf("after the wish: %q", s)
	}
	reboot()
	ts.app.clients.mu.Lock()
	ts.app.clients.byMAC[mac1].rebooted = time.Now().Add(-time.Hour)
	ts.app.clients.mu.Unlock()
	if s := ts.next(t, mac1, "pcbios"); s != noWish {
		t.Errorf("an hour later: %q", s)
	}
	ts.want(t, c, "PUT", path, `{"next":"/wait"}`, 400, "")
}

// Wishes that cannot come true: refused when set, dropped with the reason when they go bad later.
func TestNextBootProblems(t *testing.T) {
	ts := withTool(t)
	c := ts.loggedIn(t)
	ts.app.upd.add(&Entry{ID: "uefi", Name: "UEFI only", Arch: []string{"efi"}, Script: "exit"})
	setEnabled(ts.app.db, "uefi", true)
	setEnabled(ts.app.db, "cachyos", true)
	ts.next(t, mac1, "pcbios")
	put := func(id string, status int, want string) {
		t.Helper()
		ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"`+id+`"}`, status, want)
	}
	put("clonezilla", 400, "Clonezilla is not in the menu")
	put("cachyos", 400, "CachyOS is not downloaded yet")
	put("uefi", 400, "UEFI only does not boot on BIOS")
	put("nope", 400, "nope is no longer in the menu")

	put("tool", 204, "")
	setEnabled(ts.app.db, "tool", false)
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"problem":"is not in the menu"`)
	if s := ts.next(t, mac1, "pcbios"); s != noWish {
		t.Errorf("tool is not in the menu: %q", s)
	}
	skipped := `"result":"skipped","reason":"Tool is not in the menu"`
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, skipped)
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"next":null`)
	ts.pick(t, "local") // the menu times out: the reason stays
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, skipped)
	ts.next(t, mac1, "pcbios") // the boot after that
	ts.pick(t, "local")
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"last":{"label":"Boot from local disk"`)
	setEnabled(ts.app.db, "tool", true)

	// without the database the wish is not handed out: it could not be used up
	put("tool", 204, "")
	ts.app.db.Exec(`ALTER TABLE clients RENAME TO gone`)
	if s := ts.next(t, mac1, "pcbios"); s != noWish {
		t.Errorf("handed out without saving: %q", s)
	}
	ts.app.db.Exec(`ALTER TABLE gone RENAME TO clients`)
	if s := ts.next(t, mac1, "pcbios"); s == noWish {
		t.Error("the wish is lost")
	}
}

func TestLastBoot(t *testing.T) {
	ts := withTool(t)
	c := ts.loggedIn(t)
	e := ts.app.upd.entry("tool")
	last := func(want string) {
		t.Helper()
		ts.want(t, c, "GET", "/api/v1/machines", "", 200, want)
	}
	ts.next(t, mac1, "efi")
	last(`"last":null`)
	ts.pick(t, "tool")
	last(`"last":{"label":"Tool 1.0"`)
	ts.want(t, c, "GET", "/files/tool/"+e.Boot.Kernel, "", 200, "")
	last(`"result":"loading"`) // the initrd is missing
	ts.want(t, c, "GET", "/files/tool/"+e.Boot.Initrd[0].File, "", 200, "")
	last(`"result":"loaded","reason":""`)

	ts.pick(t, "tool")
	ts.app.clients.served("127.0.0.1", "tool/"+e.Boot.Kernel, 60, 100)
	broken := `"result":"broken","reason":"` + filepath.Base(e.Boot.Kernel) + `: 60 B of 100 B"`
	last(broken)
	ts.pick(t, "local")     // the menu times out: the reason stays
	ts.pick(t, "made%20up") // what is not in the menu changes nothing
	last(broken)

	ts.app.clients.save()
	again, err := newClients(ts.app.db, newEvents())
	if err != nil || again.byMAC[mac1] == nil || again.byMAC[mac1].LastResult != "broken" {
		t.Errorf("after a restart: %+v %v", again, err)
	}
	ts.pick(t, "tool")
	last(`"result":"loading","reason":""`)
}

// With variants only the files of the one picked in the submenu count.
func TestLastBootVariant(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	last := func(want string) {
		t.Helper()
		ts.want(t, c, "GET", "/api/v1/machines", "", 200, want)
	}
	install(t, ts.app.about.Data, "zfsbootmenu", "3.1.0")
	for _, v := range []string{"6.12", "6.18"} {
		dir := filepath.Join(ts.app.about.Data, "entries/zfsbootmenu/3.1.0", v)
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "vmlinuz-bootmenu"), []byte("kernel"), 0o644)
		os.WriteFile(filepath.Join(dir, "initramfs-bootmenu.img"), []byte("initrd"), 0o644)
	}
	setEnabled(ts.app.db, "zfsbootmenu", true)
	ts.next(t, mac1, "efi")
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"zfsbootmenu"}`, 400, "asks which one to start (zfsbootmenu/6.18, zfsbootmenu/6.12)")
	ts.pick(t, "zfsbootmenu")
	last(`"last":{"label":"ZFSBootMenu 3.1.0"`)
	ts.pick(t, "zfsbootmenu/6.12")
	last(`"last":{"label":"ZFSBootMenu 3.1.0 · Linux 6.12"`)
	last(`"result":"loading"`)
	ts.want(t, c, "GET", "/files/zfsbootmenu/6.12/vmlinuz-bootmenu", "", 200, "kernel")
	ts.want(t, c, "GET", "/files/zfsbootmenu/6.18/initramfs-bootmenu.img", "", 200, "initrd")
	last(`"result":"loading"`) // that was the file of another variant
	ts.want(t, c, "GET", "/files/zfsbootmenu/6.12/initramfs-bootmenu.img", "", 200, "initrd")
	last(`"result":"loaded"`)
	ts.pick(t, "zfsbootmenu/5.4")
	last(`Linux 6.12"`)
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"zfsbootmenu/5.4"}`, 400, "no longer in the menu")

	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"variants":[{"id":"zfsbootmenu/6.18","label":"Linux 6.18"},{"id":"zfsbootmenu/6.12","label":"Linux 6.12"}]`)
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"zfsbootmenu/6.12"}`, 204, "")
	if s := ts.next(t, mac1, "efi"); !strings.HasSuffix(s, "\nset target zfsbootmenu/6.12\n") {
		t.Errorf("wish: %q", s)
	}
	last(`"last":{"label":"ZFSBootMenu 3.1.0 · Linux 6.12"`)
	// an update took the kernel away
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"zfsbootmenu/6.12"}`, 204, "")
	os.RemoveAll(filepath.Join(ts.app.about.Data, "entries/zfsbootmenu/3.1.0/6.12"))
	last(`"next":{"id":"zfsbootmenu/6.12","label":"ZFSBootMenu","variant":"Linux 6.12","problem":"is no longer in the menu"}`)
	if s := ts.next(t, mac1, "efi"); s != noWish {
		t.Errorf("a kernel that is gone: %q", s)
	}
	last(`"result":"skipped","reason":"ZFSBootMenu · Linux 6.12 is no longer in the menu"`)
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"zfsbootmenu"}`, 204, "") // the only kernel left: it does not ask
	if _, body := ts.call(t, c, "GET", "/api/v1/images", ""); strings.Contains(body, `"zfsbootmenu/`) {
		t.Error("a single kernel is listed on its own")
	}
}

// An image that is removed is the next boot of no machine any more, also one of its choices.
func TestNextBootTakenBack(t *testing.T) {
	const mac2, mac3 = "52:54:00:99:00:02", "52:54:00:99:00:03"
	ts := withTool(t)
	c, cs := ts.loggedIn(t), ts.app.clients
	setEnabled(ts.app.db, "hwtest", true)
	install(t, ts.app.about.Data, "systemrescue", "13.04")
	for mac, next := range map[string]string{mac1: "hwtest/20-min", mac2: "tool", mac3: "local"} {
		ts.next(t, mac, "efi")
		ts.want(t, c, "PUT", "/api/v1/machines/"+mac, `{"next":"`+next+`"}`, 204, "")
	}
	wishes := func(want ...string) {
		t.Helper()
		again, err := newClients(ts.app.db, newEvents())
		if err != nil {
			t.Fatal(err)
		}
		for i, mac := range []string{mac1, mac2, mac3} {
			if cs.byMAC[mac].Next != want[i] || again.byMAC[mac].Next != want[i] {
				t.Errorf("%s: %q, after a restart %q, want %q", mac, cs.byMAC[mac].Next, again.byMAC[mac].Next, want[i])
			}
		}
	}
	ts.want(t, c, "PUT", "/api/entries/hwtest", `{"enabled":false}`, 204, "")
	wishes("", "tool", "local")
	ts.want(t, c, "GET", "/api/v1/machines/"+mac1+"/log", "", 200, "Next boot taken back: Hardware test was deleted")
	ts.app.upd.take("tool") // as an ISO whose file is gone
	wishes("", "", "local")
}

// At the start the next boots of images that are not in the menu go, too. One that may be there stays.
func TestNextBootLost(t *testing.T) {
	ts := withTool(t)
	cs, isos := ts.app.clients, ts.app.isos
	for _, name := range []string{"broken.iso", "new.iso"} { // new: nobody has looked into it yet, as after an update of PXEChamp
		os.WriteFile(filepath.Join(isos.dir, name), make([]byte, 100), 0o644)
	}
	isos.scan(false)
	isos.files["broken.iso"].info = &isoInfo{Problem: "x"}
	setEnabled(ts.app.db, "debian-trixie", true) // not downloaded yet
	start := func(want map[string]string) {
		t.Helper()
		macs := map[string]string{}
		for id := range want {
			macs[id] = fmt.Sprintf("52:54:00:99:01:%02x", len(macs))
			cs.byMAC[macs[id]] = &client{MAC: macs[id], Next: id, LastSeen: time.Now().Unix()}
		}
		ts.app.takeBackLost()
		again, err := newClients(ts.app.db, newEvents())
		if err != nil {
			t.Fatal(err)
		}
		for id, text := range want {
			c := cs.byMAC[macs[id]]
			if text == "" {
				if c.Next != id || len(c.log) > 0 {
					t.Errorf("%s: %q, %d lines in the log", id, c.Next, len(c.log))
				}
			} else if c.Next != "" || again.byMAC[c.MAC].Next != "" || len(c.log) != 1 || c.log[0].Text != "Next boot taken back: "+text {
				t.Errorf("%s: %q, %+v", id, c.Next, c.log)
			}
		}
	}
	lost, broken := isoID("lost.iso"), isoID("broken.iso")
	start(map[string]string{"tool": "", "local": "", "debian-trixie/rescue-mode": "", isoID("new.iso"): "",
		"clonezilla": "Clonezilla is not in the menu", "hwtest/2-h": "Hardware test is not in the menu", "my-plugin": "my-plugin is no longer in the menu",
		lost: lost + " is no longer in the menu", broken: broken + " is no longer in the menu"})

	// folders that can not be read: a file is in their place
	isos.dir, ts.app.plugins.dir = filepath.Join(isos.dir, "new.iso"), filepath.Join(isos.dir, "new.iso")
	isos.scan(false)
	ts.app.plugins.scan()
	start(map[string]string{lost: "", "my-plugin": "", "clonezilla": "Clonezilla is not in the menu"})
}

// An option is picked, started and shown by its name, on the files of its image.
func TestOptionBoots(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	clients := func(want string) {
		t.Helper()
		ts.want(t, c, "GET", "/api/v1/machines", "", 200, want)
	}
	install(t, ts.app.about.Data, "systemrescue", "13.04")
	install(t, ts.app.about.Data, "debian-trixie", "13.8")
	setEnabled(ts.app.db, "debian-trixie", true)
	setEnabled(ts.app.db, "hwtest", true)
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"variants":[{"id":"hwtest/1-min","label":"1 min"},{"id":"hwtest/5-min","label":"5 min"}`)
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"advanced":[{"id":"debian-trixie/rescue-mode","label":"Rescue mode"}]`)
	ts.next(t, mac1, "efi")
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"debian-trixie/rescue-mode"}`, 204, "")
	clients(`"next":{"id":"debian-trixie/rescue-mode","label":"Debian Trixie","variant":"Rescue mode","problem":""}`)
	if s := ts.next(t, mac1, "efi"); !strings.HasSuffix(s, "\nset target debian-trixie/rescue-mode\n") {
		t.Errorf("wish: %q", s)
	}
	clients(`"last":{"label":"Debian Trixie 13.8 · Rescue mode"`)
	clients(`"result":"loading"`)
	ts.want(t, c, "GET", "/api/v1/machines/"+mac1+"/log", "", 200, "Next boot: Debian Trixie 13.8 · Rescue mode")
	if files := ts.app.clients.byMAC[mac1].loading; len(files) != 2 || files[0] != "debian-trixie/debian-installer/amd64/linux" {
		t.Errorf("loading %v", files)
	}
	ts.pick(t, "debian-trixie") // starts at once, options or not
	clients(`"last":{"label":"Debian Trixie 13.8"`)
	clients(`"result":"loading"`)
	ts.pick(t, "hwtest") // the submenu comes first
	clients(`"last":{"label":"Hardware test"`)
	clients(`"result":""`)
	ts.pick(t, "hwtest/20-min")
	clients(`"last":{"label":"Hardware test · 20 min"`)

	// a next boot from before Proxmox VE asked is skipped, nobody would answer; the option starts
	install(t, ts.app.about.Data, "proxmox", "9.1-1")
	setEnabled(ts.app.db, "proxmox", true)
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"variants":[{"id":"proxmox/graphical-installer","label":"Graphical installer"},{"id":"proxmox/terminal-installer","label":"Terminal installer"}]`)
	ts.app.clients.byMAC[mac1].Next = "proxmox"
	if s := ts.next(t, mac1, "efi"); s != noWish {
		t.Errorf("proxmox: %q", s)
	}
	clients(`"result":"skipped","reason":"Proxmox VE asks which one to start (proxmox/graphical-installer, proxmox/terminal-installer)"`)
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"proxmox/terminal-installer"}`, 204, "")
	if s, files := ts.next(t, mac1, "efi"), ts.app.clients.byMAC[mac1].loading; !strings.HasPrefix(s, "#!ipxe\nset watch 1\n") || !strings.HasSuffix(s, "\nset target proxmox/terminal-installer\n") || len(files) != 3 {
		t.Errorf("proxmox/terminal-installer: %q, loading %v", s, files)
	}

	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"hwtest/2-h"}`, 400, "no longer in the menu")
	ts.app.clients.byMAC[mac1].Next = "hwtest/2-h" // from an older version
	clients(`"next":{"id":"hwtest/2-h","label":"Hardware test","variant":"2-h","problem":"is no longer in the menu"}`)
	if s := ts.next(t, mac1, "efi"); s != noWish {
		t.Errorf("an option that is gone: %q", s)
	}
	clients(`"result":"skipped","reason":"Hardware test · 2-h is no longer in the menu"`)
}

// What a client sends never reaches the script or the list as it is, and nobody without a login
// changes anything.
func TestClientsUntrusted(t *testing.T) {
	ts := newTestApp(t)
	anon := ts.browser()
	for _, mac := range []string{"", "x", "52:54:00:99:00", "%0Aset%20target%20local", "ff:ff:ff:ff:ff:ff", "00:00:00:00:00:00", "52:54:00:99:00:01:02:03"} {
		if s := ts.next(t, mac, "efi%0Ashell"); s != noWish {
			t.Errorf("mac %q: %q", mac, s)
		}
	}
	if n := len(ts.app.clients.byMAC); n != 0 {
		t.Errorf("%d clients from bad MACs", n)
	}
	ts.next(t, mac1, "efi%0Ashell")
	for _, r := range [][2]string{{"GET", ""}, {"PUT", "/" + mac1}} {
		ts.want(t, anon, r[0], "/api/v1/machines"+r[1], `{"next":"local"}`, 401, "")
	}
	if cl := ts.app.clients.byMAC[mac1]; cl.Next != "" || cl.Arch != "" {
		t.Errorf("client %+v", cl)
	}

	dhcp := func(mac byte, host, file string) {
		req, _ := dhcpv4.New(dhcpv4.WithHwAddr(net.HardwareAddr{0x52, 0x54, 0, 0x99, 0, mac}), arch(iana.EFI_X86_64), dhcpv4.WithOption(dhcpv4.OptHostName(host)))
		ts.app.clients.sawDHCP(req, file)
	}
	cs := ts.app.clients.byMAC
	dhcp(1, "<b>x</b>", "snponly.efi")
	dhcp(1, "a\nset target local", "")
	if cs[mac1].Hostname != "" || cs[mac1].Arch != "efi" {
		t.Errorf("client %+v", cs[mac1])
	}
	dhcp(1, "nas", "") // the installed system asks for its address
	dhcp(9, "phone", "")
	if cs[mac1].Hostname != "nas" || len(cs) != 1 {
		t.Errorf("client %+v of %d", cs[mac1], len(cs))
	}
}

// A machine stays until somebody removes it, also in the database, where only what changed is written.
func TestClientsStay(t *testing.T) {
	ts := newTestApp(t)
	c, cs := ts.loggedIn(t), ts.app.clients
	const mac2 = "52:54:00:99:00:02"
	ts.next(t, mac1, "efi")
	ts.next(t, mac2, "efi")
	cs.byMAC[mac1].LastSeen = 1
	cs.save()
	ts.app.db.Exec(`UPDATE clients SET hostname = 'untouched' WHERE mac = ?`, mac1)
	ts.next(t, mac2, "efi")
	cs.save()
	stored := func() map[string]*client {
		again, err := newClients(ts.app.db, newEvents())
		if err != nil {
			t.Fatal(err)
		}
		return again.byMAC
	}
	if l := stored(); len(l) != 2 || l[mac1].LastSeen != 1 || l[mac1].Hostname != "untouched" {
		t.Errorf("clients %v", l)
	}
	ts.want(t, ts.browser(), "DELETE", "/api/clients/"+mac1, "", 401, "")
	ts.want(t, c, "DELETE", "/api/clients/"+mac1, "", 204, "")
	ts.want(t, c, "DELETE", "/api/clients/"+mac1, "", 404, "no machine")
	if l := stored(); len(l) != 1 || l[mac2] == nil {
		t.Errorf("clients %v", l)
	}
}

// Made-up MACs push out what never got to the menu, then the oldest machine, never one with a name or a wish.
func TestMaxClients(t *testing.T) {
	cs := newTestApp(t).app.clients
	cs.mu.Lock() // as every caller of seen: tell has a timer that locks it, too
	defer cs.mu.Unlock()
	mac := func(i int) string { return fmt.Sprintf("52:54:00:00:%02x:%02x", i/256, i%256) }
	for i := range maxClients {
		cs.byMAC[mac(i)] = &client{MAC: mac(i), IP: "192.0.2.1", LastSeen: int64(i + 1)}
	}
	cs.byMAC[mac(0)].Next = "local"
	cs.byMAC[mac(1)].Name = "NAS"
	cs.byMAC[mac(500)].IP = ""
	for i, gone := range []string{mac(500), mac(2)} {
		c := cs.seen(fmt.Sprintf("52:54:00:99:00:%02x", i), "")
		if c == nil || len(cs.byMAC) != maxClients || cs.byMAC[gone] != nil || cs.byMAC[mac(0)] == nil || cs.byMAC[mac(1)] == nil {
			t.Fatalf("%d clients, %s is still there", len(cs.byMAC), gone)
		}
		c.IP = "192.0.2.2"
	}
}

// A database with names, a boot log and an update log opens, keeps the picks and loses the logs.
func TestOldDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pxechamp.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE clients (
	mac TEXT PRIMARY KEY, name TEXT NOT NULL, hostname TEXT NOT NULL, ip TEXT NOT NULL, arch TEXT NOT NULL,
	first_seen INT NOT NULL, last_seen INT NOT NULL, next TEXT NOT NULL, next_at INT NOT NULL,
	last_entry TEXT NOT NULL, last_at INT NOT NULL, last_result TEXT NOT NULL);
CREATE TABLE boots (id INTEGER PRIMARY KEY, mac TEXT NOT NULL, at INT NOT NULL, kind TEXT NOT NULL, entry TEXT NOT NULL, detail TEXT NOT NULL);
CREATE INDEX boots_mac ON boots (mac);
CREATE TABLE runs (id INTEGER PRIMARY KEY, entry TEXT NOT NULL, started_at INT NOT NULL, finished_at INT, result TEXT, log TEXT);
CREATE TABLE entries (id TEXT PRIMARY KEY, enabled INT NOT NULL, version TEXT, size INT, installed_at INT, checked_at INT, error TEXT, args TEXT);
INSERT INTO entries (id, enabled, args) VALUES ('quick-install', 1, 'install.keymap=de'), ('grml', 1, 'quiet');
INSERT INTO runs VALUES (1, 'tool', 1, 2, 'installed', 'installed 1.0');
INSERT INTO clients VALUES ('` + mac1 + `', 'NAS', 'nas', '10.0.0.7', 'efi', 1, 2, 'local', 3, 'Tool 1.0', 4, 'loaded'),
	('` + mac2 + `', '', '', '', 'efi', 1, 2, 'quick-install/debian-13', 3, '', 0, ''),
	('52:54:00:99:00:77', '', '', '', 'efi', 1, 2, 'hwtest/info-only', 3, '', 0, '');`)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	for range 2 { // the second time there is nothing to do
		if db, err = openDB(path); err != nil {
			t.Fatal(err)
		}
		if st, err := loadStates(db); err != nil || st["quick-install"].Args != "" || st["grml"].Args != "quiet" {
			t.Errorf("only Quick install has no kernel arguments any more: %v %+v", err, st)
		}
		cs, err := newClients(db, newEvents())
		if err != nil {
			t.Fatal(err)
		}
		if c := cs.byMAC[mac1]; c == nil || c.Hostname != "nas" || c.Next != "local" || c.LastResult != "loaded" {
			t.Errorf("client %+v", c)
		}
		if c := cs.byMAC[mac2]; c == nil || c.Next != "quick-install" {
			t.Errorf("the next boot to a system of Quick install: %+v", c)
		}
		if c := cs.byMAC["52:54:00:99:00:77"]; c == nil || c.Next != "hwinfo" {
			t.Errorf("the next boot to Info only: %+v", c)
		}
		if err := cs.flush(); err != nil {
			t.Error(err)
		}
		for _, table := range []string{"boots", "runs"} {
			if _, err := db.Exec(`SELECT 1 FROM ` + table); err == nil {
				t.Errorf("the table %s is still there", table)
			}
		}
		db.Close()
	}
}
