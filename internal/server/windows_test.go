package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wubbl0rz/pxechamp/internal/smb/smbtest"
	"github.com/wubbl0rz/pxechamp/internal/wim"
	"golang.org/x/crypto/ssh"
)

const (
	server2025 = "windows-server-2025"
	share2025  = server2025 + "_26100.1" // of withWindows
)

// TestWimboot pins the binary: windows/README.md names its version and source.
func TestWimboot(t *testing.T) {
	if got := fmt.Sprintf("%x", sha256.Sum256(embedded("windows/wimboot"))); got != "5f067ccdc4d084d5bf77b6c853bd0f8402dfc2b4cd1b103d358993ae97fae8e3" {
		t.Errorf("wimboot has the SHA-256 %s", got)
	}
}

// withWindows is a test app with the Server entry on and installed, on a free port of
// 127.0.0.1. As a folder, its medium is not an ISO but the same files unpacked.
func withWindows(t *testing.T, folder bool) (*testApp, string) {
	ts := newTestApp(t)
	data := ts.app.about.Data
	install(t, data, server2025, "26100.1")
	dir := filepath.Join(data, "entries", server2025, "26100.1")
	iso := testISO(t, dir)
	if folder {
		m, err := openMedium(dir)
		if err != nil {
			t.Fatal(err)
		}
		os.Remove(iso)
		if err := os.CopyFS(dir, m); err != nil {
			t.Fatal(err)
		}
		os.Rename(filepath.Join(dir, "sources/install.wim"), filepath.Join(dir, "sources/install.esd"))
	}
	setEnabled(ts.app.db, server2025, true)
	if err := syncEntries(ts.app.db, data, ts.app.upd.list()); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(l.Addr().String())
	l.Close()
	setSetting(ts.app.db, "windows_port", port)
	ts.app.net.Store(&netInfo{Interface: "lo", IP: "127.0.0.1", base: "http://127.0.0.1"})
	ts.app.about.PXE = true
	t.Cleanup(func() { ts.app.share.listen("", nil) })
	return ts, "127.0.0.1:" + port
}

func mount(t *testing.T, addr, password, share string) (*smbtest.Client, error) {
	t.Helper()
	c, err := smbtest.Mount(addr, "pxechamp", password, share)
	if err == nil {
		t.Cleanup(func() { c.Close() })
	}
	return c, err
}

