package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFiles(t *testing.T) {
	ts := newTestApp(t)
	data := ts.app.about.Data
	install(t, data, "netbootxyz", "3.0.3")
	os.WriteFile(filepath.Join(data, "entries/netbootxyz/3.0.3/netboot.xyz.iso"), []byte("0123456789"), 0o644)
	os.WriteFile(filepath.Join(data, "secret"), []byte("no"), 0o644)
	setEnabled(ts.app.db, "netbootxyz", true)
	s := ts.Server
	get := func(path, rng string) (int, string) {
		req, _ := http.NewRequest("GET", s.URL+path, nil)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	for _, c := range []struct {
		path, rng string
		status    int
		body      string
	}{
		{"/files/netbootxyz/netboot.xyz.iso", "", 200, "0123456789"},
		{"/files/netbootxyz/netboot.xyz.iso", "bytes=2-4", 206, "234"},
		{"/files/netbootxyz/missing", "", 404, ""},
		{"/files/clonezilla/live/vmlinuz", "", 404, ""}, // not installed
		{"/files/nope/x", "", 404, ""},
	} {
		status, body := get(c.path, c.rng)
		if status != c.status || (c.body != "" && body != c.body) {
			t.Errorf("%s %s: %d %q, want %d %q", c.path, c.rng, status, body, c.status, c.body)
		}
	}
	for _, p := range []string{"/files/netbootxyz/../../secret", "/files/netbootxyz/%2e%2e/%2e%2e/secret"} {
		if _, body := get(p, ""); body == "no" { // a cleaned path may reach the web UI, never the file
			t.Errorf("%s: %q, escaped the entry folder", p, body)
		}
	}
	if _, menu := get("/boot.ipxe", ""); !strings.Contains(menu, "item netbootxyz netboot.xyz 3.0.3") {
		t.Errorf("menu lacks netbootxyz:\n%s", menu)
	}
}

func TestHealthz(t *testing.T) {
	ts := newTestApp(t)
	ts.app.db.Close()
	ts.want(t, ts.browser(), "GET", "/healthz", "", 503, "")
}

// The log counts the bytes of a file sent with sendfile.
func TestStatusWriter(t *testing.T) {
	var sent int64
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w}
		http.ServeFile(sw, r, "go.sum")
		sent = sw.bytes
	}))
	resp, err := http.Get(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	s.Close() // waits for the handler
	if len(b) == 0 || sent != int64(len(b)) {
		t.Errorf("counted %d of %d bytes", sent, len(b))
	}
}
