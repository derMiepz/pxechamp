package isofs

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math/rand/v2"
	"os"
	"runtime"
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

// TestExtentsOf compares the list of an ISO with its tree. The short names keep their case.
func TestExtentsOf(t *testing.T) {
	for name, file := range map[string]string{"rock": "boot/grub/grub.cfg", "joliet": "boot/grub/grub.cfg", "plain": "BOOT/GRUB/GRUB.CFG"} {
		img := smallISO(t, name)
		i, err := openISO9660(strings.NewReader(img))
		if err != nil {
			t.Fatal(err)
		}
		list, err := Extents(strings.NewReader(img))
		if err != nil {
			t.Fatal(err)
		}
		found, files := false, 0
		for _, n := range i.nodes {
			if !n.dir && n.link == "" {
				files++
			}
		}
		for _, e := range list {
			key := e.Name
			if name == "plain" {
				key = strings.ToLower(key)
			}
			b, err := fs.ReadFile(i, key)
			if err != nil || string(b) != img[e.Start:e.Start+e.Size] {
				t.Errorf("%s: %s is not the same: %v", name, e.Name, err)
			}
			found = found || e.Name == file
		}
		if !found || len(list) != files {
			t.Errorf("%s: %d files, want %d, %s: %v", name, len(list), files, file, found)
		}
	}
}

// memory fails when f takes more memory than limit, all of it together.
func memory(t *testing.T, name string, limit uint64, f func()) {
	t.Helper()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	n := after.TotalAlloc - before.TotalAlloc
	t.Logf("%s: %d MB", name, n>>20)
	if n > limit {
		t.Errorf("%s: %d MB of memory, at most %d", name, n>>20, limit>>20)
	}
}

// record is an entry of a directory in ISO9660, with what Rock Ridge adds.
func record(sector, size int, flags byte, id, use string) string {
	b := make([]byte, 33, 256)
	le.PutUint32(b[2:], uint32(sector))
	le.PutUint32(b[10:], uint32(size))
	b[25], b[32] = flags, byte(len(id))
	b = append(b, id...)
	if len(id)&1 == 0 {
		b = append(b, 0)
	}
	b = append(b, use...)
	if len(b)&1 == 1 {
		b = append(b, 0)
	}
	b[0] = byte(len(b))
	return string(b)
}

// TestISOMemory: small images that name the same bytes again and again, which no limit of a single directory stops.
func TestISOMemory(t *testing.T) {
	const size, rock = 2 << 20, "PX\x04\x01"
	ce := func(sector, n int) string { // goes on there
		b := make([]byte, 28)
		copy(b, "CE\x1c\x01")
		le.PutUint32(b[4:], uint32(sector))
		le.PutUint32(b[20:], uint32(n))
		return string(b)
	}
	image := func(root string, more map[int]string) *strings.Reader {
		b := make([]byte, size)
		copy(b[16*blockSize:], "\x01CD001")
		le.PutUint16(b[16*blockSize+128:], blockSize)
		le.PutUint32(b[16*blockSize+158:], 20)
		le.PutUint32(b[16*blockSize+166:], uint32(len(root)))
		copy(b[17*blockSize:], "\xffCD001")
		copy(b[20*blockSize:], root)
		for at, s := range more {
			copy(b[at*blockSize:], s)
		}
		return strings.NewReader(string(b))
	}
	self := record(20, 0, 2, "\x00", rock)
	name := "" // of 1000 bytes
	for range 4 {
		name += "NM\xfe\x01\x01" + strings.Repeat("x", 249)
	}
	// 60 directories, one in the other, each with a long name, and many files in the last one
	deep := map[int]string{900: name}
	for i := range 60 {
		deep[100+i] = record(101+i, blockSize, 2, "D", ce(900, len(name)))
	}
	var many strings.Builder
	for i := range 5000 {
		if left := blockSize - many.Len()%blockSize; left < 40 {
			many.WriteString(strings.Repeat("\x00", left))
		}
		many.WriteString(record(0, 0, 0, fmt.Sprintf("%05d", i), ""))
	}
	deep[159], deep[200] = record(200, many.Len(), 2, "D", ""), many.String()
	var links strings.Builder
	links.WriteString(self)
	for i := range 5000 {
		if left := blockSize - links.Len()%blockSize; left < 80 {
			links.WriteString(strings.Repeat("\x00", left))
		}
		links.WriteString(record(0, 0, 0, fmt.Sprintf("%05d", i), ce(500, 64<<10)))
	}
	for what, img := range map[string]*strings.Reader{
		"long paths":     image(self+record(100, blockSize, 2, "A", ""), deep),
		"the same field": image(links.String(), nil),
	} {
		memory(t, what, 3*maxRead, func() {
			if _, err := openISO9660(img); err == nil || !strings.Contains(err.Error(), "too large") {
				t.Errorf("%s: %v", what, err)
			}
		})
	}
	for _, n := range []int{100_000, maxDirSize, maxDirSize + 1, 1<<32 - 1} { // behind the end of the image
		img := image(self, nil)
		b := make([]byte, size)
		img.ReadAt(b, 0)
		le.PutUint32(b[16*blockSize+158:], size/blockSize-1)
		le.PutUint32(b[16*blockSize+166:], uint32(n))
		broken := strings.NewReader(string(b))
		memory(t, "behind the end", 1<<20, func() {
			if _, err := openISO9660(broken); err == nil {
				t.Error("opened a directory behind the end")
			}
		})
	}
}
