package server

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"
	"unicode/utf16"

	"github.com/wubbl0rz/pxechamp/internal/smb/smbtest"
)

type winImage struct {
	name, kind  string // kind: "Client|de-DE" with its language, else en-US
	arch, build int
	display     string
}

// fakeWIM has the tables of an install.wim and no files.
func fakeWIM(images ...winImage) string {
	b := make([]byte, 208)
	resource := func(offset, size int, flags uint64) []byte {
		r := le.AppendUint64(nil, uint64(size)|flags<<56)
		return le.AppendUint64(le.AppendUint64(r, uint64(offset)), uint64(size))
	}
	copy(b, "MSWIM\x00\x00\x00")
	le.PutUint32(b[20:], 32768)
	le.PutUint16(b[42:], 1)
	var table []byte
	xml := "<WIM>"
	for i, m := range images {
		table = append(append(table, resource(0, 8, 2)...), make([]byte, 26)...)
		kind, language, ok := strings.Cut(m.kind, "|")
		if !ok {
			language = "en-US"
		}
		xml += fmt.Sprintf(`<IMAGE INDEX="%d"><NAME>%s</NAME><DISPLAYNAME>%s</DISPLAYNAME><WINDOWS><ARCH>%d</ARCH><INSTALLATIONTYPE>%s</INSTALLATIONTYPE><VERSION><BUILD>%d</BUILD></VERSION><LANGUAGES><DEFAULT>%s</DEFAULT></LANGUAGES></WINDOWS></IMAGE>`, i+1, m.name, m.display, m.arch, kind, m.build, language)
	}
	text := []byte{0xff, 0xfe}
	for _, u := range utf16.Encode([]rune(xml + "</WIM>")) {
		text = binary.LittleEndian.AppendUint16(text, u)
	}
	copy(b[48:], resource(208, len(table), 0))
	copy(b[72:], resource(208+len(table), len(text), 0))
	return string(b) + string(table) + string(text)
}

func winFiles(install string, more ...string) map[string]string {
	files := map[string]string{"boot/bcd": "bcd", "boot/boot.sdi": "sdi", "sources/boot.wim": "boot image", "setup.exe": "MZ setup", "sources/install.wim": install}
	for _, m := range more {
		files[m] = "x"
	}
	return files
}

func TestWindowsISO(t *testing.T) {
	pro := func(name string, build int) string { return fakeWIM(winImage{name, "Client", 9, build, ""}) }
	for _, c := range []struct {
		file, install string
		more          []string
		name, says    string
		editions      []string
	}{
		{"Win11_25H2_English_x64.iso", fakeWIM(winImage{"Windows 11 Home", "Client", 9, 26200, ""}, winImage{"Windows 11 Pro", "Client", 9, 26200, ""}), nil,
			"Windows 11 25H2", "Should start with UEFI and TPM 2.0 · needs about 4 GB of RAM", []string{"Home", "Pro"}},
		{"de_windows_10.iso", fakeWIM(winImage{"Windows Setup Media", "", 9, 19041, ""}, winImage{"Microsoft Windows PE (x64)", "WindowsPE", 9, 19041, ""}, winImage{"Windows 10 Pro", "Client", 9, 19041, ""}), nil,
			"Windows 10 19041", "Should start with BIOS and UEFI · needs about 4 GB of RAM", []string{"Pro"}},
		{"server.iso", fakeWIM(winImage{"Windows Server 2022 SERVERSTANDARDCORE", "Server Core", 9, 20348, ""}, winImage{"Windows Server 2022 SERVERSTANDARD", "Server", 9, 20348, "Windows Server 2022 Standard (Desktop Experience)"}), nil,
			"Windows Server 2022", "Should start with BIOS and UEFI · needs about 4 GB of RAM", []string{"SERVERSTANDARDCORE", "Standard (Desktop Experience)"}},
		{"a.iso", fakeWIM(winImage{"Windows 11 Pro", "Client", 12, 26100, ""}), nil, "", noARM, nil},
		{"a.iso", fakeWIM(winImage{"Windows 10 Pro", "Client", 0, 19041, ""}), nil, "", "Can't start this Windows: only the one for 64-bit PCs works.", nil},
		{"a.iso", pro("Windows 7 PROFESSIONAL", 7601), nil, "", "Can't start this Windows: only Windows 10, 11 and Server 2016 or newer work.", nil},
		{"a.iso", pro("Windows 10 Pro", 19041), []string{"sources/install.swm"}, "", "Can't start this Windows: its install file is split into parts.", nil},
		{"a.iso", "no wim", nil, "", "Can't start this Windows: not a WIM file.", nil},
		{"a.iso", fakeWIM(), nil, "", "Can't start this Windows: there is none in its install file.", nil},
	} {
		var info isoInfo
		info.inspect(isoOf(winFiles(c.install, c.more...)), c.file, 1<<30)
		if info.verdict() != c.says || c.name != "" && info.Name != c.name {
			t.Errorf("%s: %q %q", c.file, info.Name, info.verdict())
		}
		if strings.HasPrefix(c.name, "Windows 10") && info.Same != "windows-10-pro" {
			t.Errorf("%s: same is %q", c.file, info.Same)
		}
		if info.Windows != nil && !slices.Equal(info.Windows.Editions, c.editions) {
			t.Errorf("%s: editions %q", c.file, info.Windows.Editions)
		}
	}
}

