package server

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestShellFiles(t *testing.T) {
	ts := newTestApp(t, func() []*Entry { e, _ := loadEntries(""); return e }()...)
	c := ts.loggedIn(t)
	const path = "/api/uefi-shell"
	ts.want(t, http.DefaultClient, "POST", path+"/a.efi", "x", 401, "")
	ts.want(t, c, "GET", path, "", 200, "[]")
	ts.want(t, c, "POST", path+"/AfuEfix64.efi", "tool", 204, "")
	ts.want(t, c, "GET", path, "", 200, `[{"name":"AfuEfix64.efi","size":4,"problem":"","folder":false}]`)
	if m := ts.menu(t); !strings.Contains(m, "/uefi-shell/AfuEfix64.efi ") {
		t.Errorf("the shell does not get it:\n%s", m)
	}
	ts.want(t, c, "POST", path+"/afuefix64.EFI", "other", 409, "AfuEfix64.efi is there already")
	ts.want(t, c, "POST", path+"/empty.efi", "", 400, "empty")
	for _, bad := range []string{"a%20b.efi", ".hidden", "-x", "x%7C%7Cexit", "$%7Bserver%7D", "..%2Fx", "%C3%A4.efi", strings.Repeat("x", 101)} {
		ts.want(t, c, "POST", path+"/"+bad, "x", 400, "only have letters")
	}
	// cut off, and too large
	req, _ := http.NewRequest("POST", ts.URL+path+"/cut.bin", io.MultiReader(strings.NewReader("abc"), brokenReader{}))
	req.ContentLength = 1 << 20
	if resp, err := c.Do(req); err == nil {
		resp.Body.Close()
	}
	req, _ = http.NewRequest("POST", ts.URL+path+"/large.bin", brokenReader{})
	req.ContentLength = 1 << 60
	if resp, err := c.Do(req); err == nil && resp.StatusCode != http.StatusInsufficientStorage {
		t.Errorf("a file larger than the disk: %s", resp.Status)
	}
	// put there by hand
	writeCustom(t, ts.app.about.Data, map[string]string{"uefi-shell/a b.efi": "xy", "uefi-shell/sub/x.efi": "", "secret": "no"})
	os.Symlink("../secret", filepath.Join(ts.app.shellDir(), "link"))
	ts.want(t, c, "GET", path, "", 200, `{"name":"a b.efi","size":2,"problem":"The name can only`)
	ts.want(t, c, "GET", path, "", 200, `,"problem":"The shell gets only plain files, no links","folder":false}`)
	ts.want(t, c, "GET", path, "", 200, `{"name":"sub","size":0,"problem":"The shell does not get folders","folder":true}`)
	ts.want(t, c, "DELETE", path+"/a%20b.efi", "", 204, "")
	ts.want(t, c, "DELETE", path+"/link", "", 204, "")
	ts.want(t, c, "DELETE", path+"/sub", "", 404, "")
	ts.want(t, c, "DELETE", path+"/..%2Fsecret", "", 404, "")
	ts.want(t, c, "DELETE", path+"/AfuEfix64.efi", "", 204, "")
	if _, err := os.Stat(filepath.Join(ts.app.about.Data, "custom", "secret")); err != nil {
		t.Error(err)
	}
}

// The part "Built-in" of the page Images has rows for two entries that are always in the boot menu.
func TestBuiltInShown(t *testing.T) {
	b, err := os.ReadFile("web/src/lib/BuiltIn.svelte")
	if err != nil {
		t.Fatal(err)
	}
	pages := regexp.MustCompile(`'([a-z-]+)': '/`).FindAllStringSubmatch(string(b), -1)
	if len(pages) != 2 {
		t.Errorf("rows for %q", pages)
	}
	for _, p := range pages {
		if e, err := builtInEntry(p[1]); err != nil || !e.Always {
			t.Errorf("%s is not always in the menu: %v", p[1], err)
		}
	}
}
