package server

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// makeZIP takes pairs of a name and a text.
func makeZIP(t *testing.T, change func(*zip.FileHeader), files ...string) string {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i < len(files); i += 2 {
		h := &zip.FileHeader{Name: files[i], Method: zip.Deflate}
		if change != nil {
			change(h)
		}
		w, err := z.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(files[i+1]))
	}
	z.Close()
	return b.String()
}

func TestShellUnpack(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	const path = "/api/uefi-shell/"
	put := func(name, body string) { t.Helper(); ts.want(t, c, "POST", path+name, body, 204, "") }
	left := func() (names []string) {
		list, _ := os.ReadDir(ts.app.shell.dir())
		for _, d := range list {
			names = append(names, d.Name())
		}
		return
	}
	put("bios.zip", makeZIP(t, nil, "7D75/", "", "7D75/E7D75 AMS.1P5", "bios", "7D75/Flash.efi", "tool", "7D75/Anleitung für alle.pdf", "x", "empty.txt", "",
		"__MACOSX/7D75/._Flash.efi", "mac", "../../up.bin", "up"))
	ts.want(t, c, "GET", path+"bios.zip/unpack", "", 200, `{"files":[{"name":"E7D75_AMS.1P5","from":"7D75/E7D75 AMS.1P5","size":4},{"name":"Flash.efi","from":"7D75/Flash.efi","size":4},`+
		`{"name":"up.bin","from":"../../up.bin","size":2}],"left":["7D75/Anleitung für alle.pdf","empty.txt"]}`)
	if n := left(); len(n) != 1 {
		t.Errorf("the question has unpacked it: %q", n)
	}
	ts.want(t, c, "POST", path+"bios.zip/unpack", "", 204, "")
	if got := fmt.Sprint(left()); got != "[E7D75_AMS.1P5 Flash.efi bios.zip up.bin]" {
		t.Error(got)
	}
	if b, _ := os.ReadFile(filepath.Join(ts.app.shell.dir(), "E7D75_AMS.1P5")); string(b) != "bios" {
		t.Errorf("%q", b)
	}
	ts.want(t, c, "POST", path+"bios.zip/unpack", "", 400, "Already there, delete first: E7D75_AMS.1P5, Flash.efi, up.bin")

	// a ZIP whose header says less than there is
	bomb := []byte(makeZIP(t, nil, "bomb.bin", strings.Repeat("0", 5000)))
	size := []byte{0x88, 0x13, 0, 0} // 5000
	for i := bytes.Index(bomb, size); i >= 0; i = bytes.Index(bomb, size) {
		bomb[i], bomb[i+1] = 9, 0
	}
	broken := []byte(makeZIP(t, func(h *zip.FileHeader) { h.Method = zip.Store }, "good.bin", "good", "bad.bin", "contents"))
	broken[bytes.Index(broken, []byte("contents"))] = 'C'
	many := []string{}
	for i := range ts.app.shell.limits.files + 1 {
		many = append(many, fmt.Sprint(i), "x")
	}
	large := []byte(makeZIP(t, nil, "a", "x"))
	copy(large[bytes.Index(large, []byte("PK\x01\x02"))+24:], "\x00\x00\x00\x40") // 1 GiB
	before := len(left())
	for name, x := range map[string]struct{ body, why string }{
		"twice":    {makeZIP(t, nil, "a/README.txt", "1", "b/readme.TXT", "2"), "same name in different folders"},
		"password": {makeZIP(t, func(h *zip.FileHeader) { h.Flags |= 1 }, "a", "x"), "password"},
		"link":     {makeZIP(t, func(h *zip.FileHeader) { h.SetMode(os.ModeSymlink | 0o777) }, "a", "/etc/passwd"), "links"},
		"many":     {makeZIP(t, nil, many...), "more than 200 files"},
		"large":    {string(large), "larger than 512 MiB"},
		"none":     {makeZIP(t, nil, "ä.bin", "x"), "no file that the shell can take"},
		"nozip":    {"text", "no ZIP"},
		"bomb":     {string(bomb), "damaged"},
		"broken":   {string(broken), "damaged"},
	} {
		put(name+".zip", x.body)
		ts.want(t, c, "POST", path+name+".zip/unpack", "", 400, x.why)
		ts.want(t, c, "DELETE", path+name+".zip", "", 204, "")
		if n := left(); len(n) != before {
			t.Errorf("%s leaves %q", name, n)
		}
	}
	ts.want(t, c, "POST", path+"missing.zip/unpack", "", 404, "")
}

// makeTAR takes pairs of a name and a text.
func makeTAR(t *testing.T, change func(*tar.Header), files ...string) string {
	t.Helper()
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for i := 0; i < len(files); i += 2 {
		h := &tar.Header{Name: files[i], Mode: 0o644, Size: int64(len(files[i+1]))}
		if strings.HasSuffix(h.Name, "/") {
			h.Typeflag = tar.TypeDir
		}
		if change != nil {
			change(h)
		}
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(files[i+1])[:h.Size])
	}
	w.Flush()
	if change == nil { // else the size of the last one can be wrong
		w.Close()
	}
	return b.String()
}

