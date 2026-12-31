package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The demo of the web UI (web/demo) answers all that the web UI can ask, and nothing else.
func TestDemoRoutes(t *testing.T) {
	routes := func(files, pattern string) (all []string) {
		names, _ := filepath.Glob(files)
		for _, file := range names {
			b, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasSuffix(file, "_test.go") || bytes.HasPrefix(b, []byte("//go:build dev")) {
				continue
			}
			for _, m := range regexp.MustCompile(pattern).FindAllSubmatch(b, -1) {
				all = append(all, string(m[1]))
			}
		}
		slices.Sort(all)
		return all
	}
	real, demo := routes("internal/server/*.go", `HandleFunc\("([A-Z]+ /api/[^"]+)"`), routes("web/demo/answers.js", `(?m)^\t'([A-Z]+ /api/[^']+)'`)
	for _, r := range real {
		if !slices.Contains(demo, r) {
			t.Errorf("web/demo/answers.js has no answer for %s", r)
		}
	}
	for _, r := range demo {
		if !slices.Contains(real, r) {
			t.Errorf("web/demo/answers.js answers %s, which PXEChamp does not have", r)
		}
	}
}

// GitHub Pages has no fallback, so each page of the demo is a file. Its build makes one for each fixed route, for one
// with a part in [] web/demo/plugin.js has to know the addresses.
func TestDemoPages(t *testing.T) {
	plugin, err := os.ReadFile("web/demo/plugin.js")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	filepath.WalkDir("web/src/routes", func(name string, d fs.DirEntry, err error) error {
		if err != nil || !strings.HasPrefix(d.Name(), "+page.") || !strings.Contains(name, "[") {
			return err
		}
		n++
		if route := strings.TrimPrefix(filepath.Dir(name), "web/src/routes"); !bytes.Contains(plugin, []byte("'"+route+"':")) {
			t.Errorf("web/demo/plugin.js has no addresses for %s", route)
		}
		return nil
	})
	if n == 0 {
		t.Fatal("no routes")
	}
}

// Nothing of the demo gets into the web UI of the binary.
func TestDemoStaysOut(t *testing.T) {
	fs.WalkDir(webFS, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if b, _ := fs.ReadFile(webFS, name); bytes.Contains(b, []byte("Nothing here is real")) {
			t.Errorf("%s is from the demo", name)
		}
		return nil
	})
}

// The recordings have no address of the test network and no MAC of its machines.
func TestDemoRecordings(t *testing.T) {
	files, _ := filepath.Glob("web/demo/recorded/*.json")
	if len(files) == 0 {
		t.Fatal("no recordings")
	}
	for _, f := range files {
		b, _ := os.ReadFile(f)
		if m := regexp.MustCompile(`(?i)10\.99\.|52:?54:?00|192\.168\.|/home/|SHA256:`).Find(b); m != nil {
			t.Errorf("%s: %s", f, m)
		}
	}
}

// TestDemoState writes what a new installation answers to GET /api/state and /api/v1/images, with the versions of the
// recorded upstreams and the names of the languages, into DEMO_STATE for scripts/demo.sh.
func TestDemoState(t *testing.T) {
	file := os.Getenv("DEMO_STATE")
	if file == "" {
		t.Skip("only for scripts/demo.sh")
	}
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	var state map[string]any
	for _, path := range []string{"/api/state", "/api/v1/images"} {
		_, b := ts.call(t, c, "GET", path, "")
		if err := json.Unmarshal([]byte(b), &state); err != nil {
			t.Fatal(err)
		}
	}
	withTransport(t, upstream{})
	versions, signed := map[string]string{}, []string{}
	for _, e := range ts.app.upd.list() {
		if e.Shim != "" || e.SecureBoot {
			signed = append(signed, e.ID) // the answer says so only when the image is there
		}
		if e.Resolve != "" {
			if r, err := resolve(context.Background(), e, func(string) {}); err == nil {
				versions[e.ID] = r.Version
			}
		}
	}
	state["versions"], state["signed"], state["language_names"] = versions, signed, languageNames
	out, _ := json.Marshal(state)
	if err := os.WriteFile(file, out, 0o644); err != nil {
		t.Fatal(err)
	}
}
