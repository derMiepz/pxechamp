package wim

import (
	"bytes"
	"crypto/sha1"
	"errors"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// test.esd was made with "wimlib-imagex capture --solid" and has two solid resources. Image 1:
// calls.bin, x86 calls of one address. Image 2: part of our ipxe/bin/snponly.efi, our guide
// (twice), an empty file, random bytes, and delta.bin, which only delta matches make smaller.
func testFile(t testing.TB) []byte {
	b, err := os.ReadFile("testdata/test.esd")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func open(t testing.TB, b []byte) *WIM {
	w, err := Open(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func init() { decoders[1] = xpressDecode } // to read what Export writes

func TestExtract(t *testing.T) {
	w := open(t, testFile(t))
	if len(w.Images) != 2 || w.Images[1].Name != "Files" {
		t.Fatalf("images: %+v", w.Images)
	}
	if err := w.Extract(1, t.TempDir()); err != nil {
		t.Error(err)
	}
	dir := t.TempDir()
	if err := w.Extract(2, dir); err != nil {
		t.Fatal(err)
	}
	sizes := map[string]int64{}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if st, err := d.Info(); err == nil && !d.IsDir() {
			sizes[strings.TrimPrefix(p, dir+"/")] = st.Size()
		}
		return err
	})
	guide := sizes["sub/guide.txt"]
	if len(sizes) != 6 || guide == 0 || sizes["sub/deep/Übung.txt"] != guide || sizes["empty"] != 0 ||
		sizes["ipxe.efi"] != 100000 || sizes["sub/delta.bin"] != 1500032 {
		t.Errorf("files: %v", sizes)
	}
	st, err := os.Stat(filepath.Join(dir, "ipxe.efi"))
	if err != nil || st.ModTime().Year() < 2026 {
		t.Errorf("time of ipxe.efi: %v, %v", st, err)
	}
	if err := w.Extract(3, dir); err == nil {
		t.Error("image 3 does not exist: no error")
	}
}

func TestExport(t *testing.T) {
	name := filepath.Join(t.TempDir(), "boot.wim")
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := open(t, testFile(t)).Export(2, f); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	w := open(t, b)
	if len(w.Images) != 1 || w.Images[0].Name != "Files" {
		t.Fatalf("images: %+v", w.Images)
	}
	if err := w.Extract(1, t.TempDir()); err != nil {
		t.Error(err)
	}
}

// The table can hold an empty blob between the others.
// Drop leaves the others as they are, with new numbers.
func TestDrop(t *testing.T) {
	b := testFile(t)
	name := filepath.Join(t.TempDir(), "x.esd")
	os.WriteFile(name, b, 0o644)
	f, err := os.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := open(t, b)
	last := len(w.Images)
	want := t.TempDir()
	if err := w.Extract(last, want); err != nil {
		t.Fatal(err)
	}
	if err := w.Drop(last, f); err == nil {
		t.Error("dropped all images")
	}
	if err := w.Drop(last-1, f); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(name)
	got := open(t, b)
	if len(got.Images) != 1 || got.Images[0].Index != 1 || got.Images[0].Name != w.Images[last-1].Name {
		t.Fatalf("%+v", got.Images)
	}
	dir := t.TempDir()
	if err := got.Extract(1, dir); err != nil || !sameFiles(want, dir) {
		t.Errorf("other files: %v", err)
	}
}

func TestEmptyBlob(t *testing.T) {
	w := open(t, testFile(t))
	var blobs []blob
	for _, b := range w.blobs {
		blobs = append(blobs, b)
	}
	empty := blob{hash: sha1.Sum(nil), res: blobs[0].res, offset: 5}
	err := w.read(append(blobs, empty), func(_ blob, r io.Reader) error {
		_, err := io.Copy(io.Discard, r)
		return err
	})
	if err != nil {
		t.Error(err)
	}
	if n, err := new(packer).writeResource(nil, 0, strings.NewReader(""), 0); n != 0 || err != nil {
		t.Errorf("empty resource: %d, %v", n, err)
	}
}

func TestDamaged(t *testing.T) {
	good := testFile(t)
	want := t.TempDir()
	if err := open(t, good).Extract(2, want); err != nil {
		t.Fatal(err)
	}
	for i := headerSize + 100; i < 60000; i += 997 { // in the packed data
		b := bytes.Clone(good)
		b[i] ^= 4
		w, err := Open(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			continue
		}
		// A few bits mean nothing (the end of the range coder): then the files are right.
		dir := t.TempDir()
		if errors.Join(w.Extract(1, t.TempDir()), w.Extract(2, dir)) == nil && !sameFiles(want, dir) {
			t.Errorf("byte %d changed: wrong files and no error", i)
		}
	}
	if _, err := Open(bytes.NewReader(good), int64(len(good)/2)); err == nil {
		t.Error("half a file: no error")
	}
}

func sameFiles(a, b string) bool {
	same := true
	filepath.WalkDir(a, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			x, err1 := os.ReadFile(p)
			y, err2 := os.ReadFile(filepath.Join(b, strings.TrimPrefix(p, a)))
			same = same && err1 == nil && err2 == nil && bytes.Equal(x, y)
		}
		return err
	})
	return same
}

