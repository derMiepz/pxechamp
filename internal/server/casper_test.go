package server

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The kept ISO ends before the folder to cut, and all files before are still in it. An ISO with
// files from elsewhere behind that folder stays whole.
func TestUpdateCut(t *testing.T) {
	u := newTestUpstream(t)
	files := map[string]string{"./casper/vmlinuz": "kernel", "./pool/a/a.deb": "a", "./pool/z/b/b.deb": "broadcom", "./pool/z/l/l.deb": "nvidia", "./pool/z/n/n.deb": "nvidia too"}
	iso := makeISO(t, files)
	u.release("1.0", "tool-1.0.iso", iso, sum256(iso))
	for _, c := range []struct {
		cut   string
		whole bool
	}{{"pool/z/l", false}, {"casper", true}, {"pool/nope", true}} {
		e := testEntry(t, u.URL, "name: Tool\nextract: [casper/vmlinuz]\nkeep_download: medium.iso\ncut: "+c.cut+"\nboot: {kernel: casper/vmlinuz}\n")
		data := t.TempDir()
		if _, err := updateEntry(context.Background(), data, e, func(string, int64, int64) {}); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(filepath.Join(data, "entries/tool/current/medium.iso"))
		if (len(got) == len(iso)) != c.whole || bytes.Contains(got, []byte("nvidia")) != c.whole {
			t.Errorf("cut %s: %d of %d bytes", c.cut, len(got), len(iso))
		}
		out := t.TempDir()
		if n, err := extract(filepath.Join(data, "entries/tool/current/medium.iso"), out, []string{"casper/**", "pool/**"}, nil); err != nil || n != len(files) {
			t.Errorf("cut %s: %d files, want %d: %v", c.cut, n, len(files), err)
		}
		for name, body := range files {
			if strings.HasPrefix(body, "nvidia") && !c.whole {
				body = ""
			}
			if b, _ := os.ReadFile(filepath.Join(out, name)); string(b) != body {
				t.Errorf("cut %s: %s has %q, want %q", c.cut, name, b, body)
			}
		}
	}
}