// Of several editions in an ISO somebody has to pick one, and what cannot install by itself does not offer it.
func TestWindowsISOUnattended(t *testing.T) {
	ts := newTestApp(t)
	home, pro := winImage{"Windows 11 Home", "Client|de-DE", 9, 26100, ""}, winImage{"Windows 11 Pro", "Client|de-DE", 9, 26100, ""}
	french, server := winImage{"Windows 11 Pro French", "Client|fr-FR", 9, 26100, ""}, winImage{"Windows Server 2025 SERVERSTANDARD", "Server|en-US", 9, 26100, ""}
	for _, c := range []struct {
		install, image, keymap string
		unattends              bool
	}{
		{fakeWIM(home, pro), "", "de", true},
		{fakeWIM(home, french), "", "", true}, // of which language?
		{fakeWIM(home, pro, server), "", "de", true},
		{fakeWIM(server, pro), "Windows Server 2025 SERVERSTANDARD", "", true},
		{fakeWIM(pro), "Windows 11 Pro", "de", true},
		{fakeWIM(pro, pro), "", "de", false},                                                        // which one?
		{fakeWIM(winImage{"Windows 11 Pro", "Client|", 9, 26100, ""}), "Windows 11 Pro", "", false}, // of no language
		{fakeWIM(winImage{"Windows 10 Pro", "Client", 9, 10240, ""}), "Windows 10 Pro", "", false},
	} {
		img := fstest.MapFS{}
		for name, text := range winFiles(c.install) {
			img[name] = &fstest.MapFile{Data: []byte(text)}
		}
		info := isoInfo{}
		info.inspectWindows(img, "win.iso")
		e := &Entry{ID: "iso-win", Name: info.Name, Windows: true, iso: &isoFile{info: &info}}
		if e.unattends() != c.unattends {
			t.Errorf("%q: unattended is %v", info.Windows.Editions, e.unattends())
		}
		ts.app.share.isos = map[string]fs.FS{e.shareName(""): img}
		o := installOffer{}
		if err := ts.app.winOffer(httptest.NewRequest("POST", "/", nil), mac1, e, &o); err != nil || o.Image != c.image || o.Windows.Keymap != c.keymap {
			t.Errorf("%q: offers %q %+v %v", info.Windows.Editions, o.Image, o.Windows, err)
		}
	}
}

// An ISO with a desktop and a server Windows is the kind that Unattended offers, the first one. Setup has the editions of both.
func TestWindowsISOBoth(t *testing.T) {
	pro, server := winImage{"Windows 11 Pro", "Client", 9, 26200, ""}, winImage{"Windows Server 2025 SERVERSTANDARD", "Server", 9, 26100, ""}
	for _, c := range []struct {
		images []winImage
		name   string
		server bool
		build  int
	}{{[]winImage{pro, server}, "Windows 11 26200", false, 26200}, {[]winImage{server, pro}, "Windows Server 2025", true, 26100}} {
		var info isoInfo
		info.inspect(isoOf(winFiles(fakeWIM(c.images...))), "a.iso", 1<<30)
		e := &Entry{ID: "iso-a", Windows: true, iso: &isoFile{info: &info}}
		if info.Name != c.name || info.Server != c.server || e.isWindows11() == c.server || slices.Contains(info.Arch, "bios") != c.server || info.Windows.Build != c.build || len(info.Windows.Editions) != 2 {
			t.Errorf("%s: %+v %+v", c.name, info, info.Windows)
		}
	}
}

