package server

import (
	"bufio"
	"bytes"
	"errors"
	"image"
	"image/png"
	"maps"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"
)

// listen reads the server-sent events of /api/v1/events as "kind data" lines.
func (ts *testApp) listen(t *testing.T, c *http.Client) chan string {
	t.Helper()
	res, err := c.Get(ts.URL + "/api/v1/events")
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("GET /api/v1/events: %v %v", res, err)
	}
	if res.Header.Get("X-Accel-Buffering") != "no" {
		t.Error("nginx would keep the events back")
	}
	t.Cleanup(func() { res.Body.Close() })
	ch := make(chan string, 1000)
	go func() {
		s, kind := bufio.NewScanner(res.Body), ""
		for s.Scan() {
			if k, ok := strings.CutPrefix(s.Text(), "event: "); ok {
				kind = k
			} else if d, ok := strings.CutPrefix(s.Text(), "data: "); ok {
				ch <- kind + " " + d
			}
		}
	}()
	return ch
}

// waitEvent returns the first event that starts with kind and contains want.
func waitEvent(t *testing.T, ch chan string, kind, want string) string {
	t.Helper()
	timeout := time.After(time.Minute) // a busy machine is slow
	for {
		select {
		case ev := <-ch:
			if strings.HasPrefix(ev, kind+" ") && strings.Contains(ev, want) {
				return ev
			}
		case <-timeout:
			t.Fatalf("no %s event with %q", kind, want)
		}
	}
}

func (ts *testApp) menu(t *testing.T) string {
	_, menu := ts.call(t, http.DefaultClient, "GET", "/boot.ipxe", "")
	return menu
}

func TestEntriesAPI(t *testing.T) {
	u := newTestUpstream(t)
	entries, _ := loadEntries("")
	ts := newTestApp(t, append(entries, testEntry(t, u.URL, toolYAML))...)
	go ts.app.upd.run()
	data := ts.app.about.Data
	c := ts.loggedIn(t)
	events := ts.listen(t, c)
	waitEvent(t, events, "ping", "{}")
	tgz := makeTar(t, bootFiles, "gz")
	u.release("1.0", "tool-1.0.tar.gz", tgz, sum256(tgz))

	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"id":"tool","name":"Tool","category":"rescue","tags":["linux","live"],"arch":null,"downloads":true,"kernel":true,"enabled":false`)
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"id":"local","name":"Boot from local disk","category":"","always":true,"arch":["bios","efi"],"downloads":false,"kernel":false,"enabled":true`)
	ts.want(t, c, "POST", "/api/v1/images/tool/update", "", 409, "turn it on first")
	ts.want(t, c, "POST", "/api/v1/images/local/update", "", 400, "nothing to download")
	ts.want(t, c, "PUT", "/api/entries/nope", `{"enabled":true}`, 404, "no image nope")
	if strings.Contains(ts.menu(t), "item tool") {
		t.Fatal("tool is off but in the menu")
	}

	ts.want(t, c, "PUT", "/api/entries/tool", `{"enabled":true}`, 204, "")
	waitEvent(t, events, "progress", `"id":"tool","phase":"downloading"`)
	waitEvent(t, events, "run", `"result":"installed"`)
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"version":"1.0","size":12,"error":"","args":"","installed_at":"`)
	if menu := ts.menu(t); !strings.Contains(menu, "item tool Tool 1.0") {
		t.Fatalf("tool is not in the menu:\n%s", menu)
	}

	ts.want(t, c, "PUT", "/api/entries/tool", `{"args":" quiet   nomodeset "}`, 204, "")
	ts.want(t, c, "PUT", "/api/entries/tool", `{"args":"a || b"}`, 400, "would break the boot menu")
	ts.want(t, c, "PUT", "/api/entries/tool", `{"args":"a\nb"}`, 400, "control character")
	ts.want(t, c, "PUT", "/api/entries/local", `{"args":"quiet"}`, 400, "takes no kernel arguments")
	if menu := ts.menu(t); !strings.Contains(menu, "/boot/vmlinuz ip=dhcp ${watchargs} quiet nomodeset || goto failed") {
		t.Fatalf("no extra arguments in the menu:\n%s", menu)
	}

	// a broken 2.0 keeps 1.0 and shows the error
	u.release("2.0", "tool-2.0.tar.gz", tgz, sum256([]byte("other")))
	ts.want(t, c, "POST", "/api/v1/images/update", "", 204, "")
	waitEvent(t, events, "run", `"error":"checksum mismatch`)
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"version":"1.0","size":12,"error":"checksum mismatch`)
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"status":"failed"`)

	// off: out of the menu, files deleted
	ts.want(t, c, "PUT", "/api/entries/tool", `{"enabled":false}`, 204, "")
	if strings.Contains(ts.menu(t), "item tool") {
		t.Fatal("tool is off but in the menu")
	}
	for i := 0; ; i++ {
		if _, err := os.Stat(filepath.Join(data, "entries", "tool")); errors.Is(err, os.ErrNotExist) {
			break
		} else if i == 50 {
			t.Fatal("the files of tool are still there")
		}
		time.Sleep(100 * time.Millisecond)
	}
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"id":"tool","name":"Tool","category":"rescue","tags":["linux","live"],"arch":null,"downloads":true,"kernel":true,"enabled":false,"version":"","size":0`)
}

