package isofs

import (
	"compress/gzip"
	"errors"
	"io"
	"io/fs"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// smallISO returns an image of genisoimage from testdata: rock (-R), joliet (-J), plain, or
// windows (-udf), with the file names of a Windows ISO and a few bytes in each.
func smallISO(t testing.TB, name string) string {
	t.Helper()
	f, err := os.Open("testdata/" + name + ".iso.gz")
	if errors.Is(err, fs.ErrNotExist) {
		t.Skip("no testdata/" + name + ".iso.gz")
	}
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
	return string(b)
}

func TestISO9660(t *testing.T) {
	const long = "a/a name that is much longer than the thirty-one characters of ISO9660, with ünïcode"
	for name, want := range map[string]map[string]string{
		"rock": {"UPPER/Case.TXT": "hi\n", "a/b/c/d/e/f/g/h/i/file": "deep\n", long: "long\n", "a/link": "1\n2\n", "a/abs/filesystem.squashfs": "1\n2\n",
			"a/out": "", "a/loop": "", "a/../boot": "", "/boot": ""},
		"joliet": {"UPPER/Case.TXT": "hi\n", long: "long\n", "live/filesystem.squashfs": "1\n2\n"},
		"plain":  {"upper/case.txt": "hi\n", "boot/grub/grub.cfg": "menuentry"},
	} {
		img, err := Open(strings.NewReader(smallISO(t, name)))
		if err != nil {
			t.Fatal(name, err)
		}
		if name != "rock" { // TestFS wants no links that lead nowhere
			if err := fstest.TestFS(img, "boot/grub"); err != nil {
				t.Error(name, err)
			}
		}
		for file, text := range want {
			if strings.HasPrefix(file, long) {
				list, _ := fs.Glob(img, "a/a name*")
				if len(list) != 1 || name == "rock" && !strings.HasPrefix(list[0], long) {
					t.Errorf("%s: long name: %q", name, list)
					continue
				}
				file = list[0]
			}
			b, err := fs.ReadFile(img, file)
			if text == "" && err == nil || !strings.HasPrefix(string(b), text) {
				t.Errorf("%s: %s: %q %v", name, file, b[:min(len(b), 20)], err)
			}
		}
	}
	if _, err := Open(strings.NewReader("no image")); err == nil {
		t.Error("opened a text")
	}
}

// TestISOBroken damages each block the reader looks at, one byte at a time: errors, no panic, no
// endless walk.
func TestISOBroken(t *testing.T) {
	for _, name := range []string{"rock", "joliet"} {
		img := &damaged{ReaderAt: strings.NewReader(smallISO(t, name)), seen: map[int64]bool{}}
		if _, err := openISO9660(img); err != nil {
			t.Fatal(err)
		}
		rnd := rand.New(rand.NewPCG(1, 2))
		for _, off := range slices.Sorted(maps.Keys(img.seen)) {
			for range 300 {
				img.off, img.at, img.with = off, rnd.IntN(700), byte(rnd.IntN(256))
				i, err := openISO9660(img)
				if err != nil {
					continue
				}
				for name := range i.nodes {
					if f, err := i.Open(name); err == nil {
						f.Read(make([]byte, 10))
					}
				}
			}
		}
	}
}