// The names on the page are translated, but Pro is the one that is picked in each language.
func TestWindowsOfferFrench(t *testing.T) {
	ts := newTestApp(t)
	install := fakeWIM(winImage{"Windows 11 Home", "Client", 9, 26100, "Windows 11 Famille"}, winImage{"Windows 11 Pro", "Client", 9, 26100, "Windows 11 Professionnel"})
	e := ts.app.upd.entry("windows-11-pro")
	img := fstest.MapFS{}
	for name, text := range winFiles(install) {
		img[name] = &fstest.MapFile{Data: []byte(text)}
	}
	ts.app.share.isos = map[string]fs.FS{e.shareName(ts.app.about.Data): img}
	o := installOffer{}
	if err := ts.app.winOffer(httptest.NewRequest("POST", "/", nil), mac1, e, &o); err != nil || o.Image != "Windows 11 Pro" || o.system(o.Image).Label != "Windows 11 Professionnel" {
		t.Errorf("offers %q of %v: %v", o.Image, o.Systems, err)
	}
}

// An ISO of a Windows gets a share of its own while the server runs, and those who are connected stay so.
func TestWindowsISOShare(t *testing.T) {
	ts, addr := withWindows(t, false)
	c := ts.loggedIn(t)
	ts.app.syncShare()
	first, err := mount(t, addr, ts.app.share.password, share2025)
	if err != nil {
		t.Fatal(err)
	}

	go ts.app.isos.run()
	files := map[string]string{}
	for name, text := range winFiles(fakeWIM(winImage{"Windows 10 Pro", "Client", 9, 19041, ""})) {
		files["/"+name] = text
	}
	ts.want(t, c, "POST", "/api/isos/w10.iso", string(makeISO(t, files)), 204, "")
	ts.waitState(t, c, `"editions":["Pro"]`)
	ts.app.syncShare()
	id := isoID("w10.iso")
	e := ts.app.upd.entry(id)
	at := "/files/" + id + "/" + e.iso.stamp() + "/"

	setSetting(ts.app.db, "windows_port", "445")
	if menu := ts.menu(t); !strings.Contains(menu, "item "+id+" Windows 10 19041 ${} >\n") || !strings.Contains(menu, at+"sources/boot.wim boot.wim || goto failed\n") {
		t.Fatalf("not in the menu:\n%s", menu)
	}
	setSetting(ts.app.db, "windows_port", "10445")
	if strings.Contains(ts.menu(t), "item "+id) {
		t.Error("Windows 10 is in the menu with another port than 445")
	}
	ts.want(t, c, "GET", "/api/v1/images", "", 200, "needs the Windows share port 445")
	_, port, _ := net.SplitHostPort(addr)
	setSetting(ts.app.db, "windows_port", port) // else the share would start anew
	ts.want(t, http.DefaultClient, "GET", at+"sources/boot.wim", "", 200, "boot image")
	os.MkdirAll(filepath.Join(ts.app.about.Data, driversDir, "card"), 0o755)
	os.WriteFile(filepath.Join(ts.app.about.Data, driversDir, "card", "card.inf"), nil, 0o644)
	ts.want(t, http.DefaultClient, "GET", "/files/"+server2025+"/winpeshl.ini", "", 200, "/InstallDrivers")
	for version, old := range map[string]bool{"19045.3803": true, "26300.1": false} { // of our own entries
		install(t, ts.app.about.Data, "windows-10-pro", version)
		if got := oldWindows(ts.app.windowsBuild(ts.app.upd.entry("windows-10-pro"))); got != old {
			t.Errorf("%s: old is %v", version, got)
		}
	}
	if _, ini := ts.call(t, http.DefaultClient, "GET", at+"winpeshl.ini", ""); !strings.HasSuffix(ini, "cmd.exe, /c X:\\setup.cmd\r\n") {
		t.Errorf("setup of Windows 10, which knows no /InstallDrivers: %s", ini)
	}

	ts.want(t, http.DefaultClient, "GET", at+"pxechamp.cmd", "", 200, `>X:\setup.cmd echo \\127.0.0.1\`+e.shareName("")+"\\setup.exe%args%\r\nexit\r\n:fail")

	// it has the submenu, too, also under another name, and the editions that are in it
	setSetting(ts.app.db, "windows_port", "445")
	alone := id + "/unattended"
	if menu := ts.menu(t); !strings.Contains(menu, "item "+alone+" Unattended\n") || !strings.Contains(menu, at+"unattended/winpeshl.ini winpeshl.ini") {
		t.Errorf("the menu: %s", menu)
	}
	http.Get(ts.URL + "/client/next?platform=efi&mac=" + mac1)
	ts.want(t, c, "PUT", "/api/isos/w10.iso", `{"name":"Our PC"}`, 204, "")
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"`+alone+`"}`, 204, "")
	if got := ts.get(t, "/client/next?platform=efi&mac="+mac1); !strings.Contains(got, "set target "+alone+"\n") {
		t.Errorf("next boot: %s", got)
	}
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"unattended":true`)
	ts.want(t, http.DefaultClient, "GET", at+"unattended/winpeshl.ini", "", 200, "pxechamp-screen.exe, setup")
	ts.want(t, http.DefaultClient, "GET", "/files/"+id+"/00000000/unattended/winpeshl.ini", "", 404, "")
	for _, f := range e.bootInitrds() {
		ts.get(t, at+"unattended/"+f.File)
	}
	ts.get(t, at+"unattended/wimboot")
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"result":"loaded"`)
	setSetting(ts.app.db, "windows_port", port)

	open := func(share *smbtest.Client) string {
		b, err := share.ReadFile("setup.exe")
		if err != nil {
			return err.Error()
		}
		return string(b)
	}
	second, err := mount(t, addr, ts.app.share.password, e.shareName(""))
	if err != nil {
		t.Fatal(err)
	}
	if a, b := open(first), open(second); a != "MZ setup" || b != "MZ setup" {
		t.Errorf("setup.exe: %q and %q", a, b)
	}

	// another ISO in its place: who has the old share gets nothing of the new one
	os.WriteFile(filepath.Join(ts.app.isos.dir, "new"), makeISO(t, files), 0o644)
	os.Rename(filepath.Join(ts.app.isos.dir, "new"), filepath.Join(ts.app.isos.dir, "w10.iso"))
	old := e.shareName("")
	for range 200 {
		if e := ts.app.upd.entry(id); e != nil && e.shareName("") != old {
			break
		}
		ts.app.isos.scan(true)
	}
	ts.app.syncShare()
	if got := open(second); got == "MZ setup" {
		t.Error("the old share serves the new ISO")
	}
	if got := open(first); got != "MZ setup" {
		t.Errorf("the share of the other Windows: %s", got)
	}
}

