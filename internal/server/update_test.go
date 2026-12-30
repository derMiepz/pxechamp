package server

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/diskfs/go-diskfs/backend/file"
	"github.com/diskfs/go-diskfs/filesystem/iso9660"
	"github.com/klauspost/compress/zstd"
	"github.com/ulikunitz/xz"
)

var bootFiles = map[string]string{"./boot/vmlinuz": "kernel", "./boot/initrd.img": "initrd", "./docs/readme": "skipped"}

func makeTar(t *testing.T, files map[string]string, compress string) []byte {
	var b bytes.Buffer
	var w interface {
		Write([]byte) (int, error)
		Close() error
	} = nopCloser{&b}
	switch compress {
	case "gz":
		w = gzip.NewWriter(&b)
	case "xz":
		w, _ = xz.NewWriter(&b)
	}
	tw := tar.NewWriter(w)
	for name, body := range files {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(body))
	}
	tw.Close()
	w.Close()
	return b.Bytes()
}

type nopCloser struct{ *bytes.Buffer }

func (nopCloser) Close() error { return nil }

func makeZip(files map[string]string) []byte {
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for name, body := range files {
		w, _ := zw.Create(strings.TrimPrefix(name, "./"))
		w.Write([]byte(body))
	}
	zw.Close()
	return b.Bytes()
}

// makeISO writes files into an ISO9660 image with Rock Ridge names, like xorriso does.
func makeISO(t *testing.T, files map[string]string) []byte {
	f, err := os.Create(filepath.Join(t.TempDir(), "test.iso"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := iso9660.Create(file.New(f, false), 4<<20, 0, 2048, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		name = strings.TrimPrefix(name, ".")
		img.Mkdir(filepath.Dir(name))
		w, err := img.OpenFile(name, os.O_CREATE|os.O_RDWR)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
		w.Close()
	}
	if err := img.Finalize(iso9660.FinalizeOptions{RockRidge: true}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(f.Name())
	return b
}

func sum256(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// testUpstream serves the files of a map that tests change between updates.
type testUpstream struct {
	*httptest.Server
	files map[string][]byte
}

func newTestUpstream(t *testing.T) *testUpstream {
	u := &testUpstream{files: map[string][]byte{}}
	u.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := u.files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		w.Write(b)
	}))
	t.Cleanup(u.Close)
	return u
}

// release publishes version v as file name with body b; the entry reads /version.json.
func (u *testUpstream) release(v, name string, b []byte, sum string) {
	u.files["/"+name] = b
	u.files["/version.json"] = []byte(`{"version": "` + v + `", "name": "` + name + `", "sha256": "` + sum + `"}`)
}

func testEntry(t *testing.T, url, yaml string) *Entry {
	entries, err := loadEntries(testEntryDir(t, url, yaml))
	if err != nil {
		t.Fatal(err)
	}
	return entries[0]
}

// testEntryDir writes the entry "tool" into an entries folder (--entries) and returns it.
func testEntryDir(t *testing.T, url, yaml string) string {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "tool"), 0o755)
	os.WriteFile(filepath.Join(dir, "tool", "entry.yaml"), []byte(yaml), 0o644)
	os.WriteFile(filepath.Join(dir, "tool", "resolve.js"), []byte(`function resolve() {
		const r = http.json("`+url+`/version.json");
		return {version: r.version, url: "`+url+`/" + r.name, sha256: r.sha256};
	}`), 0o644)
	return dir
}

const toolYAML = `name: Tool
category: rescue
tags: [live, linux]
extract: [boot/**]
boot:
  kernel: boot/vmlinuz
  initrd: [boot/initrd.img]
  cmdline: ip=dhcp
`

