package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The tests of internal/server read the files of the repo, not those in the program: here is whether it has them all.
func TestEmbed(t *testing.T) {
	names := []string{"web/build/.gitkeep"}
	sources, _ := filepath.Glob("internal/server/*.go")
	for _, s := range sources {
		b, _ := os.ReadFile(s)
		for _, m := range regexp.MustCompile(`\bembedded\("([^"]+[^/"])"\)`).FindAllSubmatch(b, -1) {
			names = append(names, string(m[1]))
		}
	}
	for _, dir := range []string{"entries", "plugins/tinycore"} {
		fs.WalkDir(os.DirFS("."), dir, func(name string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && !strings.HasPrefix(d.Name(), ".") {
				names = append(names, name)
			}
			return err
		})
	}
	pictures, _ := filepath.Glob("splash/*.png")
	names = append(names, pictures...)
	if len(names) < 100 {
		t.Errorf("only %d files", len(names))
	}
	for _, n := range names {
		if _, err := fs.Stat(files, n); err != nil {
			t.Error(err)
		}
	}
}