// TestUnattendedISO: the ISO of a Windows has Setup and Unattended like ours, whatever its name is.
func TestUnattendedISO(t *testing.T) {
	ts, _ := withWindows(t, false)
	c := ts.loggedIn(t)
	go ts.app.isos.run()
	files := map[string]string{}
	for name, text := range winFiles(fakeWIM(winImage{"Windows 11 Home", "Client", 9, 26200, "Windows 11 Home"}, winImage{"Windows 11 Pro", "Client", 9, 26200, "Windows 11 Pro"})) {
		files["/"+name] = text
	}
	ts.want(t, c, "POST", "/api/isos/w11.iso", string(makeISO(t, files)), 204, "")
	ts.waitState(t, c, `"editions":["Home","Pro"]`)
	ts.app.syncShare()
	id := isoID("w11.iso")
	at := "/files/" + id + "/" + ts.app.upd.entry(id).iso.stamp() + "/"

	menu := ts.menu(t)
	for _, want := range []string{"item " + id + "/setup Setup ||\n", "item " + id + "/unattended Unattended ||\n", at + "winpeshl.ini winpeshl.ini", at + "unattended/winpeshl.ini winpeshl.ini"} {
		if !strings.Contains(menu, want) {
			t.Errorf("the menu lacks %q:\n%s", want, menu)
		}
	}
	ts.want(t, http.DefaultClient, "GET", at+"unattended/winpeshl.ini", "", 200, "pxechamp-screen.exe, setup")
	ts.want(t, http.DefaultClient, "GET", at+"unattended/sources/boot.wim", "", 200, "boot image")
	if _, ini := ts.call(t, http.DefaultClient, "GET", at+"winpeshl.ini", ""); strings.Contains(ini, "pxechamp-screen") {
		t.Errorf("Setup: %s", ini)
	}

	for _, name := range []string{"", "Office PC"} {
		if err := ts.app.isos.rename(ts.app.isos.file("w11.iso"), name); err != nil {
			t.Fatal(err)
		}
		http.Get(ts.URL + "/client/next?platform=efi&mac=" + mac1)
		ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"`+id+`/unattended"}`, 204, "")
		if got := ts.get(t, "/client/next?platform=efi&mac="+mac1); !strings.Contains(got, "set target "+id+"/unattended\n") || !strings.Contains(got, "set watch 1\n") {
			t.Errorf("%q: next boot: %s", name, got)
		}
		ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"install":{"state":"starting","percent":0,"unattended":true}`)
	}

	program := ts.get(t, "/client/watcher?windows&mac="+mac1)
	_, config, _ := strings.Cut(program[len(program)-watcherConfig:], " ")
	boot, _, _ := strings.Cut(config, " ")
	ts.machine(t, testToken, url.Values{"new": {"1"}, "boot": {boot}, "firmware": {"uefi"}, "disks": {hex.EncodeToString([]byte("Disk 0|64000000000|QEMU|1\n"))}})
	ts.want(t, c, "GET", "/api/install/"+mac1+"?offer=1", "", 200, `"image":""`) // of two somebody picks one
	if err := ts.app.clients.flush(mac1); err != nil {
		t.Fatal(err)
	}
	if cs, err := newClients(ts.app.db, newEvents()); err != nil || !cs.byMAC[mac1].Unattended {
		t.Errorf("unknown after a restart: %v", err)
	}
	for last, want := range map[int64]bool{1: true, time.Now().Unix() + 60: false} { // it is the same machine as one with another card, which booted something else before or after
		ts.app.clients.mu.Lock()
		cl := *ts.app.clients.byMAC[mac1]
		ts.app.clients.absorb(&cl, &client{MAC: "52:54:00:99:00:09", LastEntry: "Mint", LastAt: last})
		ts.app.clients.mu.Unlock()
		if cl.Unattended != want || (cl.LastEntry == "Mint") == want {
			t.Errorf("last boot of the other at %d: %q %v", last, cl.LastEntry, cl.Unattended)
		}
	}
}