func TestUpdate(t *testing.T) {
	u := newTestUpstream(t)
	e := testEntry(t, u.URL, toolYAML)
	data := t.TempDir()
	noProgress := func(string, int64, int64) {}
	update := func() (Result, error) { return updateEntry(context.Background(), data, e, noProgress) }
	assertInstalled := func(v string) {
		t.Helper()
		if got := installed(data, "tool"); got != v {
			t.Fatalf("installed %q, want %q", got, v)
		}
		if b, err := os.ReadFile(filepath.Join(data, "entries/tool/current/boot/vmlinuz")); err != nil || string(b) != "kernel" {
			t.Fatalf("kernel of %s: %q %v", v, b, err)
		}
		if _, err := os.Stat(filepath.Join(data, "entries/tool/current/docs")); err == nil {
			t.Fatal("extracted docs/, which extract does not name")
		}
		dirs, _ := os.ReadDir(filepath.Join(data, "entries/tool"))
		if len(dirs) != 2 { // the version and current
			t.Fatalf("entries/tool holds %d files, want the version and current", len(dirs))
		}
		if tmp, _ := os.ReadDir(filepath.Join(data, "tmp")); len(tmp) != 0 {
			t.Fatalf("tmp/ holds %d leftovers", len(tmp))
		}
	}

	tgz := makeTar(t, bootFiles, "gz")
	u.release("1.0", "tool-1.0.tar.gz", tgz, sum256(tgz))
	if res, err := update(); err != nil || res.Old != "" || res.New != "1.0" || res.Size != int64(len("kernel")+len("initrd")) {
		t.Fatalf("first install: %+v %v", res, err)
	}
	assertInstalled("1.0")

	if res, err := update(); err != nil || res.Old != "1.0" || res.New != "1.0" {
		t.Fatalf("same version: %+v %v", res, err)
	}

	// Broken releases of 2.0: each fails and leaves 1.0 as it is.
	zipped := makeZip(bootFiles)
	noInitrd := makeTar(t, map[string]string{"./boot/vmlinuz": "kernel"}, "gz")
	for _, c := range []struct {
		name string
		body []byte
		sum  string
		want string
	}{
		{"tool-2.0.zip", zipped, sum256([]byte("other")), "checksum mismatch"},
		{"tool-2.0.tar.gz", noInitrd, sum256(noInitrd), "has no boot/initrd.img"},
		{"tool-2.0.tar.gz", []byte("not gzip"), sum256([]byte("not gzip")), "extract tool-2.0.tar.gz"},
		{"tool-2.0.rar", []byte("x"), sum256([]byte("x")), "not an archive"},
		{"tool-2.0.zip", []byte("<!doctype html><title>Mirrors</title>"), sum256(zipped), "got a web page instead of the file"},
		{"tool-2.0.zip", nil, "", "404"}, // not published
	} {
		u.release("2.0", c.name, c.body, c.sum)
		if c.body == nil {
			delete(u.files, "/"+c.name)
		}
		if res, err := update(); err == nil || !strings.Contains(err.Error(), c.want) || res.New != "1.0" {
			t.Errorf("%s: %+v %v, want an error with %q", c.name, res, err, c.want)
		}
		assertInstalled("1.0")
	}

	for i, c := range []struct {
		name string
		body []byte
	}{
		{"tool-2.0.zip", zipped},
		{"tool-3.0.iso", makeISO(t, bootFiles)},
		{"tool-4.0.tar.xz", makeTar(t, bootFiles, "xz")},
		{"tool-5.0.tar", makeTar(t, bootFiles, "")},
		// openSUSE: the version of Rock Ridge does not fit its attributes
		{"tool-6.0.iso", bytes.Replace(makeISO(t, bootFiles), []byte("IEEE_P1282"), []byte("RRIP_1991A"), 1)},
	} {
		v := string(rune('2'+i)) + ".0"
		u.release(v, c.name, c.body, sum256(c.body))
		if res, err := update(); err != nil || res.New != v {
			t.Fatalf("%s: %+v %v", c.name, res, err)
		}
		assertInstalled(v)
	}
}