func gzipped(s string) string {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	w.Write([]byte(s))
	w.Close()
	return b.String()
}

func TestShellUnpackTAR(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	const path = "/api/uefi-shell/"
	left := func() string {
		list, _ := os.ReadDir(ts.app.shell.dir())
		return fmt.Sprint(list)
	}
	good := makeTAR(t, nil, "./bios/", "", "./bios/E7D75 AMS.1P5", "bios", "./bios/._Flash.efi", "mac", "./bios/Flash.efi", "tool", "ä.pdf", "x", "../../up.bin", "up")
	for name, body := range map[string]string{"a.tar": good, "b.tar.gz": gzipped(good), "c.TGZ": gzipped(good)} {
		ts.want(t, c, "POST", path+name, body, 204, "")
		ts.want(t, c, "GET", path+name+"/unpack", "", 200, `{"files":[{"name":"E7D75_AMS.1P5","from":"bios/E7D75 AMS.1P5","size":4},{"name":"Flash.efi","from":"bios/Flash.efi","size":4},`+
			`{"name":"up.bin","from":"../../up.bin","size":2}],"left":["ä.pdf"]}`)
		ts.want(t, c, "POST", path+name+"/unpack", "", 204, "")
		if b, _ := os.ReadFile(filepath.Join(ts.app.shell.dir(), "E7D75_AMS.1P5")); string(b) != "bios" {
			t.Errorf("%s: %q", name, b)
		}
		ts.want(t, c, "POST", path+name+"/unpack", "", 400, "Already there, delete first")
		// an upload that runs, and a folder, stay
		writeCustom(t, ts.app.about.Data, map[string]string{"uefi-shell/.x.bin" + partSuffix: "", "uefi-shell/sub/x": ""})
		ts.want(t, c, "DELETE", "/api/uefi-shell", "", 204, "")
		if got := left(); got != "[- .x.bin"+partSuffix+" d sub/]" {
			t.Errorf("Delete all leaves %s", got)
		}
	}

	link := func(kind byte) func(*tar.Header) {
		return func(h *tar.Header) { h.Typeflag, h.Linkname, h.Size = kind, "/etc/passwd", 0 }
	}
	many := []string{}
	for i := range ts.app.shell.limits.files + 1 {
		many = append(many, fmt.Sprint(i), "x")
	}
	large := []byte(makeTAR(t, nil, "a", "x"))
	copy(large[124:], "10000000000\x00") // 1 GiB
	sum := 0
	copy(large[148:], "        ")
	for _, b := range large[:512] {
		sum += int(b)
	}
	copy(large[148:], fmt.Sprintf("%06o\x00 ", sum))
	badSum := []byte(gzipped(good))
	badSum[len(badSum)-8] ^= 1
	before := left()
	for name, x := range map[string]struct{ body, why string }{
		"link.tar":    {makeTAR(t, link(tar.TypeSymlink), "a", ""), "links"},
		"hard.tar":    {makeTAR(t, link(tar.TypeLink), "a", ""), "links"},
		"fifo.tar":    {makeTAR(t, link(tar.TypeFifo), "a", ""), "links"},
		"twice.tar":   {makeTAR(t, nil, "a/x", "1", "b/X", "2"), "same name in different folders"},
		"many.tgz":    {gzipped(makeTAR(t, nil, many...)), "more than 200 files"},
		"large.tar":   {string(large), "larger than 512 MiB"},
		"none.tar":    {makeTAR(t, nil, "ä", "x"), "no file that the shell can take"},
		"text.tar":    {"text", "no TAR"},
		"text.tar.gz": {gzipped("text"), "no TAR"},
		"cut.tar":     {good[:2000], "damaged"},
		"cut.tgz":     {gzipped(good)[:100], "damaged"},
		"sum.tgz":     {string(badSum), "damaged"},
		"a.7z":        {"7z", "Only .zip, .tar, .tar.gz and .tgz"},
	} {
		ts.want(t, c, "POST", path+name, x.body, 204, "")
		ts.want(t, c, "GET", path+name+"/unpack", "", 400, x.why)
		ts.want(t, c, "POST", path+name+"/unpack", "", 400, x.why)
		ts.want(t, c, "DELETE", path+name, "", 204, "")
		if got := left(); got != before {
			t.Errorf("%s leaves %s", name, got)
		}
	}
}

// A small gzip with folders without end.
func TestTARBomb(t *testing.T) {
	folder := makeTAR(t, func(*tar.Header) {}, "a/", "")
	b := gzipped(strings.Repeat(folder, 40000)) // 20 MB
	err := eachFile(readTAR(strings.NewReader(b), int64(len(b)), archiveLimits{files: 1, size: 10}), archiveLimits{files: 1, size: 10}, func(archived) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Error(err)
	}
}
