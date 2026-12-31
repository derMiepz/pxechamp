package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/wubbl0rz/pxechamp/internal/isofs"
)

func all(string) bool { return true }

// sameTree fails when the folders do not have the same files, with the same contents, modes and links.
func sameTree(t *testing.T, a, b string) (files int) {
	t.Helper()
	list := func(dir string) (l []string) {
		if err := filepath.WalkDir(dir, func(name string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			i, err := d.Info()
			if err != nil {
				return err
			}
			line := strings.TrimPrefix(name, dir) + "\t" + i.Mode().String()
			if !d.IsDir() {
				line += fmt.Sprint(" ", i.Size(), " links ", i.Sys().(*syscall.Stat_t).Nlink)
			}
			l = append(l, line)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return l
	}
	la, lb := list(a), list(b)
	if strings.Join(la, "\n") != strings.Join(lb, "\n") {
		t.Fatalf("not the same files: %d and %d\n%.2000s\n--\n%.2000s", len(la), len(lb), strings.Join(la, "\n"), strings.Join(lb, "\n"))
	}
	for _, line := range la {
		name, _, _ := strings.Cut(line, "\t")
		fa, err := os.Open(filepath.Join(a, name))
		if err != nil {
			t.Fatal(err)
		}
		fb, err := os.Open(filepath.Join(b, name))
		if err != nil {
			t.Fatal(err)
		}
		if i, _ := fa.Stat(); i.Mode().IsRegular() {
			files++
			ba, bb := make([]byte, 1<<20), make([]byte, 1<<20)
			for {
				na, ea := io.ReadFull(fa, ba)
				nb, eb := io.ReadFull(fb, bb)
				if !bytes.Equal(ba[:na], bb[:nb]) || ea != eb {
					t.Errorf("%s differs", name)
					break
				}
				if ea != nil {
					break
				}
			}
		}
		fa.Close()
		fb.Close()
	}
	return files
}

// TestRealISOSplit extracts all files of real ISOs both ways, the new one with a break in the middle of the download.
func TestRealISOSplit(t *testing.T) {
	defer func(p time.Duration) { resumePause = p }(resumePause)
	resumePause = time.Millisecond
	for _, iso := range realISOs(t) {
		f, err := os.Open(iso)
		if err != nil {
			t.Fatal(err)
		}
		st, _ := f.Stat()
		list, err := isoFiles(f, all)
		if err != nil {
			t.Logf("%s: %v", filepath.Base(iso), err)
			f.Close()
			continue
		}
		patterns := []string{"*"}
		for _, i := range list {
			if dir, _, ok := strings.Cut(i.Name, "/"); ok && !matchAny(patterns, i.Name) {
				patterns = append(patterns, dir+"/**")
			}
		}
		func() {
			defer f.Close()
			dir := t.TempDir()
			defer os.RemoveAll(dir)
			old, out, dst := filepath.Join(dir, "old"), filepath.Join(dir, "new"), filepath.Join(dir, "x.iso")
			os.Mkdir(old, 0o755)
			os.Mkdir(out, 0o755)
			_, oldErr := extract(iso, old, patterns, nil)
			cut := true
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if cut {
					cut = false
					w = &cutWriter{w, int(st.Size() / 2)}
				}
				http.ServeFile(w, r, iso)
			}))
			defer s.Close()
			split := &isoSplit{dir: dst + ".files", to: func(name string) string { return extractTo(name, out, patterns, nil) }}
			need := &space{}
			defer need.release()
			if err := download(context.Background(), File{URL: s.URL + "/x", Name: "x.iso", split: split}, dst, need, func(string, int64, int64) {}); err != nil {
				t.Fatal(iso, err)
			}
			start, _ := os.Stat(dst)
			if !split.on {
				t.Logf("%s: written as a whole, %d files, extract says %v", filepath.Base(iso), len(list), oldErr)
				return
			}
			if err := split.place(); err != nil || oldErr != nil {
				t.Fatal(iso, err, oldErr)
			}
			t.Logf("%s: %d files are the same, the list is in the first %d MB of %d", filepath.Base(iso), sameTree(t, old, out), start.Size()>>20, st.Size()>>20)
		}()
	}
}

// bigISO has a file that is larger than what comes before the list is looked for.
func bigISO(t *testing.T, more map[string]string) []byte {
	files := map[string]string{"./boot/vmlinuz": "kernel", "./boot/initrd.img": strings.Repeat("initrd ", 100_000), "./boot/empty": "", "./docs/readme": strings.Repeat("skipped ", 10_000)}
	for name, text := range more {
		files[name] = text
	}
	return makeISO(t, files)
}

// findExtent returns where the directory entry of the ISO name (upper case) has its start and its size.
func findExtent(t *testing.T, iso []byte, name string) (start, size []byte) {
	i := bytes.Index(iso, []byte(name))
	if i < 33 {
		t.Fatal("no entry " + name)
	}
	return iso[i-33+2 : i-33+10], iso[i-33+10 : i-33+18]
}