// An image plugin can have an option with the name Unattended, that is no Windows.
func TestUnattendedOption(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	writePlugin(t, ts.app.about.Data, "auto", map[string]string{"vmlinuz": "kernel", "entry.yaml": "name: Auto Linux\ncategory: install\nboot: {kernel: vmlinuz}\noptions: [{name: Normal, default: true}, {name: Unattended, args: auto=1}]\n"})
	ts.app.plugins.scan()
	http.Get(ts.URL + "/client/next?platform=efi&mac=" + mac1)
	ts.get(t, "/client/picked?entry=auto/unattended&mac="+mac1)
	_, got := ts.call(t, c, "GET", "/api/v1/machines", "")
	if !strings.Contains(got, `"label":"Auto Linux · Unattended"`) || strings.Contains(got, `"install":{`) || ts.app.clients.quickInstallBoot(mac1) != 0 {
		t.Errorf("a Linux counts as Windows Unattended: %s", got)
	}
}

// Desktop and server Windows get different questions, so Unattended offers one kind of an ISO that has both.
func TestUnattendedMixedISO(t *testing.T) {
	home, pro := winImage{"Windows 11 Home", "Client", 9, 26200, ""}, winImage{"Windows 11 Pro", "Client", 9, 26200, ""}
	server := winImage{"Windows Server 2025 SERVERSTANDARD", "Server", 9, 26100, ""}
	for name, c := range map[string]struct {
		images []winImage
		want   []string
		server bool
	}{
		"client": {[]winImage{home, pro, server}, []string{home.name, pro.name}, false},
		"server": {[]winImage{server, home, pro}, []string{server.name}, true},
	} {
		w, err := readInstallWIM(isoOf(winFiles(fakeWIM(c.images...))))
		if err != nil {
			t.Fatal(err)
		}
		win := &winInstall{}
		var got []string
		for _, s := range win.systems(w) {
			got = append(got, s.ID)
		}
		if !slices.Equal(got, c.want) || win.Server != c.server {
			t.Errorf("%s first: %q, server %v", name, got, win.Server)
		}
	}
	win := &winInstall{languages: map[string]string{home.name: "en-US", pro.name: "de-DE"}}
	for image, language := range win.languages {
		a := installAnswers{Image: image, Keymap: "us", Disk: "Disk 0"}
		if file, err := a.answerFile(win, testToken); err != nil || !strings.Contains(file, "<UILanguage>"+language+"</UILanguage>") {
			t.Errorf("%s: not in %s: %v", image, language, err)
		}
	}
}