func TestUpdateKeepDownload(t *testing.T) {
	u := newTestUpstream(t)
	e := testEntry(t, u.URL, toolYAML+"keep_download: tool.iso\n")
	iso := makeISO(t, bootFiles)
	u.release("1.0", "tool-1.0.iso", iso, sum256(iso))
	data := t.TempDir()
	if _, err := updateEntry(context.Background(), data, e, func(string, int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(data, "entries/tool/current/tool.iso")); err != nil || !bytes.Equal(b, iso) {
		t.Errorf("kept download: %d bytes, %v", len(b), err)
	}
}

// Each download of an entry with variants goes into a folder of its own, all or none.
func TestUpdateVariants(t *testing.T) {
	u := newTestUpstream(t)
	e := testEntry(t, u.URL, "name: Tool\nvariants: Linux\nrename: {\"*/vmlinuz\": vmlinuz, \"*/initrd.img\": initrd.img}\nextract: [vmlinuz, initrd.img]\nboot: {kernel: vmlinuz, initrd: [initrd.img]}\n")
	e.Resolve = `function resolve() {
		const v = http.get("` + u.URL + `/version");
		return {version: v, files: ["6.6", "6.18"].map(k => ({url: "` + u.URL + `/" + v + "-" + k + ".tar.gz", variant: k}))};
	}`
	data := t.TempDir()
	update := func(v, initrd string) error {
		u.files["/version"] = []byte(v)
		u.files["/"+v+"-6.6.tar.gz"] = makeTar(t, map[string]string{"./tool/vmlinuz": "old", "./tool/initrd.img": "i", "./tool/doc": "x"}, "gz")
		u.files["/"+v+"-6.18.tar.gz"] = makeTar(t, map[string]string{"./tool/vmlinuz": "new", initrd: "i"}, "gz")
		_, err := updateEntry(context.Background(), data, e, func(string, int64, int64) {})
		return err
	}
	if err := update("1.0", "./tool/initrd.img"); err != nil {
		t.Fatal(err)
	}
	if err := update("2.0", "./tool/other"); err == nil || !strings.Contains(err.Error(), "2.0-6.18.tar.gz: the download has no initrd.img") {
		t.Errorf("a variant without initrd: %v", err)
	}
	if vs := e.variants(data); installed(data, "tool") != "1.0" || strings.Join(vs, " ") != "6.18 6.6" {
		t.Errorf("installed %s with %v", installed(data, "tool"), vs)
	}
	for v, want := range map[string]string{"6.6": "old", "6.18": "new"} {
		if b, _ := os.ReadFile(filepath.Join(data, "entries/tool/current", v, "vmlinuz")); string(b) != want {
			t.Errorf("kernel of %s: %q", v, b)
		}
	}
	if _, err := os.Stat(filepath.Join(data, "entries/tool/current/6.6/doc")); err == nil {
		t.Error("extracted doc, which extract does not name")
	}
}

// Several files are one download: what is done only grows, against the size of all of them.
func TestUpdateProgress(t *testing.T) {
	sizes := map[string]int{"/a": 100_000, "/b": 200_000, "/c": 400_000}
	for _, head := range []bool{true, false} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "HEAD" && !head {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			w.Header().Set("Content-Length", strconv.Itoa(sizes[r.URL.Path]))
			w.Write(make([]byte, sizes[r.URL.Path]))
		}))
		defer s.Close()
		e := &Entry{ID: "tool", Resolve: `function resolve() {
			return {version: "1", files: ["a", "b", "c"].map(n => ({url: "` + s.URL + `/" + n}))};
		}`}
		want := int64(700_000)
		if !head {
			want = 0 // unknown
		}
		var last int64
		if _, err := updateEntry(context.Background(), t.TempDir(), e, func(phase string, done, total int64) {
			if phase != "downloading" {
				return
			}
			if done < last || total != want {
				t.Errorf("HEAD %v: %d of %d after %d", head, done, total, last)
			}
			last = done
		}); err != nil {
			t.Fatal(err)
		}
		if last != 700_000 {
			t.Errorf("HEAD %v: ended at %d", head, last)
		}
	}
}