func put733(b []byte, n int) {
	binary.LittleEndian.PutUint32(b, uint32(n))
	binary.BigEndian.PutUint32(b[4:], uint32(n))
}

// TestISOSplit installs made-up ISOs both ways: what is there at the end, or the error, has to be the same.
func TestISOSplit(t *testing.T) {
	defer func(p time.Duration, from int64) { resumePause, isoListFrom = p, from }(resumePause, isoListFrom)
	resumePause = time.Millisecond
	const from = 64 << 10
	const monday, tuesday = "Mon, 21 Dec 2026 10:00:00 GMT", "Tue, 22 Dec 2026 10:00:00 GMT"
	const yaml = "name: Tool\nextract: [boot/**]\nboot: {kernel: boot/vmlinuz, initrd: [boot/initrd.img]}\n"
	good := bigISO(t, nil)
	other := bigISO(t, map[string]string{"./boot/other": strings.Repeat("other", 50_000)})
	changed := func(f func(iso []byte)) []byte {
		b := bytes.Clone(good)
		f(b)
		return b
	}
	parts := bigISO(t, map[string]string{"./boot/part1": strings.Repeat("x", 4096), "./boot/part2": "the rest"}) // as of a file over 4 GiB
	parts = bytes.ReplaceAll(bytes.ReplaceAll(parts, []byte("PART2"), []byte("PART1")), []byte("part2"), []byte("part1"))
	parts[bytes.Index(parts, []byte("PART1"))-8] |= 0x80 // it goes on
	type answer struct {
		body  []byte
		time  string
		cut   int
		plain bool // knows no Range
	}
	whole := func(b []byte) []answer { return []answer{{body: b, time: monday}} }
	for name, c := range map[string]struct {
		yaml    string
		answers []answer // the last one again and again
		sum     []byte
		split   bool   // it goes the new way
		err     string // "" = it is installed
		files   int
	}{
		"good":            {yaml, whole(good), good, true, "", 3},
		"in parts":        {yaml, whole(parts), parts, true, "", 4},
		"goes on":         {yaml, []answer{{good, monday, 500_000, false}, {good, monday, 700_000, false}, {good, monday, 0, false}}, good, true, "", 3},
		"breaks early":    {yaml, []answer{{good, monday, 70_000, false}, {good, monday, 0, false}}, good, true, "", 3},
		"no Range":        {yaml, []answer{{good, monday, 500_000, true}, {good, monday, 0, true}}, good, true, "", 3},
		"new file":        {yaml, []answer{{other, monday, 600_000, false}, {good, tuesday, 0, false}}, good, true, "", 3},
		"wrong once":      {yaml, []answer{{other, monday, 600_000, false}, {good, monday, 0, false}, {good, monday, 0, false}}, good, true, "", 3},
		"wrong checksum":  {yaml, whole(good), other, true, "checksum mismatch", 0},
		"no kernel":       {strings.ReplaceAll(yaml, "vmlinuz", "bzImage"), whole(good), good, true, "has no boot/bzImage", 0},
		"finds nothing":   {strings.Replace(yaml, "boot/**", "boot/**, live/**", 1), whole(good), good, true, "live/**", 0},
		"renamed":         {"name: Tool\nrename: {\"boot/v*\": vmlinuz}\nextract: [vmlinuz]\nboot: {kernel: vmlinuz}\n", whole(good), good, true, "", 1},
		"two in one":      {"name: Tool\nrename: {\"boot/*\": vmlinuz}\nextract: [vmlinuz]\nboot: {kernel: vmlinuz}\n", whole(good), good, true, "", 1},
		"kept as a whole": {yaml + "keep_download: tool.iso\n", whole(good), good, false, "", 4},
		"no ISO":          {yaml, whole(bytes.Repeat([]byte("no ISO"), 100_000)), bytes.Repeat([]byte("no ISO"), 100_000), false, "extract tool.iso", 0},
		"list at the end": {yaml, whole(lateList(good)), lateList(good), false, "", 3},
		"one extent for two": {yaml, whole(changed(func(b []byte) {
			s1, n1 := findExtent(t, b, "VMLINUZ")
			s2, n2 := findExtent(t, b, "INITRD")
			copy(s1, s2)
			copy(n1, n2)
		})), nil, false, "", 3}, // together more than the ISO
		"a part of another": {yaml, whole(changed(func(b []byte) {
			s1, n1 := findExtent(t, b, "VMLINUZ")
			s2, _ := findExtent(t, b, "INITRD")
			put733(s1, int(binary.LittleEndian.Uint32(s2))+7)
			put733(n1, 5000)
		})), nil, true, "", 3},
		"before the list": {yaml, whole(changed(func(b []byte) {
			s, n := findExtent(t, b, "VMLINUZ")
			put733(s, 3)
			put733(n, 40_000)
		})), nil, true, "", 3},
		"behind the end": {yaml, whole(changed(func(b []byte) {
			s, _ := findExtent(t, b, "VMLINUZ")
			put733(s, len(b)/2048+5)
		})), nil, false, "vmlinuz: 0 of 6 bytes", 0},
	} {
		t.Run(name, func(t *testing.T) {
			if c.sum == nil {
				c.sum = c.answers[0].body
			}
			run := func(from int64) (string, []string, error) {
				isoListFrom = from
				n := 0
				s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/version.json" {
						fmt.Fprintf(w, `{"version": "2", "name": "tool.iso", "sha256": "%s"}`, sum256(c.sum))
						return
					}
					a := c.answers[min(n, len(c.answers)-1)]
					n++
					if a.plain {
						r.Header.Del("Range")
					}
					if a.cut > 0 {
						w = &cutWriter{w, a.cut}
					}
					at, _ := http.ParseTime(a.time)
					http.ServeContent(w, r, "", at, bytes.NewReader(a.body))
				}))
				defer s.Close()
				e, data := testEntry(t, s.URL, c.yaml), t.TempDir()
				os.MkdirAll(filepath.Join(data, "entries/tool/1/boot"), 0o755)
				os.Symlink("1", filepath.Join(data, "entries/tool/current"))
				var phases []string
				_, err := updateEntry(context.Background(), data, e, func(p string, _, _ int64) {
					if len(phases) == 0 || phases[len(phases)-1] != p {
						phases = append(phases, p)
					}
				})
				want := "2"
				if err != nil {
					want = "1" // stays
				}
				if got := installed(data, "tool"); got != want {
					t.Errorf("installed is %s, want %s: %v", got, want, err)
				}
				if tmp, _ := os.ReadDir(filepath.Join(data, "tmp")); len(tmp) != 0 {
					t.Errorf("%d leftovers in tmp", len(tmp))
				}
				return filepath.Join(data, "entries/tool", want), phases, err
			}
			old, _, oldErr := run(1 << 40)
			dir, phases, err := run(from)
			for _, err := range []error{oldErr, err} {
				if c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) || c.err == "" && err != nil {
					t.Fatalf("got %v, want %q", err, c.err)
				}
			}
			if n := sameTree(t, old, dir); n != c.files {
				t.Errorf("%d files, want %d", n, c.files)
			}
			if split := !strings.Contains(strings.Join(phases, " "), "extracting"); split != c.split {
				t.Errorf("written once: %v, %q", split, phases)
			}
		})
	}
}