func TestWindowsBoot(t *testing.T) {
	for _, folder := range []bool{false, true} {
		t.Run(fmt.Sprintf("folder=%v", folder), func(t *testing.T) {
			ts, addr := withWindows(t, folder)
			ts.app.syncShare()
			c := http.DefaultClient
			for path, want := range map[string]string{
				"wimboot": "MZ", "winpeshl.ini": "[LaunchApps]", "boot/bcd": "bcd", "boot/boot.sdi": "sdi", "sources/boot.wim": "boot image",
			} {
				ts.want(t, c, "GET", "/files/"+server2025+"/"+path, "", 200, want)
			}
			ts.want(t, c, "GET", "/files/"+server2025+"/nope", "", 404, "")
			_, cmd := ts.call(t, c, "GET", "/files/"+server2025+"/pxechamp.cmd", "")
			_, port, _ := net.SplitHostPort(addr)
			if want := `net use \\127.0.0.1\` + share2025 + " /tcpport:" + port + " /user:pxechamp " + ts.app.share.password + " >X:\\share.txt 2>&1 && exit\r\n"; !strings.Contains(cmd, want) {
				t.Errorf("pxechamp.cmd lacks %q:\n%s", want, cmd)
			}
			ts.want(t, c, "GET", "/files/"+server2025+"/winpeshl.ini", "", 200, "\\\\127.0.0.1\\"+share2025+"\\setup.exe\r\n")
			menu := ts.menu(t)
			for _, want := range []string{"item " + server2025 + " Windows Server 2025 26100.1 ${} >\n",
				"/pxechamp.cmd pxechamp.cmd || goto failed\n", "/boot/bcd BCD || goto failed\n"} {
				if !strings.Contains(menu, want) {
					t.Errorf("menu lacks %q:\n%s", want, menu)
				}
			}

			share, err := mount(t, addr, ts.app.share.password, share2025)
			if err != nil {
				t.Fatal(err)
			}
			if b, err := share.ReadFile("SETUP.EXE"); err != nil || string(b) != "MZ setup" { // Windows does not mind the case
				t.Errorf("setup.exe on the share: %q %v", b, err)
			}
			if _, _, err := share.Create("new", smbtest.Write, smbtest.NewFile); err == nil {
				t.Error("wrote to the share")
			}
			if _, _, err := share.Create("setup.exe", 0x10000, smbtest.OpenFile); err == nil {
				t.Error("may delete from the share")
			}
			if _, err := mount(t, addr, "wrong", share2025); err == nil {
				t.Error("a wrong password got in")
			}
		})
	}
}

// TestWindowsNext: a next boot and its result, like for every other entry.
func TestWindowsNext(t *testing.T) {
	ts, _ := withWindows(t, false)
	ts.app.syncShare()
	c := ts.loggedIn(t)
	ts.next(t, mac1, "efi")
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"`+server2025+`"}`, 204, "")
	if s := ts.next(t, mac1, "efi"); !strings.Contains(s, "set target "+server2025) {
		t.Errorf("next: %q", s)
	}
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"result":"loading"`)
	for _, f := range append([]string{windowsBoot.Kernel}, "winpeshl.ini", "pxechamp.cmd", driversCab, "boot/bcd", "boot/boot.sdi", "sources/boot.wim") {
		ts.want(t, http.DefaultClient, "GET", "/files/"+server2025+"/"+f, "", 200, "")
	}
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"result":"loaded"`)
}

// TestShareRuns: only while a Windows entry is on and downloaded, and a taken port is said.
func TestShareRuns(t *testing.T) {
	ts, addr := withWindows(t, false)
	c := ts.loggedIn(t)
	listens := func() bool {
		nc, err := net.Dial("tcp", addr)
		if err == nil {
			nc.Close()
		}
		return err == nil
	}
	setEnabled(ts.app.db, server2025, false)
	ts.app.syncShare()
	if listens() {
		t.Error("listens with the entry off")
	}
	setEnabled(ts.app.db, server2025, true)

	l, err := net.Listen("tcp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	ts.app.syncShare()
	ts.want(t, c, "GET", "/api/v1/images", "", 200, "is taken by another program")
	if strings.Contains(ts.menu(t), server2025) {
		t.Error("in the menu without the share")
	}
	ts.next(t, mac1, "efi")
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"`+server2025+`"}`, 400, "needs the Windows share")
	l.Close()
	ts.app.syncShare() // the next try of followShare
	if !listens() || !strings.Contains(ts.menu(t), server2025) {
		t.Error("does not run after the port got free")
	}

	os.Remove(filepath.Join(ts.app.about.Data, "entries", server2025, "current"))
	ts.app.syncShare()
	if listens() {
		t.Error("listens without a download")
	}
}

func TestWindowsAPI(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	path := "/api/entries/" + server2025
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"download_size":8200000000,"note":"180-day evaluation`)
	ts.want(t, c, "PUT", path, `{"args":"quiet"}`, 400, "takes no kernel arguments")
	set := `{"update_time":"04:00","menu_timeout":5,"windows_port":`
	ts.want(t, c, "PUT", "/api/settings", set+"0}", 400, "not 1 to 65535")
	ts.want(t, c, "PUT", "/api/settings", set+"10445}", 204, "")
	ts.want(t, c, "GET", "/api/state", "", 200, `"windows_port":10445`)
}

