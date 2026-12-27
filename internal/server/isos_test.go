package server

import (
	"bytes"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wubbl0rz/pxechamp/internal/isofs"
)

// liveISO is an ISO that can start, with the rule live-boot.
func liveISO(t *testing.T) []byte {
	files := map[string]string{"/.disk/info": "", "/boot/grub/grub.cfg": "menuentry x {\nlinux /live/vmlinuz boot=live quiet\ninitrd /live/initrd.img\n}"}
	for name, text := range liveFiles(fakeInitramfs("lib/live/boot/9990-mount-http.sh", "e1000e.ko", "r8169.ko")) {
		files["/"+name] = text
	}
	return makeISO(t, files)
}

// waitState waits until the images have want.
func (ts *testApp) waitState(t *testing.T, c *http.Client, want string) {
	t.Helper()
	body := ""
	for range 100 {
		if _, body = ts.call(t, c, "GET", "/api/v1/images", ""); strings.Contains(body, want) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	_, isos, _ := strings.Cut(body, `"isos":`)
	t.Fatalf("no %s in the images: %.600s", want, isos)
}

func TestISOFolder(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	go ts.app.isos.run()
	iso := liveISO(t)
	path := "/api/isos/" + url.PathEscape("My Live-1.0 amd64.iso")
	id := isoID("My Live-1.0 amd64.iso")

	if code, _ := ts.call(t, http.DefaultClient, "POST", path, string(iso)); code != 401 {
		t.Fatalf("upload without login: %d", code)
	}
	ts.want(t, c, "POST", "/api/isos/x.txt", "x", 400, "no .iso file")
	ts.want(t, c, "POST", "/api/isos/..%2Fx.iso", "x", 400, "can't have this name")
	ts.want(t, c, "POST", path, string(iso), 204, "")
	ts.want(t, c, "POST", path, string(iso), 409, "delete it first")
	ts.waitState(t, c, `"state":"ok","text":"Should start with BIOS · needs about 2 GB of RAM"`)
	ts.waitState(t, c, `"own":"iso","iso":"My Live-1.0 amd64.iso"`)

	menu := ts.menu(t)
	at := "/files/" + id + "/" + ts.app.isos.file("My Live-1.0 amd64.iso").stamp() + "/"
	for _, want := range []string{"item " + id + " My Live 1.0", at + "live/vmlinuz fetch=", at + "live/filesystem.squashfs boot=live quiet"} {
		if !strings.Contains(menu, want) {
			t.Fatalf("no %q in the menu:\n%s", want, menu)
		}
	}

	// it can be the next boot of a machine
	if to, ok := ts.app.target(id, "bios"); !ok || to.problem != "" || to.label != "My Live 1.0" || len(to.files) != 2 {
		t.Errorf("as the next boot: %+v", to)
	}
	if to, _ := ts.app.target(id, "efi"); to.problem != "does not boot on UEFI" {
		t.Errorf("as the next boot with UEFI: %+v", to)
	}

	// the files come from inside the ISO, and the ISO itself
	get := func(name, ranges string) (int, string) {
		req, _ := http.NewRequest("GET", ts.URL+at+name, nil)
		if ranges != "" {
			req.Header.Set("Range", ranges)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if code, body := get("live/vmlinuz", ""); code != 200 || body != fakeKernel("6.12.1") {
		t.Errorf("kernel: %d, %d bytes", code, len(body))
	}
	if code, body := get("live/filesystem.squashfs", "bytes=4990-"); code != 206 || body != "xxxxxxxxxx" {
		t.Errorf("range: %d %q", code, body)
	}
	if code, body := get(isoMedium, ""); code != 200 || body != string(iso) {
		t.Errorf("medium: %d, %d bytes", code, len(body))
	}
	if code, _ := get("live/none", ""); code != 404 {
		t.Errorf("a file that is not there: %d", code)
	}

	ts.want(t, c, "PUT", path, `{"name":"a || b"}`, 400, "letters")
	ts.want(t, c, "PUT", path, `{"name":"Our live system"}`, 204, "")
	ts.want(t, c, "PUT", "/api/entries/"+id, `{"args":"nomodeset"}`, 204, "")
	if menu := ts.menu(t); !strings.Contains(menu, "item "+id+" Our live system") || !strings.Contains(menu, "${watchargs} nomodeset") {
		t.Fatalf("not renamed or no arguments:\n%s", menu)
	}
	ts.want(t, c, "PUT", "/api/entries/"+id, `{"enabled":false}`, 400, "as long as its ISO is there")
	setEnabled(ts.app.db, id, false) // as it was possible once

	// the file goes for a while: name and arguments stay, and it is in the menu again
	file := filepath.Join(ts.app.isos.dir, "My Live-1.0 amd64.iso")
	os.Rename(file, file+".away")
	ts.waitState(t, c, `"isos":[]`)
	os.Rename(file+".away", file)
	ts.waitState(t, c, `"name":"Our live system"`)
	if menu := ts.menu(t); !strings.Contains(menu, "item "+id+" Our live system") || !strings.Contains(menu, "${watchargs} nomodeset") {
		t.Fatal("not in the menu, or without its name and arguments")
	}

	ts.next(t, mac1, "pcbios")
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"`+id+`"}`, 204, "")
	ts.want(t, c, "DELETE", path, "", 204, "")
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"next":null`)
	ts.waitState(t, c, `"isos":[]`)
	if _, err := os.Stat(file); err == nil || strings.Contains(ts.menu(t), id) {
		t.Fatalf("not deleted: %v", err)
	}
	ts.want(t, c, "DELETE", path, "", 404, "no ISO")
}

// An ISO that is copied in: nothing looks into it before it is complete and quiet, and nobody gets it.
func TestISOCopiedIn(t *testing.T) {
	defer func(d time.Duration) { isoQuiet = d }(isoQuiet)
	isoQuiet = 100 * time.Millisecond
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	iso, s := liveISO(t), ts.app.isos
	os.MkdirAll(s.dir, 0o755)
	file := filepath.Join(s.dir, "Copy.ISO")
	get := func(path string) int { code, _ := ts.call(t, http.DefaultClient, "GET", path, ""); return code }
	os.WriteFile(filepath.Join(s.dir, ".Copy.iso.Ab3d"), iso, 0o644) // rsync
	os.WriteFile(filepath.Join(s.dir, "x.iso.part"), iso, 0o644)     // a browser
	for _, n := range []int{10_000, len(iso) - 10_000} {
		os.WriteFile(file, iso[:n], 0o644)
		for range 3 { // also when it has stopped
			s.scan(true)
			time.Sleep(isoQuiet)
		}
		if f := s.file("Copy.ISO"); f == nil || f.info != nil || len(s.list()) != 1 {
			t.Fatalf("looked into it with %d bytes: %+v", n, s.list())
		}
		ts.want(t, c, "GET", "/api/v1/images", "", 200, `"state":"copying"`)
	}
	os.WriteFile(file, iso, 0o644)
	s.scan(true)
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"state":"checking"`)
	time.Sleep(isoQuiet)
	s.scan(true)
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"state":"ok"`)
	id, old := isoID("Copy.ISO"), s.file("Copy.ISO")
	if !strings.Contains(ts.menu(t), "item "+id) || get("/custom/isos/Copy.ISO") != 404 {
		t.Fatal("not in the menu, or everybody gets the whole ISO")
	}

	// another one takes its place while a machine loads: what is open stays, the rest is no longer there
	img, err := old.open()
	if err != nil {
		t.Fatal(err)
	}
	url := "/files/" + id + "/" + old.stamp() + "/live/vmlinuz"
	os.WriteFile(file+".new", append(iso, 0), 0o644)
	os.Rename(file+".new", file)
	if b, err := fs.ReadFile(img, "live/vmlinuz"); err != nil || string(b) != fakeKernel("6.12.1") || get(url) != 200 {
		t.Errorf("the replaced ISO: %d bytes, %v", len(b), err)
	}
	s.scan(true)
	time.Sleep(isoQuiet)
	s.scan(true)
	if get(url) != 404 || !strings.Contains(ts.menu(t), s.file("Copy.ISO").stamp()) {
		t.Error("a file of the new ISO for a machine that started the old one")
	}
	// written into: an error, no wrong data
	img, _ = s.file("Copy.ISO").open()
	f, _ := os.OpenFile(file, os.O_WRONLY|os.O_APPEND, 0)
	f.Write([]byte("x"))
	f.Close()
	if _, err := fs.ReadFile(img, "live/vmlinuz"); err == nil {
		t.Error("no error from an ISO that has changed")
	}
}