// An old database says off: always on wins, and the API refuses to turn it off. What was removed
// downloads nothing.
func TestAlwaysOn(t *testing.T) {
	entries, _ := loadEntries("")
	ts := newTestApp(t, entries...)
	c := ts.loggedIn(t)
	always := []string{"local", "netinfo", "quick-install", "start-system", "uefi-shell"}
	ts.app.db.Exec(`UPDATE entries SET enabled = 0, picked = 'debian-13'`)
	if err := syncEntries(ts.app.db, ts.app.about.Data, entries); err != nil {
		t.Fatal(err)
	}
	if got := ts.row(t, "quick-install"); got != "pick" {
		t.Errorf("Quick install is %s", got)
	}
	for _, id := range always {
		ts.want(t, c, "PUT", "/api/entries/"+id, `{"enabled":false}`, 400, "is always on")
	}
	ts.want(t, c, "PUT", "/api/entries/uefi-shell", `{"args":"quiet"}`, 400, "takes no kernel arguments")
	menu := ts.menu(t)
	_, state := ts.call(t, c, "GET", "/api/v1/images", "")
	if n := strings.Count(state, `"always":true`); n != len(always) {
		t.Errorf("%d entries are always on: %s", n, state)
	}
	if !strings.Contains(menu, "iseq ${mode} efi && item uefi-shell UEFI Shell ||\n") || !strings.Contains(menu, "item netinfo ") {
		t.Errorf("not in the menu:\n%s", menu)
	}
	if status, shell := ts.call(t, c, "GET", "/files/uefi-shell/shellx64.efi", ""); status != 200 || !strings.HasPrefix(shell, "MZ") {
		t.Errorf("the shell: %d, %d bytes", status, len(shell))
	}
}

// Nothing in the kernel arguments may let ShredOS erase disks by itself.
func TestShredOSArgs(t *testing.T) {
	entries, _ := loadEntries("")
	sel, _ := selectEntries(entries, []string{"shredos"})
	ts := newTestApp(t, sel...)
	c := ts.loggedIn(t)
	for _, args := range []string{`--autonuke`, `nwipe_options=\"--nousb --AutoNuke\"`, `nwipe_options=--auton`, `shredos_config=tftp:10.0.0.1:x`,
		`shredos_pre_wipe=http://10.0.0.1/x.sh`, `shredos_post_wipe=x`, `lftp=\"open x\"`, `telnetd=enable`, `rdinit=/bin/sh`} {
		ts.want(t, c, "PUT", "/api/entries/shredos", `{"args":"`+args+`"}`, 400, "ShredOS refuses the kernel argument")
	}
	ts.want(t, c, "PUT", "/api/entries/shredos", `{"args":"loadkeys=de nwipe_options=\"--nousb --method=zero --autopoweroff\""}`, 204, "")
}