// lateList is iso with its root directory behind all files.
func lateList(iso []byte) []byte {
	b := append(bytes.Clone(iso), make([]byte, -len(iso)&2047+300<<10)...)
	root := b[16*2048+156:]
	at, size := int(binary.LittleEndian.Uint32(root[2:]))*2048, int(binary.LittleEndian.Uint32(root[10:]))
	b2 := append(b, b[at:at+size]...)
	put733(b2[16*2048+156+2:], len(b)/2048)
	return b2
}

// Only what is wanted gets to the disk, and nothing to its place before the checksum was looked at.
func TestISOSplitDisk(t *testing.T) {
	defer func(from int64) { isoListFrom = from }(isoListFrom)
	isoListFrom = 64 << 10
	iso, dir := bigISO(t, nil), t.TempDir()
	dst, out := filepath.Join(dir, "x.iso"), filepath.Join(dir, "out")
	split := &isoSplit{dir: dst + ".files", to: func(name string) string { return extractTo(name, out, []string{"boot/**"}, nil) }}
	withTransport(t, roundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, ContentLength: int64(len(iso)), Body: io.NopCloser(struct{ io.Reader }{bytes.NewReader(iso)}), Request: r}, nil
	}))
	load := func() error {
		need := &space{}
		defer need.release()
		return download(context.Background(), File{URL: "https://test.invalid/x", Name: "x.iso", SHA256: sum256(iso), split: split}, dst, need, func(string, int64, int64) {})
	}
	if err := load(); err != nil {
		t.Fatal(err)
	}
	n, _ := dirSize(dir)
	if want := int64(128<<10 + 700_006); n > want {
		t.Errorf("%d bytes on the disk, at most %d expected", n, want)
	}
	if _, err := os.Stat(out); !errors.Is(err, fs.ErrNotExist) {
		t.Error("files are at their place already")
	}
	for name, block := range map[string]func(){
		"no folder": func() { os.WriteFile(split.dir, nil, 0o644) }, // a file is where it has to be
		"full disk": func() { os.Mkdir(split.dir, 0o755); os.Symlink("/dev/full", filepath.Join(split.dir, "1")) },
	} {
		split = &isoSplit{dir: dst + ".files", to: func(name string) string { block(); return filepath.Join(out, name) }}
		var disk *fs.PathError
		if err := load(); !errors.As(err, &disk) || name == "full disk" && !errors.Is(err, syscall.ENOSPC) {
			t.Errorf("%s: %v", name, err)
		}
		if split.open != nil {
			t.Error("files are still open")
		}
	}
}