func TestUpdateRename(t *testing.T) {
	u := newTestUpstream(t)
	e := testEntry(t, u.URL, "name: Tool\nrename: {tool_*_x64: tool}\nextract: [tool]\nboot: {kernel: tool}\n")
	z := makeZip(map[string]string{"tool_10_x64": "kernel", "tool_10_x64_unsigned": "other", "tool_10_arm64": "arm"})
	u.release("1.0", "tool-1.0.zip", z, sum256(z))
	data := t.TempDir()
	if _, err := updateEntry(context.Background(), data, e, func(string, int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(data, "entries/tool/current")
	files, _ := os.ReadDir(dir)
	if b, err := os.ReadFile(filepath.Join(dir, "tool")); err != nil || string(b) != "kernel" || len(files) != 1 {
		t.Errorf("tool is %q %v, %d files", b, err, len(files))
	}
}

func TestUpdateSumsAndPlainFiles(t *testing.T) {
	u := newTestUpstream(t)
	iso := []byte("an iso to sanboot")
	u.files["/tool.iso"] = iso
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "tool"), 0o755)
	os.WriteFile(filepath.Join(dir, "tool", "entry.yaml"), []byte("name: Tool\nscript: sanboot {{.URL}}/tool.iso\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "tool", "resolve.js"), []byte(`function resolve() {
		return {version: "1", files: [{url: "`+u.URL+`/tool.iso", sumsUrl: "`+u.URL+`/SHA256SUMS"}]};
	}`), 0o644)
	entries, err := loadEntries(dir)
	if err != nil {
		t.Fatal(err)
	}
	data := t.TempDir()
	u.files["/SHA256SUMS"] = []byte(sum256([]byte("x")) + "  ./a/tool.iso\n" + sum256([]byte("y")) + "  ./b/tool.iso\n")
	if _, err := updateEntry(context.Background(), data, entries[0], func(string, int64, int64) {}); err == nil || !strings.Contains(err.Error(), "no checksum for tool.iso") {
		t.Fatalf("got %v, want no checksum: two lines in paths name tool.iso", err)
	}
	u.files["/SHA256SUMS"] = []byte(sum256([]byte("x")) + "  ./other/tool.iso\n" + sum256(iso) + " *tool.iso\n")
	if _, err := updateEntry(context.Background(), data, entries[0], func(string, int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(data, "entries/tool/current/tool.iso")); string(b) != string(iso) {
		t.Errorf("tool.iso is %q", b)
	}
}

// TestUpdateReuse: of several files only the ones that changed are downloaded.
func TestUpdateReuse(t *testing.T) {
	u, data := newTestUpstream(t), t.TempDir()
	e := testEntry(t, u.URL, "name: Tool\nboot: {kernel: a}\n")
	a, b := []byte("a, stays"), []byte("b, version 1")
	for i, v := range []string{"1", "2"} {
		if i == 1 {
			delete(u.files, "/a") // a download of it would fail
			b = []byte("b, version 2")
		} else {
			u.files["/a"] = a
		}
		u.files["/b"] = b
		e.Resolve = `function resolve() { return {version: "` + v + `", files: [{url: "` + u.URL + `/a", sha256: "` + sum256(a) + `"}, {url: "` + u.URL + `/b", sha256: "` + sum256(b) + `"}]}; }`
		if _, err := updateEntry(context.Background(), data, e, func(string, int64, int64) {}); err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string][]byte{"a": a, "b": b} {
			if got, _ := os.ReadFile(filepath.Join(data, "entries/tool/current", name)); !bytes.Equal(got, want) {
				t.Errorf("version %s: %s is %q", v, name, got)
			}
		}
	}
}

func TestLockUpdates(t *testing.T) {
	data := t.TempDir()
	unlock, err := lockUpdates(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lockUpdates(data); err == nil {
		t.Error("locked twice")
	}
	unlock()
	if unlock, err = lockUpdates(data); err != nil {
		t.Error(err)
	}
	unlock()
}

func TestMatchAny(t *testing.T) {
	for _, c := range []struct {
		name string
		want bool
	}{{"sysresccd/boot/x86_64/vmlinuz", true}, {"sysresccd", false}, {"live/vmlinuz", true}, {"live/vmlinuz2", false}, {"boot/a.img", true}, {"boot/x/a.img", false}} {
		if got := matchAny([]string{"sysresccd/**", "live/vmlinuz", "boot/*.img"}, c.name); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestLeftovers(t *testing.T) {
	u := newTestUpstream(t)
	e := testEntry(t, u.URL, toolYAML)
	data := t.TempDir()
	tgz := makeTar(t, bootFiles, "gz")
	u.release("2.0", "tool-2.0.tar.gz", tgz, sum256(tgz))
	for _, d := range []string{"tmp/tool-1.0/out", "entries/tool/0.9", "entries/tool/1.0"} {
		os.MkdirAll(filepath.Join(data, d), 0o755)
	}
	unlock, err := lockUpdates(data) // deletes tmp
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if _, err := updateEntry(context.Background(), data, e, func(string, int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"tmp/tool-1.0", "entries/tool/0.9", "entries/tool/1.0"} {
		if _, err := os.Stat(filepath.Join(data, d)); err == nil {
			t.Errorf("%s of a crashed update is still there", d)
		}
	}
}

// A download that stalls or does not fit ends with an error instead of blocking the queue.
func TestDownloadEnds(t *testing.T) {
	defer func(d, p time.Duration) { stallTimeout, resumePause = d, p }(stallTimeout, resumePause)
	stallTimeout, resumePause = 200*time.Millisecond, time.Millisecond
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", map[string]string{"/stall": "100", "/huge": "1000000000000000000"}[r.URL.Path])
		w.Write([]byte("x"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer s.Close()
	for path, want := range map[string]string{"/stall": "no data for 200ms", "/huge": "are free"} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		need := &space{}
		err := download(ctx, File{URL: s.URL + path, Name: "f"}, filepath.Join(t.TempDir(), "f"), need, func(string, int64, int64) {})
		need.release()
		cancel()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", path, err, want)
		}
	}
}

// cutWriter breaks the connection off after left bytes of the body.
type cutWriter struct {
	http.ResponseWriter
	left int
}

func (w *cutWriter) Write(b []byte) (int, error) {
	if len(b) > w.left {
		w.ResponseWriter.Write(b[:w.left])
		w.ResponseWriter.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}
	w.left -= len(b)
	return w.ResponseWriter.Write(b)
}

// A download that breaks off goes on where it was, but only with the same file.
func TestDownloadResume(t *testing.T) {
	defer func(p time.Duration) { resumePause = p }(resumePause)
	resumePause = time.Millisecond
	file, other := bytes.Repeat([]byte("0123456789"), 10_000), bytes.Repeat([]byte("abcdefghij"), 10_000)
	const monday, tuesday = "Mon, 21 Dec 2026 10:00:00 GMT", "Tue, 22 Dec 2026 10:00:00 GMT"
	type answer struct {
		body       []byte
		time, etag string
		cut        int  // breaks off after so many bytes, 0: never
		plain      bool // knows no Range
		careless   bool // does not look at If-Range
		status     int
	}
	for name, c := range map[string]struct {
		answers []answer // the last one again and again
		sum     []byte
		want    string // the error
		ranges  string // that were asked for
	}{
		"goes on": {[]answer{{body: file, time: monday, cut: 40_000}, {body: file, time: monday, cut: 30_000}, {body: file, time: monday}},
			file, "", "0 40000 70000"},
		"goes on by ETag": {[]answer{{body: file, etag: `"a"`, cut: 40_000}, {body: file, etag: `"a"`}}, file, "", "0 40000"},
		"mirror with an ETag of its own": {[]answer{{body: file, time: monday, etag: `"a"`, cut: 40_000}, {body: file, time: monday, etag: `"b"`}},
			file, "", "0 40000"},
		"server has a short break": {[]answer{{body: file, time: monday, cut: 40_000}, {status: 503}, {body: file, time: monday}},
			file, "", "0 40000 40000"},
		"busy at first": {[]answer{{status: 503}, {body: file, time: monday}}, file, "", "0 0"},
		"weak ETag":     {[]answer{{body: file, etag: `W/"a"`, cut: 40_000}, {body: file, etag: `W/"a"`}}, file, "", "0 0"},
		"no Range":      {[]answer{{body: file, time: monday, cut: 40_000, plain: true}, {body: file, time: monday, plain: true}}, file, "", "0 40000"},
		"new file":      {[]answer{{body: other, time: monday, cut: 40_000}, {body: file, time: tuesday}}, file, "", "0 40000"},
		"other ETag":    {[]answer{{body: other, etag: `"a"`, cut: 40_000}, {body: file, etag: `"b"`, careless: true}}, file, "", "0 40000 0"},
		"other length":  {[]answer{{body: other[:90_000], time: monday, cut: 40_000}, {body: file, time: monday}}, file, "", "0 40000 0"},
		"wrong once":    {[]answer{{body: other, time: monday, cut: 40_000}, {body: file, time: monday}}, file, "", "0 40000 0"},
		"wrong":         {[]answer{{body: other, time: monday, cut: 40_000}, {body: other, time: monday}}, file, "checksum mismatch", "0 40000 0"},
		"wrong at once": {[]answer{{body: other, time: monday}}, file, "checksum mismatch", "0"},
		"gone":          {[]answer{{body: file, time: monday, cut: 40_000}, {status: 404}}, file, "404", "0 40000"},
		"never whole":   {[]answer{{body: file, cut: 40_000}}, file, "unexpected EOF", "0 0 0 0 0"},
	} {
		t.Run(name, func(t *testing.T) {
			var ranges []string
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				a := c.answers[min(len(ranges), len(c.answers)-1)]
				from, _, _ := strings.Cut(strings.TrimPrefix(r.Header.Get("Range"), "bytes="), "-")
				ranges = append(ranges, cmp.Or(from, "0"))
				if enc := r.Header.Get("Accept-Encoding"); enc != "identity" { // packed, an answer has no size
					t.Errorf("asked for %q", enc)
				}
				if a.status != 0 {
					w.WriteHeader(a.status)
					return
				}
				if a.plain {
					r.Header.Del("Range")
				}
				if a.careless {
					r.Header.Del("If-Range")
				}
				if a.etag != "" {
					w.Header().Set("ETag", a.etag)
				}
				w.Header().Set("Content-Type", "application/zip")
				if a.cut > 0 {
					w = &cutWriter{w, a.cut}
				}
				at, _ := http.ParseTime(a.time)
				http.ServeContent(w, r, "", at, bytes.NewReader(a.body))
			}))
			defer s.Close()
			dst := filepath.Join(t.TempDir(), "f")
			need := &space{}
			defer need.release()
			var last int64
			err := download(context.Background(), File{URL: s.URL, Name: "f", SHA256: sum256(c.sum)}, dst, need, func(_ string, done, _ int64) { last = done })
			if got := strings.Join(ranges, " "); got != c.ranges {
				t.Errorf("asked from %s, want %s", got, c.ranges)
			}
			if c.want != "" {
				if err == nil || !strings.Contains(err.Error(), c.want) {
					t.Errorf("got %v, want %q", err, c.want)
				}
				return
			}
			if b, _ := os.ReadFile(dst); err != nil || !bytes.Equal(b, file) {
				t.Errorf("%d bytes, %v", len(b), err)
			}
			if last != int64(len(file)) || need.left != 0 {
				t.Errorf("progress ended at %d, %d bytes still reserved", last, need.left)
			}
		})
	}
}

// SourceForge sends a client with a Referer to a web page, and Go sets one on a redirect.
func TestDownloadRedirect(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/f" {
			http.Redirect(w, r, "/mirror/f", http.StatusFound)
			return
		}
		w.Write([]byte("referer:" + r.Referer()))
	}))
	defer s.Close()
	dst := filepath.Join(t.TempDir(), "f")
	need := &space{}
	defer need.release()
	if err := download(context.Background(), File{URL: s.URL + "/f", Name: "f"}, dst, need, func(string, int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "referer:" {
		t.Errorf("got %q, want no referer", b)
	}
}

// A server with a login: http.get and the downloads take that of the address, also after a redirect on the same
// server. Another one does not get it, and no log and no error shows it.
func TestLoginInURL(t *testing.T) {
	const login = "me:s3cret%2F@"
	var others []string // what another server got
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		others = append(others, r.Header.Get("Authorization")+r.Referer())
		w.Write([]byte("kernel"))
	}))
	defer other.Close()
	var s *httptest.Server
	s = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, pass, _ := r.BasicAuth(); user != "me" || pass != "s3cret/" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/version":
			w.Write([]byte("1.0"))
		case "/relative":
			http.Redirect(w, r, "/initrd", http.StatusFound)
		case "/absolute":
			http.Redirect(w, r, s.URL+"/initrd", http.StatusFound)
		case "/other":
			http.Redirect(w, r, other.URL+"/kernel", http.StatusFound)
		case "/initrd":
			w.Write([]byte("initrd"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer s.Close()
	base := strings.Replace(s.URL, "://", "://"+login, 1)
	var logged bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	defer slog.SetDefault(old)
	run := func(js string) (Result, string, error) {
		dir, data := testEntryDir(t, s.URL, "name: Tool\nboot: {kernel: other, initrd: [relative, absolute]}\n"), t.TempDir()
		os.WriteFile(filepath.Join(dir, "tool", "resolve.js"), []byte("const base = \""+base+"\";\nfunction resolve() {"+js+"}"), 0o644)
		entries, err := loadEntries(dir)
		if err != nil {
			t.Fatal(err)
		}
		res, err := updateEntry(context.Background(), data, entries[0], func(string, int64, int64) {})
		return res, filepath.Join(data, "entries/tool/current"), err
	}
	res, dir, err := run(`log("from", base); return {version: http.get(base + "/version"), files: [{url: base + "/other"}, {url: base + "/relative"}, {url: base + "/absolute"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"other": "kernel", "relative": "initrd", "absolute": "initrd"} {
		if b, _ := os.ReadFile(filepath.Join(dir, name)); string(b) != want {
			t.Errorf("%s: %q", name, b)
		}
	}
	if len(others) == 0 || strings.Join(others, "") != "" {
		t.Errorf("the other server got %q", others)
	}
	if got := strings.Join(res.Log, "\n"); !strings.Contains(got, "://***@") || strings.Contains(got, "s3cret") {
		t.Errorf("log() shows %q", got)
	}
	for _, js := range []string{
		`http.get(base + "/none")`, `http.json(base + "/version")`, `http.json(base + "/none")`, `http.location(base + "/none")`, `page.match(base + "/version", "x")`,
		`http.get(base + "/version", "00")`, `http.get(base.replace(/:\d+$/, ":1"))`, `throw new Error("no " + base)`, `return {version: "1", url: base}`, `return {version: "", url: base}`,
		`return {version: 1, url: base + "/none"}`, `return {version: "1", url: base + "/none"}`, `return {version: "1", url: base + "/initrd", sumsUrl: base + "/version"}`,
		`return {version: "1", url: base + "/initrd", sumsUrl: base + "/none"}`, `return {version: "1", url: base.replace("http", "ftp")}`,
	} {
		if _, _, err := run(js); err == nil || strings.Contains(err.Error(), "s3cret") {
			t.Errorf("%s: %v", js, err)
		} else {
			t.Log(err)
		}
	}
	if strings.Contains(logged.String(), "s3cret") {
		t.Errorf("in the log: %s", &logged)
	}
}

// A file over 4 GiB is in the ISO as several parts of the same name.
func TestExtractISOParts(t *testing.T) {
	first, rest := strings.Repeat("x", 4096), "the rest"
	b := makeISO(t, map[string]string{"big1": first, "big2": rest, "other": "o"})
	b = bytes.ReplaceAll(bytes.ReplaceAll(b, []byte("BIG2"), []byte("BIG1")), []byte("big2"), []byte("big1"))
	b[bytes.Index(b, []byte("BIG1"))-8] |= 0x80 // it goes on
	iso, out := filepath.Join(t.TempDir(), "x.iso"), t.TempDir()
	os.WriteFile(iso, b, 0o644)
	if n, err := extract(iso, out, []string{"*"}, nil); n != 2 || err != nil {
		t.Fatalf("%d files, %v", n, err)
	}
	if got, _ := os.ReadFile(filepath.Join(out, "big1")); string(got) != first+rest {
		t.Errorf("%d bytes, want %d", len(got), len(first+rest))
	}
}

// A .bz2 is unpacked after the check of its checksum.
func TestUpdateBzip2(t *testing.T) {
	u := newTestUpstream(t)
	e := testEntry(t, u.URL, "name: Tool\nscript: sanboot {{.URL}}/tool.iso\n")
	b, _ := base64.StdEncoding.DecodeString("QlpoOTFBWSZTWcHAgOIAAAFBAAAQAkSgADDNAMNGKZcXckU4UJDBwIDi")
	u.release("1.0", "tool.iso.bz2", b, sum256(b))
	data := t.TempDir()
	if _, err := updateEntry(context.Background(), data, e, func(string, int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(data, "entries/tool/1.0/*"))
	if got, _ := os.ReadFile(filepath.Join(data, "entries/tool/1.0/tool.iso")); string(got) != "hello\n" || len(files) != 1 {
		t.Errorf("tool.iso: %q, files %v", got, files)
	}
}

func xzip(t *testing.T, b []byte) string {
	t.Helper()
	var z bytes.Buffer
	w, err := xz.NewWriter(&z)
	if err == nil {
		_, err = w.Write(b)
	}
	if err := errors.Join(err, w.Close()); err != nil {
		t.Fatal(err)
	}
	return z.String()
}

func makeDeb(t *testing.T, files map[string]string) []byte {
	deb := "!<arch>\n"
	for _, f := range [][2]string{{"debian-binary", "2.0\n"}, {"control.tar.xz", "odd"}, {"data.tar.xz", xzip(t, makeTar(t, files, ""))}} {
		deb += fmt.Sprintf("%-48s%-10d`\n%s", f[0], len(f[1]), f[1]) + strings.Repeat("\n", len(f[1])%2)
	}
	return []byte(deb)
}

// Of a Debian package only the named file is kept.
func TestUpdateMember(t *testing.T) {
	u, data := newTestUpstream(t), t.TempDir()
	e := testEntry(t, u.URL, "name: Tool\nboot: {kernel: linux}\n")
	u.files["/a.udeb"] = makeDeb(t, map[string]string{"./usr/lib/modules/7.3/vmlinuz": "kernel", "./usr/lib/other": "other"})
	for member, want := range map[string]string{"usr/lib/modules/*/vmlinuz": "", "boot/*": "the package has no boot/*"} {
		e.Resolve = `function resolve() { return {version: "1", url: "` + u.URL + `/a.udeb", name: "linux", member: "` + member + `"}; }`
		os.RemoveAll(filepath.Join(data, "entries"))
		_, err := updateEntry(context.Background(), data, e, func(string, int64, int64) {})
		b, _ := os.ReadFile(filepath.Join(data, "entries/tool/current/linux"))
		if want == "" && (err != nil || string(b) != "kernel") || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %q, %v", member, b, err)
		}
	}
}

func TestExtractNAR(t *testing.T) {
	var b bytes.Buffer
	z, _ := zstd.NewWriter(&b)
	for _, s := range strings.Fields("nix-archive-1 ( type directory entry ( name a node ( type directory entry ( name initrd node ( type regular executable - contents system ) ) ) ) " +
		"entry ( name link node ( type symlink target name ) ) entry ( name bzImage node ( type regular contents kernel01 ) ) )") {
		s = strings.TrimPrefix(s, "-")
		binary.Write(z, binary.LittleEndian, int64(len(s)))
		z.Write(append([]byte(s), make([]byte, -len(s)&7)...))
	}
	z.Close()
	dir := t.TempDir()
	src := filepath.Join(dir, "x.nar.zst")
	os.WriteFile(src, b.Bytes(), 0o644)
	if n, err := extract(src, dir, []string{"bzImage", "a/initrd"}, nil); n != 2 || err != nil {
		t.Fatalf("%d files, %v", n, err)
	}
	for name, want := range map[string]string{"bzImage": "kernel01", "a/initrd": "system"} {
		if got, _ := os.ReadFile(filepath.Join(dir, name)); string(got) != want {
			t.Errorf("%s is %q, want %q", name, got, want)
		}
	}
	os.WriteFile(src, b.Bytes()[:b.Len()/2], 0o644)
	if _, err := extract(src, dir, []string{"bzImage"}, nil); err == nil {
		t.Error("half an archive is no error")
	}
}