func TestCheckArgs(t *testing.T) {
	for _, ok := range []string{"", "nomodeset console=ttyS0,115200n8", `ocs_live_run="ocs-live-general -x" a=it's`, "a=b#c", "jhasdhjasd"} {
		if err := checkArgs(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for args, want := range map[string]string{
		"quiet || shell":          "would break the boot menu",
		"a && b":                  "would break the boot menu",
		"a ; b":                   "would break the boot menu",
		"a #b":                    "would break the boot menu",
		`a="b || c"`:              "would break the boot menu", // iPXE knows no quotes
		"a={{b":                   "would break the boot menu",
		`a="b c`:                  "without its partner",
		"a\nb":                    "control character",
		"a\tb":                    "control character",
		"a=“b”":                   "not ASCII",
		strings.Repeat("x", 1025): "longer than 1024",
	} {
		if err := checkArgs(args); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", args, err, want)
		}
	}
}

func TestSettingsAPI(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	ts.want(t, c, "GET", "/api/state", "", 200, `"settings":{"update_time":"04:00","menu_timeout":5,"interface":"","windows_port":445,"secure_boot":true,"linux_screen":true,"web_address":"","look_for_releases":true,"keep_logs":30,"automatic_scan":true,"scan_every":600,"windows_no_tpm":false,"zero_touch":false,"zero_touch_hours":24}`)
	for body, want := range map[string]string{
		`{"update_time":"4:00","menu_timeout":5}`:                      "not HH:MM",
		`{"update_time":"04:00","menu_timeout":-1}`:                    "0 to 3600",
		`{"update_time":"04:00","menu_timeout":5,"interface":"nope0"}`: "nope0",
	} {
		ts.want(t, c, "PUT", "/api/settings", body, 400, want)
	}
	ts.want(t, c, "PUT", "/api/settings", `{"update_time":"03:30","menu_timeout":0}`, 204, "")
	ts.want(t, c, "GET", "/api/state", "", 200, `"settings":{"update_time":"03:30","menu_timeout":0,"interface":"","windows_port":445,"secure_boot":true,"linux_screen":true,"web_address":"","look_for_releases":true,"keep_logs":30,"automatic_scan":true,"scan_every":600,"windows_no_tpm":false,"zero_touch":false,"zero_touch_hours":24}`)
	if menu := ts.menu(t); !strings.Contains(menu, "set wait 0000\n") || strings.Contains(menu, "set wait ${hold}") {
		t.Fatalf("the menu does not wait for a pick:\n%s", menu)
	}

	// the interface: the PXE listeners restart on it; one that fails to start is not kept
	var started []string
	stops := 0
	ts.app.about.PXE = true
	ts.app.startPXE = func(name string, ip net.IP, base string) (func(), error) {
		if name == "lo" && strings.Contains(strings.Join(started, " "), "fail") {
			return nil, errors.New("address in use")
		}
		started = append(started, name+" "+ip.String()+" "+base)
		return func() { stops++ }, nil
	}
	ts.want(t, c, "PUT", "/api/settings", `{"update_time":"03:30","menu_timeout":5,"interface":"lo"}`, 204, "")
	ts.want(t, c, "GET", "/api/state", "", 200, `"net":{"interface":"lo","ip":"127.0.0.1","source":"setting"}`)
	if len(started) != 1 || started[0] != "lo 127.0.0.1 http://127.0.0.1" {
		t.Fatalf("started %q, want lo", started)
	}
	ts.app.flagIface = "lo"
	ts.want(t, c, "PUT", "/api/settings", `{"update_time":"03:30","menu_timeout":5,"interface":"eth9"}`, 409, "--interface")
	ts.want(t, c, "PUT", "/api/settings", `{"update_time":"03:30","menu_timeout":5,"interface":"lo"}`, 204, "") // unchanged
	setSetting(ts.app.db, "interface", "gone0")                                                                 // not there any more: the rest can still be saved
	ts.want(t, c, "PUT", "/api/settings", `{"update_time":"03:30","menu_timeout":5,"interface":"gone0"}`, 204, "")
	setSetting(ts.app.db, "interface", "lo")
	ts.app.flagIface = ""
	started = append(started, "fail")
	ts.want(t, c, "PUT", "/api/settings", `{"update_time":"03:30","menu_timeout":5}`, 204, "") // back to the default route
	if stops != 1 {
		t.Fatalf("%d stops, want 1", stops)
	}
}

func upload(t *testing.T, ts *testApp, c *http.Client, name string, body []byte) (int, string) {
	t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	w, _ := mw.CreateFormFile("file", name)
	w.Write(body)
	mw.Close()
	req, _ := http.NewRequest("POST", ts.URL+"/api/splash", &b)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out bytes.Buffer
	out.ReadFrom(res.Body)
	return res.StatusCode, out.String()
}

func TestSplashAPI(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	var pic bytes.Buffer
	png.Encode(&pic, image.NewGray(image.Rect(0, 0, 64, 48)))
	for _, u := range []struct {
		name   string
		body   []byte
		status int
		want   string
	}{
		{"a.png", []byte("not a png"), 400, "not a PNG"},
		{"big.png", append(bytes.Clone(pic.Bytes()), make([]byte, maxSplash)...), 413, "larger than 4.0 MiB"},
		{"huge.png", make([]byte, 2*maxSplash), 400, "no picture"},
		{"My Pic!.png", pic.Bytes(), 200, `"name":"My-Pic.png"`},
		{"My Pic!.png", pic.Bytes(), 200, `"name":"My-Pic-2.png"`},
		{"Midnight", pic.Bytes(), 200, `"name":"Midnight.png"`},
		{"ä.png", pic.Bytes(), 200, `"name":"splash.png"`},
	} {
		if status, body := upload(t, ts, c, u.name, u.body); status != u.status || !strings.Contains(body, u.want) {
			t.Errorf("upload %s: %d %s, want %d %q", u.name, status, body, u.status, u.want)
		}
	}
	os.WriteFile(filepath.Join(ts.app.splashDir(), "broken.png"), nil, 0o644) // cut off by a crash
	ts.wantSplash(t, "Midnight", "Midnight.png", "My-Pic-2.png", "My-Pic.png", "splash.png")
	ts.want(t, c, "GET", "/api/splash/Champ", "", 200, "PNG")
	ts.want(t, c, "DELETE", "/api/splash/My-Pic.png", "", 204, "")
	ts.want(t, c, "DELETE", "/api/splash/My-Pic.png", "", 404, "no picture")
	ts.want(t, c, "DELETE", "/api/splash/..png", "", 404, "no picture")
	ts.want(t, c, "DELETE", "/api/splash/Midnight", "", 404, "no picture")
	ts.wantSplash(t, "Midnight", "Midnight.png", "My-Pic-2.png", "splash.png")
}

// wantSplash checks which pictures are on, and that the menu shows these and no others.
func (ts *testApp) wantSplash(t *testing.T, want ...string) {
	t.Helper()
	if got := splashOn(ts.app.splashList()); !slices.Equal(got, want) {
		t.Errorf("on: %q, want %q", got, want)
	}
	shown := map[string]bool{}
	for range 200 {
		shown[string(ts.app.splashFile(ts.app.randomSplash()))] = true
	}
	pics := map[string]bool{}
	for _, name := range want {
		b := builtinPic(name)
		if b == nil {
			b, _ = os.ReadFile(filepath.Join(ts.app.splashDir(), name))
		}
		pics[string(b)] = true
	}
	if !maps.Equal(shown, pics) {
		t.Errorf("%d pictures shown, not the %d of %q", len(shown), len(pics), want)
	}
}

func TestSplashChoice(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	ts.wantSplash(t, "Midnight")
	ts.want(t, c, "GET", "/api/state", "", 200, `"built_in":true,"on":true},{"name":"Champ"`)
	ts.want(t, c, "PUT", "/api/splash/Midnight", `{"on":false}`, 409, "has to stay on")
	ts.want(t, c, "PUT", "/api/splash/none.png", `{"on":true}`, 404, "no picture")
	ts.want(t, c, "PUT", "/api/splash/Network", `{"on":true}`, 204, "")
	ts.wantSplash(t, "Midnight", "Network")
	ts.want(t, c, "PUT", "/api/splash/Midnight", `{"on":false}`, 204, "")
	ts.wantSplash(t, "Network")

	var pic bytes.Buffer
	png.Encode(&pic, image.NewGray(image.Rect(0, 0, 64, 48)))
	upload(t, ts, c, "own.png", pic.Bytes())
	ts.wantSplash(t, "Network", "own.png")
	ts.want(t, c, "PUT", "/api/splash/Network", `{"on":false}`, 204, "")
	ts.want(t, c, "DELETE", "/api/splash/own.png", "", 204, "")
	ts.wantSplash(t, "Midnight") // the last one that was on is gone
}

// An installation from before the choice shows its uploads only, until something is chosen.
func TestSplashOldUploads(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	os.MkdirAll(ts.app.splashDir(), 0o755)
	for i, name := range []string{"a.png", "b.png"} {
		var pic bytes.Buffer
		png.Encode(&pic, image.NewGray(image.Rect(0, 0, 64, 48+i)))
		os.WriteFile(filepath.Join(ts.app.splashDir(), name), pic.Bytes(), 0o644)
	}
	ts.wantSplash(t, "a.png", "b.png")
	ts.want(t, c, "PUT", "/api/splash/a.png", `{"on":false}`, 204, "")
	ts.wantSplash(t, "b.png")
}

// pxechamp update writes the database: the entry turns on, the version is stored.
func TestUpdateCmdDB(t *testing.T) {
	u := newTestUpstream(t)
	dir := testEntryDir(t, u.URL, toolYAML)
	data := t.TempDir()
	tgz := makeTar(t, bootFiles, "gz")
	u.release("1.0", "tool-1.0.tar.gz", tgz, sum256(tgz))
	if err := updateCmd([]string{"--data", data, "--entries", dir}); err != nil { // tool is off: nothing to do
		t.Fatal(err)
	}
	if installed(data, "tool") != "" {
		t.Fatal("updated tool, which is off")
	}
	if err := updateCmd([]string{"--data", data, "--entries", dir, "tool"}); err != nil {
		t.Fatal(err)
	}
	db, err := openDB(filepath.Join(data, "pxechamp.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	st, _ := loadStates(db)
	if s := st["tool"]; !s.Enabled || s.Version != "1.0" || s.Size != 12 || s.InstalledAt == 0 {
		t.Fatalf("state %+v", s)
	}
}

// Files installed without the database (an older build) count as installed, and the entry is on.
func TestSyncEntries(t *testing.T) {
	data := t.TempDir()
	install(t, data, "systemrescue", "13.04")
	entries, _ := loadEntries("")
	app, err := newWebApp(about{Listen: ":80", Data: data}, entries, "")
	if err != nil {
		t.Fatal(err)
	}
	defer app.db.Close()
	st, _ := loadStates(app.db)
	if s := st["systemrescue"]; !s.Enabled || s.Version != "13.04" || s.InstalledAt == 0 {
		t.Errorf("systemrescue: %+v", s)
	}
	if !st["local"].Enabled || !st["netinfo"].Enabled || !st["uefi-shell"].Enabled || st["clonezilla"].Enabled || st["hwtest"].Enabled {
		t.Errorf("defaults: %+v", st)
	}
}

func TestOffOnWhileUpdating(t *testing.T) {
	u := newTestUpstream(t)
	tgz := makeTar(t, bootFiles, "gz")
	u.release("1.0", "tool-1.0.tar.gz", tgz, sum256(tgz))
	var n atomic.Int32
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			<-r.Context().Done()
			return
		}
		u.Config.Handler.ServeHTTP(w, r)
	}))
	defer slow.Close()
	ts := newTestApp(t, testEntry(t, slow.URL, toolYAML))
	go ts.app.upd.run()
	ts.app.upd.setEnabled("tool", true)
	for n.Load() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	ts.app.upd.setEnabled("tool", false)
	ts.app.upd.setEnabled("tool", true)
	for range 50 {
		if installed(ts.app.about.Data, "tool") == "1.0" {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Error("turned off and on during an update: never downloaded")
}

func TestFollowAddress(t *testing.T) {
	ts := newTestApp(t)
	ts.app.flagIface = "lo"
	ts.app.net.Store(&netInfo{Interface: "lo", IP: "10.0.0.2", base: "http://10.0.0.2"})
	ts.app.followAddress()
	if m := ts.menu(t); !strings.Contains(m, "set server http://127.0.0.1\n") {
		t.Errorf("the menu names the old address:\n%s", m)
	}
}

// Of options with a file only the picked ones are downloaded, at first none. The image is one item of
// the menu while one of them is there, and names the system to the kernel when it is the only one.
func TestPickSystems(t *testing.T) {
	u := newTestUpstream(t)
	u.files["/a"], u.files["/b"] = []byte("system a"), []byte("system b")
	e := testEntry(t, u.URL, "name: Tool\nalways: true\nsecure_boot: true\nboot: {kernel: k, cmdline: c}\noptions:\n  - {name: A, args: i=a, file: a, size: 8}\n  - {name: B, args: i=b, file: b, size: 9}\n")
	e.dir = fstest.MapFS{"k": {}}
	e.Resolve = `function resolve(picked) { return {version: picked.join("-"), files: picked.map(n => ({url: "` + u.URL + `/" + n}))} }`
	ts := newTestApp(t, e)
	go ts.app.upd.run()
	c := ts.loggedIn(t)
	events := ts.listen(t, c)
	waitEvent(t, events, "ping", "{}")
	check := func(version string, items ...string) {
		t.Helper()
		waitEvent(t, events, "run", `"new":"`+version+`"`)
		var files []string
		dir, _ := os.ReadDir(filepath.Join(ts.app.about.Data, "entries/tool/current"))
		for _, f := range dir {
			files = append(files, f.Name())
		}
		if got := strings.Join(files, "-"); got != version {
			t.Errorf("files %s, want %s", got, version)
		}
		args := ""
		if len(items) == 1 {
			args = " i=" + items[0]
		}
		menu := ts.menu(t)
		if !strings.Contains(menu, "\nitem tool Tool\n") || !strings.Contains(menu, "\n:tool\nkernel --timeout 60000 http://10.0.0.2/files/tool/k c ${watchargs}"+args+" || goto failed\n") {
			t.Errorf("%s: menu\n%s", version, menu)
		}
	}
	nothing := func() {
		t.Helper()
		ts.want(t, c, "POST", "/api/v1/images/tool/update", "", 409, "pick one first")
		ts.want(t, c, "POST", "/api/v1/images/update", "", 204, "")
		ts.want(t, c, "PUT", "/api/entries/tool", `{"enabled":true}`, 204, "")
		if run, _ := ts.app.upd.status("tool"); run != "" || ts.row(t, "tool") != "pick" {
			t.Errorf("nothing is picked: %s %s", run, ts.row(t, "tool"))
		}
		if menu := ts.menu(t); strings.Contains(menu, "tool") {
			t.Errorf("nothing is picked, but in the menu:\n%s", menu)
		}
	}
	nothing()
	ts.want(t, c, "PUT", "/api/entries/tool", `{"args":"quiet"}`, 400, "takes no kernel arguments")
	ts.want(t, c, "PUT", "/api/entries/tool", `{"picked":["a"]}`, 204, "")
	waitEvent(t, events, "progress", `"done":8,"total":8,"file":"a"`)
	check("a", "a")
	os.Chtimes(filepath.Join(ts.app.about.Data, "entries/tool/current/a"), time.Time{}, time.Unix(1e9, 0))
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"systems":[{"id":"a","name":"A","file":"a","size":8,"picked":true,"installed_at":"2001-09-09T01:46:40Z"},{"id":"b","name":"B","file":"b","size":9,"picked":false,"installed_at":null}]`)
	ts.want(t, c, "PUT", "/api/entries/tool", `{"picked":["a","b"]}`, 204, "")
	check("a-b", "a", "b")
	ts.want(t, c, "PUT", "/api/entries/tool", `{"picked":["b"]}`, 204, "")
	check("b", "b")
	for id, want := range map[string]string{"tool": "", "tool/b": "is no longer in the menu"} {
		if got, _ := ts.app.target(id, "bios"); got.problem != want {
			t.Errorf("%s as the next boot: %q, want %q", id, got.problem, want)
		}
	}
	ts.want(t, c, "PUT", "/api/entries/tool", `{"picked":["x"]}`, 400, "no system x")
	ts.want(t, c, "PUT", "/api/entries/tool", `{"add":"x"}`, 400, "no system x")

	// one more or one less
	ts.want(t, c, "PUT", "/api/entries/tool", `{"add":"a"}`, 204, "")
	check("a-b", "a", "b")
	ts.want(t, c, "PUT", "/api/entries/tool", `{"remove":"b"}`, 204, "")
	if _, err := os.Stat(filepath.Join(ts.app.about.Data, "entries/tool/current/b")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the file of a removed system: %v", err)
	}
	check("a", "a")
	ts.want(t, c, "PUT", "/api/entries/tool", `{"picked":["b"]}`, 204, "")
	check("b", "b")

	// not downloaded yet: not in the menu, and what is no longer picked is out at once
	delete(u.files, "/a")
	ts.want(t, c, "PUT", "/api/entries/tool", `{"picked":["a"]}`, 204, "")
	waitEvent(t, events, "run", `"result":"failed"`)
	if menu := ts.menu(t); strings.Contains(menu, "tool") {
		t.Errorf("a system without its file is in the menu:\n%s", menu)
	}

	if got, _ := ts.app.target("tool", "bios"); got.problem != "is not downloaded yet" {
		t.Errorf("the next boot without a system: %q", got.problem)
	}

	// none any more: the files go
	ts.want(t, c, "PUT", "/api/entries/tool", `{"picked":[]}`, 204, "")
	for i := 0; ; i++ {
		if _, err := os.Stat(filepath.Join(ts.app.about.Data, "entries/tool")); errors.Is(err, os.ErrNotExist) {
			break
		} else if i == 50 {
			t.Fatal("the files are still there")
		}
		time.Sleep(100 * time.Millisecond)
	}
	nothing()

	// from before one had to be picked: what is there stays
	install(t, ts.app.about.Data, "tool", "b")
	os.WriteFile(filepath.Join(ts.app.about.Data, "entries/tool/b/b"), nil, 0o644)
	for _, was := range []string{"''", "NULL"} {
		ts.app.db.Exec("UPDATE entries SET picked = " + was)
		if err := syncEntries(ts.app.db, ts.app.about.Data, []*Entry{e}); err != nil {
			t.Fatal(err)
		}
		if states, _ := loadStates(ts.app.db); states["tool"].Picked != map[string]string{"''": "", "NULL": "b"}[was] {
			t.Errorf("picked was %s, now %q", was, states["tool"].Picked)
		}
	}
}