// TestWindowsESD unpacks testdata/windows.esd, made with "wimlib-imagex --solid" from small files
// of ours and with the images of Microsoft's: setup files, two boot images, Windows.
func TestWindowsESD(t *testing.T) {
	esd, err := os.ReadFile("testdata/windows.esd")
	if err != nil {
		t.Fatal(err)
	}
	u := newTestUpstream(t)
	u.files["/esd"] = esd
	dir := testEntryDir(t, u.URL, "name: Win\nwindows: true\n")
	os.WriteFile(filepath.Join(dir, "tool", "resolve.js"), []byte(fmt.Sprintf(`function resolve() {
		return {version: "1", url: "%s/esd", name: "install.esd", sha256: "%x"};
	}`, u.URL, sha256.Sum256(esd))), 0o644)
	entries, err := loadEntries(dir)
	if err != nil {
		t.Fatal(err)
	}
	data := t.TempDir()
	ctx, stop := context.WithCancel(context.Background())
	_, err = updateEntry(ctx, data, entries[0], func(phase string, done, total int64) {
		if phase == "extracting" {
			stop()
		}
	})
	left, _ := filepath.Glob(filepath.Join(data, "*/*"))
	if !errors.Is(err, context.Canceled) || len(left) > 0 {
		t.Errorf("stopped while unpacking: %v, left %v", err, left)
	}

	defer func(d time.Duration) { reportEvery = d }(reportEvery)
	reportEvery = 0
	var done, total int64
	res, err := updateEntry(context.Background(), data, entries[0], func(phase string, d, size int64) {
		if phase != "extracting" {
			return
		}
		if d < done || d > size || total != 0 && size != total {
			t.Errorf("%d of %d after %d of %d", d, size, done, total)
		}
		done, total = d, size
	})
	if done <= total/2 {
		t.Errorf("ended at %d of %d", done, total)
	}
	if err != nil || res.New != "1" {
		t.Fatalf("%+v %v", res, err)
	}
	m, err := openMedium(filepath.Join(data, "entries/tool/1"))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"setup.exe": "MZ setup", "boot/bcd": "bcd", "sources/lang.ini": "x"} {
		if b, err := fs.ReadFile(m, name); err != nil || string(b) != want {
			t.Errorf("%s: %.20q %v", name, b, err)
		}
	}
	before, err := wim.Open(bytes.NewReader(esd), int64(len(esd)))
	if err != nil {
		t.Fatal(err)
	}
	// it names no build, so it is an old one: its setup must not see the first three images
	for name, want := range map[string][]wim.Image{"sources/boot.wim": before.Images[2:3], "sources/install.esd": before.Images[3:]} {
		b, _ := fs.ReadFile(m, name)
		w, err := wim.Open(bytes.NewReader(b), int64(len(b)))
		if err != nil || len(w.Images) != len(want) || w.Images[0].Name != want[0].Name {
			t.Errorf("%s: %+v %v", name, w, err)
		}
	}
}

// TestWindowsUpdate downloads an ISO: it is kept packed, one without the files is refused, and
// the share changes to the new version.
func TestWindowsUpdate(t *testing.T) {
	u := newTestUpstream(t)
	yaml := "name: Win\nwindows: true\n"
	dir := testEntryDir(t, u.URL, yaml)
	os.WriteFile(filepath.Join(dir, "tool", "resolve.js"), []byte(`function resolve() {
		const v = http.get("`+u.URL+`/version");
		return {version: v, url: "`+u.URL+`/" + v, name: "windows.iso"};
	}`), 0o644)
	entries, err := loadEntries(dir)
	if err != nil {
		t.Fatal(err)
	}
	iso, _ := os.ReadFile(testISO(t, t.TempDir()))
	u.files["/version"], u.files["/1"], u.files["/2"] = []byte("1"), iso, []byte("not an ISO")
	ts := newTestApp(t, entries...)
	run := func() (Result, error) {
		return runUpdate(context.Background(), ts.app.db, ts.app.about.Data, entries[0], func(string, int64, int64) {})
	}
	if res, err := run(); err != nil || res.New != "1" {
		t.Fatalf("%+v %v", res, err)
	}
	files, _ := os.ReadDir(filepath.Join(ts.app.about.Data, "entries/tool/1"))
	if len(files) != 1 || files[0].Name() != isoName {
		t.Errorf("installed %v", files)
	}
	ts.app.share.medium("tool_1")
	u.files["/version"] = []byte("2")
	if res, err := run(); err == nil || res.New != "1" {
		t.Errorf("a broken ISO: %+v %v", res, err)
	}
	u.files["/2"] = iso
	if res, err := run(); err != nil || res.New != "2" {
		t.Errorf("version 2: %+v %v", res, err)
	}
	if _, err := ts.app.share.medium("tool_2"); err != nil || ts.app.share.media["tool"].version != "2" {
		t.Errorf("the share still has %s, %v", ts.app.share.media["tool"].version, err)
	}
}