// Whoever cancels the update, or stops PXEChamp in the middle, keeps the installed version, and the next try installs.
func TestISOSplitCancel(t *testing.T) {
	defer func(from int64, every time.Duration) { isoListFrom, reportEvery = from, every }(isoListFrom, reportEvery)
	isoListFrom, reportEvery = 64<<10, 0
	u, iso, data := newTestUpstream(t), bigISO(t, nil), t.TempDir()
	e := testEntry(t, u.URL, toolYAML)
	split := filepath.Join(data, "tmp/tool/tool-2.0.iso.files")
	update := func(v string, stop bool) error {
		u.release(v, "tool-"+v+".iso", iso, sum256(iso))
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		_, err := updateEntry(ctx, data, e, func(_ string, done, _ int64) {
			if stop && done > 400_000 {
				if files, _ := os.ReadDir(split); len(files) == 0 {
					t.Error("nothing is written yet")
				}
				cancel()
			}
		})
		return err
	}
	if err := update("1.0", false); err != nil {
		t.Fatal(err)
	}
	if err := update("2.0", true); !errors.Is(err, context.Canceled) || installed(data, "tool") != "1.0" {
		t.Errorf("%v, installed is %s", err, installed(data, "tool"))
	}
	if tmp, _ := os.ReadDir(filepath.Join(data, "tmp")); len(tmp) != 0 {
		t.Error("leftovers in tmp")
	}
	// what a stop leaves
	os.MkdirAll(split, 0o755)
	for _, name := range []string{"0", "1", "99"} {
		os.WriteFile(filepath.Join(split, name), iso, 0o644)
	}
	if err := update("2.0", false); err != nil || installed(data, "tool") != "2.0" {
		t.Fatal(err)
	}
	if n, _ := dirSize(filepath.Join(data, "entries/tool")); n != 700_006 {
		t.Errorf("%d bytes installed", n)
	}
}

// A list that nobody has checked can be made to do harm: no panic, no endless loop, only an error.
func TestISOSplitBroken(t *testing.T) {
	iso := bigISO(t, nil)
	name := filepath.Join(t.TempDir(), "x.iso")
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.Write(iso)
	files := func(n int) (list []isofs.Extent, err error) {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		list, err = (&isoHead{File: f, n: int64(n)}).files(all)
		if runtime.ReadMemStats(&after); after.TotalAlloc-before.TotalAlloc > 4<<20 {
			t.Fatalf("%d MB of memory for an ISO of 1 MB", (after.TotalAlloc-before.TotalAlloc)>>20)
		}
		return list, err
	}
	want, err := files(len(iso))
	if err != nil || len(want) != 4 {
		t.Fatal(want, err)
	}
	for n := 0; n < 100<<10; n += 512 { // a start that is too short is an error, never a part of the list
		if got, err := files(n); err == nil && fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("%d bytes: %v", n, got)
		}
	}
	root := int64(binary.LittleEndian.Uint32(iso[16*2048+158:])) * 2048
	for at := int64(16 * 2048); at < root+4*2048; at += 17 {
		if at > 17*2048 && at < root-2048 {
			at = root - 2048
		}
		for _, b := range []byte{0, 1, 0x7f, 0xff} {
			f.WriteAt([]byte{b}, at)
			files(len(iso))
		}
		f.WriteAt(iso[at:at+1], at)
	}
	for name, at := range map[string]int64{"path table": 16*2048 + 132, "root in the descriptor": 16*2048 + 166, "root in itself": root + 10} {
		for _, size := range []int{1 << 20, 16 << 20, 1 << 31, 1<<32 - 1} {
			b := make([]byte, 8)
			put733(b, size)
			f.WriteAt(b, at)
			got, err := files(len(iso))
			if want := name == "root in the descriptor"; (err != nil) != want {
				t.Errorf("%s has %d bytes: %d files, %v", name, size, len(got), err)
			}
			f.WriteAt(iso[at:at+8], at)
		}
	}
	// boot is the root directory: a loop
	i := bytes.Index(iso, []byte("BOOT"))
	loop := bytes.Clone(iso[i-33+2 : i-33+10])
	put733(loop, int(root/2048))
	f.WriteAt(loop, int64(i-33+2))
	start := time.Now()
	if got, err := files(len(iso)); err == nil {
		t.Errorf("a loop: %d files", len(got))
	}
	t.Log("the loop ended after", time.Since(start))
}