// Who sees that an ISO is ok finds it in the menu, too: its entry comes first.
func TestISOEntryFirst(t *testing.T) {
	ts := newTestApp(t)
	s := ts.app.isos
	os.WriteFile(filepath.Join(s.dir, "Live.iso"), liveISO(t), 0o644)
	s.whole["Live.iso"] = true // no wait
	ts.app.upd.mu.Lock()       // no entry can be added
	done := make(chan bool)
	go func() { s.scan(true); close(done) }()
	time.Sleep(300 * time.Millisecond)
	early := s.file("Live.iso")
	ts.app.upd.mu.Unlock()
	<-done
	if early != nil && early.info != nil {
		t.Error("the ISO is ok before its entry is there")
	}
	if f := s.file("Live.iso"); f == nil || f.info == nil || ts.app.upd.entry(f.ID) == nil {
		t.Errorf("not in the menu: %+v", f)
	}
}

// The size that ISOs say is never more than that of the file.
func TestISOSize(t *testing.T) {
	for _, name := range realISOs(t) {
		f, err := os.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		st, _ := f.Stat()
		if n := isofs.Size(f); n > st.Size() || n == 0 {
			t.Errorf("%s: says %d of %d bytes", name, n, st.Size())
		}
	}
}

// An upload that breaks off leaves nothing.
func TestISOUploadCutOff(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	req, _ := http.NewRequest("POST", ts.URL+"/api/isos/x.iso", io.MultiReader(bytes.NewReader(make([]byte, 100_000)), brokenReader{}))
	req.ContentLength = 1 << 20
	if resp, err := c.Do(req); err == nil {
		resp.Body.Close()
	}
	for i := 0; ; i++ {
		files, _ := os.ReadDir(ts.app.isos.dir)
		if len(files) == 0 {
			break
		}
		if i == 50 {
			t.Fatalf("left: %v", files)
		}
		time.Sleep(50 * time.Millisecond)
	}
	req, _ = http.NewRequest("POST", ts.URL+"/api/isos/x.iso", brokenReader{})
	req.ContentLength = 1 << 60
	if resp, err := c.Do(req); err == nil && resp.StatusCode != http.StatusInsufficientStorage {
		t.Errorf("an ISO larger than the disk: %s", resp.Status)
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, io.ErrClosedPipe }

// realISOs are the ISOs in the folder PXECHAMP_ISOS, for the tests that want real ones.
func realISOs(t *testing.T) []string {
	isos, _ := filepath.Glob(filepath.Join(os.Getenv("PXECHAMP_ISOS"), "*.iso"))
	if os.Getenv("PXECHAMP_ISOS") == "" || len(isos) == 0 {
		t.Skip("no ISOs: set PXECHAMP_ISOS to their folder")
	}
	return isos
}