// TestWindowsShareVersion: an update in the middle of an installation. The setup gets no files of the new version.
func TestWindowsShareVersion(t *testing.T) {
	ts, addr := withWindows(t, false)
	ts.app.syncShare()
	old, err := mount(t, addr, ts.app.share.password, share2025)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := old.ReadFile("setup.exe"); err != nil || string(b) != "MZ setup" {
		t.Fatalf("before: %q %v", b, err)
	}
	install(t, ts.app.about.Data, server2025, "26100.2")
	testISO(t, filepath.Join(ts.app.about.Data, "entries", server2025, "26100.2"))
	ts.app.syncShare()
	if b, err := old.ReadFile("setup.exe"); err == nil {
		t.Errorf("the old share has %q of the new version", b)
	}
	now, err := mount(t, addr, ts.app.share.password, server2025+"_26100.2")
	if err != nil {
		t.Fatal(err)
	}
	if b, err := now.ReadFile("setup.exe"); err != nil || string(b) != "MZ setup" {
		t.Errorf("the new share: %q %v", b, err)
	}
}

// TestWindowsScreen: Windows Setup gets the program for its screen, and is no Linux to log in to.
func TestWindowsScreen(t *testing.T) {
	ts, _ := withWindows(t, false)
	ts.app.syncShare()
	c := ts.loggedIn(t)
	http.Get(ts.URL + "/client/next?platform=efi&mac=" + mac1)
	picked, file := "/client/picked?entry="+server2025+"/setup&mac="+mac1, "/client/watcher?windows&mac="+mac1
	if got := ts.get(t, picked); !strings.Contains(got, "set watch 1\n") {
		t.Fatalf("picked: %q", got)
	}
	if menu := ts.menu(t); !strings.Contains(menu, "--name pxechamp-screen.exe ${server}/client/watcher?mac=${netX/mac}&windows pxechamp-screen.exe ||\n") {
		t.Errorf("the menu does not load the program:\n%s", menu)
	}
	b := []byte(ts.get(t, file))
	ts.want(t, http.DefaultClient, "GET", file, "", 404, "") // once
	addr, rest, _ := strings.Cut(strings.TrimRight(string(b[len(b)-watcherConfig:]), "\x00"), " ")
	token, line, _ := strings.Cut(rest, " ")
	own, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if string(b[:2]) != "MZ" || "http://"+addr != ts.URL || err != nil {
		t.Fatalf("the program: %q, %q %v", b[:2], addr, err)
	}
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"seen":false,"here":false,"windows":true}`)
	ch := ts.linux(t, token, own, newHostKey(t))
	if ch == nil {
		t.Fatal("no connection")
	}
	binary.Write(ch, binary.LittleEndian, []uint8{'S', 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	for range 100 {
		if ts.app.consoles.linux()[mac1] != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	con := ts.app.consoles.linux()[mac1]
	if con == nil || con.scr.linux.Login != nil || ts.app.sshOn != nil {
		t.Fatal("not connected, or with a login")
	}
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"seen":true,"here":false,"windows":true,"setup":true}`)
	ts.want(t, c, "GET", "/api/clients/"+mac1+"/messages", "", 404, "")
	ts.want(t, c, "PUT", "/api/settings", `{"update_time":"04:00","menu_timeout":5,"linux_screen":false}`, 204, "")
	ts.app.installs.runs[testToken] = &installRun{until: time.Now().Add(time.Hour), offer: installOffer{MAC: mac1, Windows: &winInstall{}}, status: installStatus{State: "writing"}}
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"install":{"state":"writing"`)
	ts.want(t, c, "POST", "/api/v1/machines/"+mac1+"/restart", "", 204, "")
	if status, body := ts.call(t, c, "GET", "/api/v1/machines", ""); status != 200 || strings.Contains(body, `"install"`) || !strings.Contains(body, `"restart":"network"`) {
		t.Errorf("rebooted: %s", body)
	}
	if mac, _ := ts.app.windowsBoot(token, "127.0.0.1"); mac != "" {
		t.Error("it may begin again while it reboots")
	}
	con.conn.Close()
	time.Sleep(3100 * time.Millisecond) // as long as it lives
	http.Get(ts.URL + "/client/next?platform=efi&mac=" + mac1)
	ts.want(t, c, "GET", "/api/install/"+mac1, "", 200, `"state":"none"`)
	if got := ts.get(t, picked); strings.Contains(got, "watch") {
		t.Errorf("with the setting off: %q", got)
	}
}

// testISO unpacks the small ISO of Windows from the tests of internal/isofs into dir and returns its path.
func testISO(t *testing.T, dir string) string {
	t.Helper()
	f, err := os.Open("internal/isofs/testdata/windows.iso.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, isoName)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}
