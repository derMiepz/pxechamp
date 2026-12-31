package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestThemes(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	ts.want(t, c, "GET", "/api/state", "", 200, `"themes":[]`)
	dir := themeDir(ts.app.about.Data)
	if err := os.MkdirAll(filepath.Join(dir, "folder.css"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Ocean.css", `<b>"x" ä.css`, ".hidden.css", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(":root { --primary: red }"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	os.Symlink("/etc/passwd", filepath.Join(dir, "link.css"))
	_, b := ts.call(t, c, "GET", "/api/state", "")
	if n := strings.Count(b, `"version":1`); len(themes(ts.app.about.Data)) != 2 || n != 2 {
		t.Errorf("want Ocean.css and the one with odd letters: %v", themes(ts.app.about.Data))
	}
	ts.want(t, c, "GET", "/api/themes/Ocean.css", "", 200, "--primary")
	ts.want(t, c, "GET", "/api/themes/%3Cb%3E%22x%22%20%C3%A4.css", "", 200, "--primary")
	for _, name := range []string{"link.css", "folder.css", ".hidden.css", "notes.txt", "none.css", "..%2Fthemes%2FOcean.css"} {
		ts.want(t, c, "GET", "/api/themes/"+name, "", 404, "no such theme")
	}
	r, err := c.Get(ts.URL + "/api/themes/Ocean.css")
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if h := r.Header; h.Get("Content-Type") != "text/css; charset=utf-8" || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("headers: %v", h)
	}
	if r, err := ts.Client().Get(ts.URL + "/api/themes/Ocean.css"); err != nil || r.StatusCode != 401 {
		t.Errorf("without a login: %v %v", r, err)
	}
}
