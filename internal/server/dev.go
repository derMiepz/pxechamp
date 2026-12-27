//go:build dev

package server

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"sync"
	"testing/fstest"
	"time"
)

// devBuild: built with -tags dev (scripts/watch.sh, TAGS=dev scripts/build.sh). The web UI shows a
// DEV badge and the dev page, serve sets the admin password "dev" when none is, and ProxyDHCP/TFTP run only with an
// explicit --interface, so a dev server never answers PXE clients on the normal network.
const (
	devBuild      = true
	devPassword   = "dev"
	defaultData   = "build/data"
	defaultListen = ":8181"
)

// registerDev adds the endpoints of the dev page (/dev in the web UI) and the fake source;
// normal builds have none.
func (app *webApp) registerDev(mux, api *http.ServeMux) {
	a := app.auth
	api.HandleFunc("GET /api/dev", a.protect(func(w http.ResponseWriter, r *http.Request) {
		n := 0
		for _, f := range fakes {
			if app.upd.entry(f.id) != nil {
				n++
			}
		}
		writeJSON(w, map[string]any{"password_set": !a.setupNeeded(), "dev_password": a.check(devPassword), "fake_entries": n, "fake_clients": app.countFakeClients()})
	}))
	// back to the password "dev", every other session is logged out
	api.HandleFunc("POST /api/dev/reset-password", a.protect(func(w http.ResponseWriter, r *http.Request) {
		n, err := setPassword(a.db, devPassword, a.session(r))
		if err != nil {
			internal(w, err)
			return
		}
		writeJSON(w, map[string]int64{"logged_out": n})
	}))
	api.HandleFunc("POST /api/dev/fake", a.protect(func(w http.ResponseWriter, r *http.Request) {
		if err := app.addFakes(true); err != nil {
			internal(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	api.HandleFunc("DELETE /api/dev/fake", a.protect(func(w http.ResponseWriter, r *http.Request) {
		var ids []string
		for _, f := range fakes {
			ids = append(ids, f.id)
		}
		if err := app.upd.drop(ids...); err != nil {
			internal(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	app.registerDevClients(api)
	mux.HandleFunc("GET /fake/{id}/{file}", fakeSource)
}

// startDev brings back the fake entries of the last run (they live in the database).
func (app *webApp) startDev() {
	states, _ := loadStates(app.db)
	if _, ok := states[fakes[0].id]; ok {
		if err := app.addFakes(false); err != nil {
			slog.Error("dev", "err", err)
		}
	}
}

// Fake entries: one per state of the images page, with a fake source served by this
// server under /fake/, so they run through the real update pipeline without downloads.
var fakes = []struct{ id, name, category, scenario string }{
	{"fake-newer", "Fake: new version", "install", "installs 1.0, then the source offers 1.1"},
	{"fake-current", "Fake: up to date", "install", "installs 1.0"},
	{"fake-checksum", "Fake: checksum wrong", "rescue", "the checksum does not match the download"},
	{"fake-source", "Fake: source broken", "rescue", "resolve.js fails: the source answers 503"},
	{"fake-extract", "Fake: extract broken", "rescue", "the download is no tar.gz"},
	{"fake-slow", "Fake: slow download", "tools", "6 MiB in about 30 s, to watch the progress"},
	{"fake-slow-2", "Fake: slower download", "tools", "the same in about 50 s"},
	{"fake-slow-3", "Fake: slow download 3", "tools", "the same in about 20 s"},
	{"fake-off", "Fake: off", "tools", "off, so it is not downloaded"},
}

var (
	fakeMu      sync.Mutex
	fakeVersion = map[string]string{} // what the fake source offers per entry, default 1.0
	fakeChunk   = map[string]int{"fake-slow": 40 << 10, "fake-slow-2": 24 << 10, "fake-slow-3": 60 << 10}
)

// addFakes adds the fake entries; with run, it turns them on (all but fake-off) and updates them.
func (app *webApp) addFakes(run bool) error {
	host, port, _ := net.SplitHostPort(app.about.Listen)
	if host == "" {
		host = "127.0.0.1"
	}
	base := "http://" + net.JoinHostPort(host, port)
	var entries []*Entry
	for _, f := range fakes {
		fsys := fstest.MapFS{
			f.id + "/entry.yaml": {Data: []byte(fmt.Sprintf(`name: %q
category: %s
arch: [bios, efi]
extract: [boot/**]
boot:
  kernel: boot/vmlinuz
  initrd: [boot/initrd.img]
  cmdline: console=ttyS0
`, f.name, f.category))},
			f.id + "/resolve.js": {Data: []byte(fmt.Sprintf(`// Fake source of the dev build: %s.
function resolve() {
  const r = http.json("%[2]s/fake/%[3]s/version.json");
  log("the fake source offers " + r.version);
  return { version: r.version, url: "%[2]s/fake/%[3]s/" + r.name, sha256: r.sha256 };
}
`, f.scenario, base, f.id))},
		}
		e, err := loadEntry(mustSub(fsys, f.id), fsys, f.id)
		if err != nil {
			return err
		}
		entries = append(entries, e)
	}
	fakeMu.Lock()
	fakeVersion["fake-newer"] = map[bool]string{true: "1.0", false: "1.1"}[run && installed(app.upd.data, "fake-newer") != "1.0"]
	fakeMu.Unlock()
	if err := app.upd.add(entries...); err != nil {
		return err
	}
	if !run {
		return nil
	}
	for _, e := range entries {
		if e.ID != "fake-off" {
			if err := setEnabled(app.db, e.ID, true); err != nil {
				return err
			}
			app.upd.enqueue(e.ID)
		}
	}
	return nil
}

// fakeSource serves version.json and the archive of a fake entry, broken as its scenario says.
func fakeSource(w http.ResponseWriter, r *http.Request) {
	id, file := r.PathValue("id"), r.PathValue("file")
	fakeMu.Lock()
	v := fakeVersion[id]
	fakeMu.Unlock()
	if v == "" {
		v = "1.0"
	}
	name := "fake-" + v + ".tar.gz"
	body := fakeArchive(id, v)
	switch {
	case id == "fake-source":
		http.Error(w, "the fake source is down", http.StatusServiceUnavailable)
	case file == "version.json":
		sum := sha256.Sum256(body)
		if id == "fake-checksum" {
			sum = sha256.Sum256([]byte("something else"))
		}
		writeJSON(w, map[string]string{"version": v, "name": name, "sha256": hex.EncodeToString(sum[:])})
	case file != name:
		http.NotFound(w, r)
	case fakeChunk[id] > 0: // 6 MiB at 200 KiB/s, more or less
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		for len(body) > 0 && r.Context().Err() == nil {
			n := min(len(body), fakeChunk[id])
			w.Write(body[:n])
			http.NewResponseController(w).Flush()
			body = body[n:]
			time.Sleep(200 * time.Millisecond)
		}
	default:
		if id == "fake-newer" { // 1.0 is out: from now on 1.1
			fakeMu.Lock()
			fakeVersion[id] = "1.1"
			fakeMu.Unlock()
		}
		w.Write(body)
	}
}

var (
	archiveMu sync.Mutex
	archives  = map[string][]byte{}
)

// fakeArchive is a tar.gz with boot/vmlinuz and boot/initrd.img; the slow ones get 6 MiB of
// random bytes, fake-extract no archive at all.
func fakeArchive(id, v string) []byte {
	if id == "fake-extract" {
		return []byte("this is not a tar.gz\n")
	}
	archiveMu.Lock()
	defer archiveMu.Unlock()
	if b, ok := archives[id+v]; ok {
		return b
	}
	initrd := []byte("fake initrd of " + id + " " + v + "\n")
	if fakeChunk[id] > 0 {
		initrd = make([]byte, 6<<20)
		rand.Read(initrd)
	}
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	t := tar.NewWriter(z)
	for _, f := range []struct {
		name string
		body []byte
	}{{"boot/vmlinuz", []byte("fake kernel of " + id + " " + v + "\n")}, {"boot/initrd.img", initrd}} {
		t.WriteHeader(&tar.Header{Name: f.name, Mode: 0o644, Size: int64(len(f.body)), ModTime: time.Now()})
		t.Write(f.body)
	}
	t.Close()
	z.Close()
	archives[id+v] = b.Bytes()
	return archives[id+v]
}