func TestXpress(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	var e xpressEncoder
	for size := 1; size <= 32<<10; size += 1 + size/7 {
		for _, symbols := range []int{1, 2, 20, 200} {
			src := make([]byte, size)
			for i := range src {
				if i > 300 && r.IntN(20) > 0 {
					src[i] = src[i-300+symbols]
				} else {
					src[i] = byte(r.ExpFloat64() * float64(symbols) / 5)
				}
			}
			packed := e.encode(src)
			if packed == nil {
				continue
			}
			got := make([]byte, size)
			if err := xpressDecode(got, packed); err != nil || !bytes.Equal(got, src) {
				t.Fatalf("size %d, %d symbols: wrong data, %v", size, symbols, err)
			}
		}
	}
}

// Codes longer than 15 bits have to be avoided: frequencies like Fibonacci numbers.
func TestXpressLongCodes(t *testing.T) {
	var src []byte
	for a, b, sym := 1, 1, byte(0); len(src)+a < 60000; a, b, sym = b, a+b, sym+1 {
		src = append(src, bytes.Repeat([]byte{sym}, a)...)
	}
	rand.New(rand.NewPCG(1, 2)).Shuffle(len(src), func(i, j int) { src[i], src[j] = src[j], src[i] })
	got := make([]byte, len(src))
	if err := xpressDecode(got, new(xpressEncoder).encode(src)); err != nil || !bytes.Equal(got, src) {
		t.Fatalf("wrong data, %v", err)
	}
}

// xpressDecode unpacks XPRESS Huffman ([MS-XCA] 2.2).
func xpressDecode(dst, src []byte) error {
	bad := errors.New("damaged XPRESS data")
	if len(src) < 260 {
		return bad
	}
	lengths := make([]uint8, 512)
	for i := range lengths {
		lengths[i] = src[i/2] >> (i % 2 * 4) & 15
	}
	var h huffman
	if !h.build(lengths) {
		return bad
	}
	at := 256
	read := func(n int) (v int) {
		if at+n <= len(src) {
			for i := range n {
				v |= int(src[at+i]) << (8 * i)
			}
		}
		at += n
		return v
	}
	bits, count := uint32(read(2))<<16, 16
	bits |= uint32(read(2))
	take := func(n int) {
		bits <<= n
		if count -= n; count < 0 {
			bits |= uint32(read(2)) << -count
			count += 16
		}
	}
	for pos := 0; pos < len(dst); {
		if at >= len(src) { // wimboot stops here, whatever is left in bits
			return errors.New("the data ends before its last symbol is read")
		}
		sym, n := h.lookup(bits >> (32 - maxCode))
		take(int(n))
		if sym < 256 {
			dst[pos] = byte(sym)
			pos++
			continue
		}
		length := sym & 15
		if length == 15 {
			if length += read(1); length == 15+255 {
				length = read(2)
			}
		}
		n = uint(sym-256) >> 4
		offset := 1<<n + int(uint64(bits)>>(32-n))
		take(int(n))
		if length += 3; offset > pos || length > len(dst)-pos || at > len(src)+4 {
			return bad
		}
		for range length {
			dst[pos] = dst[pos-offset]
			pos++
		}
	}
	return nil
}

func FuzzLZMS(f *testing.F) {
	b := testFile(f)
	f.Add(b[headerSize+20:headerSize+2000], 4000)
	f.Fuzz(func(t *testing.T, src []byte, size int) {
		if size > 0 && size < 1<<20 {
			lzmsDecode(make([]byte, size), src)
		}
	})
}

func FuzzOpen(f *testing.F) {
	f.Add(testFile(f))
	f.Fuzz(func(t *testing.T, b []byte) {
		w, err := Open(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			return
		}
		for _, m := range w.Images {
			metadata, err := w.readMetadata(m.Index)
			if err != nil {
				continue
			}
			list, err := entries(metadata)
			if err != nil {
				continue
			}
			if blobs, err := w.contents(list); err == nil {
				w.read(blobs, func(_ blob, r io.Reader) error {
					_, err := io.Copy(io.Discard, r)
					return err
				})
			}
		}
	})
}

func FuzzEntries(f *testing.F) {
	metadata, err := open(f, testFile(f)).readMetadata(2)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(metadata)
	f.Fuzz(func(t *testing.T, b []byte) { entries(b) })
}
