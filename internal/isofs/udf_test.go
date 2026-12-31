package isofs

import (
	"io"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestUDF(t *testing.T) {
	u, err := openUDF(strings.NewReader(smallISO(t, "windows")))
	if err != nil {
		t.Fatal(err)
	}
	if err := fstest.TestFS(u, "setup.exe", "boot/bcd", "sources/install.wim", "sources/ünïcode/日本.txt"); err != nil {
		t.Error(err)
	}
	b, err := u.Open("sources/install.wim")
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := io.ReadAll(b); len(s) != 8893 || !strings.HasSuffix(string(s), "\n1999\n2000\n") {
		t.Errorf("install.wim: %d bytes", len(s))
	}
	if _, err := openUDF(strings.NewReader("no image")); err == nil {
		t.Error("opened a text")
	}
}

// TestExtents: a file over 1 GiB lies in several pieces of the image.
func TestExtents(t *testing.T) {
	f := &node{size: 7, extents: []extent{{10, 3}, {0, 2}, {5, 4}}} // cde ab fgh(i)
	img := strings.NewReader("ab---fghi-cde")
	for off, want := range []string{"cdeabfg", "deabfg", "eabfg", "abfg", "bfg", "fg", "g", ""} {
		b := make([]byte, 7)
		n, err := f.ReadAt(img, b, int64(off))
		if string(b[:n]) != want || (n < 7) != (err == io.EOF) {
			t.Errorf("at %d: %q %v, want %q", off, b[:n], err, want)
		}
	}
}

// TestUDFWindows reads the tree of the real ISOs, where they are.
func TestUDFWindows(t *testing.T) {
	isos, _ := filepath.Glob("/var/tmp/pxechamp-win/dl/*.iso")
	if len(isos) == 0 {
		t.Skip("no ISO")
	}
	for _, iso := range isos {
		f, err := os.Open(iso)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		u, err := openUDF(f)
		if err != nil {
			t.Errorf("%s: %v", iso, err)
			continue
		}
		if n := u.nodes["sources/install.wim"]; n == nil || n.size < 1<<30 {
			t.Errorf("%s: install.wim %+v", iso, n)
		}
	}
}

// TestUDFBroken damages each block the reader looks at, one at a time: errors, no panic, no
// endless walk.
func TestUDFBroken(t *testing.T) {
	img := &damaged{ReaderAt: strings.NewReader(smallISO(t, "windows")), seen: map[int64]bool{}}
	if _, err := openUDF(img); err != nil {
		t.Fatal(err)
	}
	rnd := rand.New(rand.NewPCG(1, 2))
	for _, off := range slices.Sorted(maps.Keys(img.seen)) {
		for range 200 {
			img.off, img.at, img.with = off, rnd.IntN(512), byte(rnd.IntN(256))
			u, err := openUDF(img)
			if err != nil {
				continue
			}
			for name, n := range u.nodes {
				if !n.dir {
					f, _ := u.Open(name)
					f.Read(make([]byte, 10))
				}
			}
		}
	}
}

// damaged is an image with one changed byte: at in the read that starts at off.
type damaged struct {
	io.ReaderAt
	seen map[int64]bool
	off  int64
	at   int
	with byte
}

func (d *damaged) ReadAt(p []byte, off int64) (int, error) {
	n, err := d.ReaderAt.ReadAt(p, off)
	if d.off == 0 {
		d.seen[off] = true
	} else if off == d.off && d.at < len(p) {
		p[d.at] = d.with
	}
	return n, err
}

// TestUDFMemory: directories in directories, each of them with the largest size that is allowed. All lie at the same
// place, so the image is not much larger than one.
func TestUDFMemory(t *testing.T) {
	const part, dirs, data = 300, 60, 100
	b := make([]byte, (part+data)*blockSize+maxDirSize)
	at := func(n int) []byte { return b[n*blockSize:] }
	le.PutUint16(at(256), 2)
	le.PutUint32(at(256)[16:], 2*blockSize)
	le.PutUint32(at(256)[20:], 257)
	le.PutUint16(at(257), 5)
	le.PutUint32(at(257)[188:], part)
	le.PutUint16(at(258), 6)
	le.PutUint32(at(258)[212:], blockSize)
	le.PutUint32(at(258)[268:], 1)
	at(258)[440] = 1
	le.PutUint16(at(part), 256)
	le.PutUint32(at(part)[404:], 1)
	for i := range dirs {
		e, d := at(part+1+i), at(part+data+i)
		le.PutUint16(e, 261)
		e[27] = 4
		le.PutUint64(e[56:], maxDirSize-dirs*blockSize)
		le.PutUint32(e[172:], 8)
		le.PutUint32(e[176:], maxDirSize-dirs*blockSize)
		le.PutUint32(e[180:], uint32(data+i))
		le.PutUint16(d, 257) // its first entry is the next one
		d[19] = 2
		le.PutUint32(d[24:], uint32(2+i))
		copy(d[38:], "\x08d")
	}
	memory(t, "directories in directories", 2*maxRead, func() {
		if _, err := openUDF(strings.NewReader(string(b))); err == nil || !strings.Contains(err.Error(), "too large") {
			t.Error(err)
		}
	})
}
