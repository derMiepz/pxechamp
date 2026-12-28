package server

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeDOS is a CD with a floppy like that of FreeDOS: FDAUTO.BAT has clusters 2 to 9.
func fakeDOS(t *testing.T, contiguous bool) []byte {
	floppy := make([]byte, 1440<<10)
	le.PutUint16(floppy[11:], 512)
	floppy[13], floppy[16] = 1, 2
	le.PutUint16(floppy[14:], 1)
	le.PutUint16(floppy[17:], 224)
	le.PutUint16(floppy[22:], 9)
	for n := 2; n < 10; n++ {
		next := n + 1
		if !contiguous {
			next = n + 2
		}
		at := 512 + n + n/2
		le.PutUint16(floppy[at:], le.Uint16(floppy[at:])|uint16(next<<(4*(n&1))))
	}
	root := 512 * 19
	copy(floppy[root:], "KERNEL  SYS")
	copy(floppy[root+32:], "FDAUTO  BAT ")
	le.PutUint16(floppy[root+32+26:], 2)
	le.PutUint32(floppy[root+32+28:], 3879)
	copy(floppy[512*33:], "@echo off\r\nrem theirs")
	return makeISO(t, map[string]string{"/isolinux/fdlive.img": string(floppy), "/isolinux/isolinux.cfg": "PROMPT 0\nTIMEOUT 500\n"})
}

func TestFreeDOS(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	const path = "/api/freedos"
	data := ts.app.about.Data
	dir := filepath.Join(data, "entries/freedos/current")
	os.MkdirAll(dir, 0o755)
	cd := fakeDOS(t, true)
	os.WriteFile(filepath.Join(dir, "freedos.iso"), cd, 0o644)

	ts.want(t, http.DefaultClient, "GET", path, "", 401, "")
	if got := ts.get(t, "/client/freedos"); got != "#!ipxe\n" {
		t.Errorf("without files: %q", got)
	}
	bios := strings.Repeat("0123456789", 1000)
	ts.want(t, c, "POST", path+"/bios-update-1.23.rom", bios, 204, "")
	ts.want(t, c, "POST", path+"/FLASH.EXE", "tool", 204, "")
	ts.want(t, c, "POST", path+"/tool.zip", makeZIP(t, nil, "x/zz.txt", "z"), 204, "")
	writeCustom(t, data, map[string]string{"freedos/sub/x": ""})
	ts.want(t, c, "GET", path, "", 200, `[{"name":"FLASH.EXE","size":4,"problem":"","folder":false},{"name":"bios-update-1.23.rom","size":10000,"problem":"","folder":false,"dos":"BIOS-U~1.ROM"},`+
		`{"name":"sub","size":0,"problem":"DOS does not get folders","folder":true},{"name":"tool.zip"`)
	ts.want(t, c, "POST", path+"/tool.zip/unpack", "", 204, "")

	script := ts.get(t, "/client/freedos")
	_, url, _ := strings.Cut(script, "sanhook --drive 0x80 http://10.0.0.2")
	url, _, _ = strings.Cut(url, ".img")
	if url == "" || !strings.Contains(script, url+".iso ||\nsanunhook") {
		t.Fatalf("%s", script)
	}
	disk := []byte(ts.get(t, url+".img"))
	part := bytes.NewReader(disk[63*512:])
	for _, name := range []string{"FLASH.EXE", "BIOS-U~1.ROM", "ZZ.TXT"} {
		if !fatHas(part, name) {
			t.Errorf("no %s on the disk", name)
		}
	}
	if fatHas(part, "TOOL.ZIP") || !bytes.Contains(disk, []byte(bios)) || len(disk)%(255*63*512) != 0 {
		t.Errorf("disk of %d bytes", len(disk))
	}
	iso := []byte(ts.get(t, url+".iso"))
	if len(iso) != len(cd) || !bytes.Contains(iso, []byte("if not exist %FDRAMDRV%\\ZZ.TXT goto readonly\r\n")) || bytes.Contains(iso, []byte("rem theirs")) || !bytes.Contains(iso, []byte("\nTIMEOUT 1  \n")) {
		t.Error("the CD does not have our script")
	}

	// a machine that runs keeps its disk, the next one gets the new files
	ts.want(t, c, "DELETE", path+"/bios-update-1.23.rom", "", 204, "")
	if got := ts.get(t, url+".img"); got != string(disk) {
		t.Error("the disk has changed under a machine")
	}
	if now := ts.get(t, "/client/freedos"); now == script {
		t.Error("the next machine gets the old files")
	}
	ts.want(t, http.DefaultClient, "GET", "/custom/freedos/00000000.img", "", 404, "")

	// a CD that is put together in another way starts as it is
	os.WriteFile(filepath.Join(dir, "freedos.iso"), fakeDOS(t, false), 0o644)
	_, url, _ = strings.Cut(ts.get(t, "/client/freedos"), "0xe0 http://10.0.0.2")
	url, _, _ = strings.Cut(url, " ")
	if got := ts.get(t, url); !strings.Contains(got, "rem theirs") {
		t.Error("another CD was changed")
	}
	os.Remove(filepath.Join(dir, "freedos.iso"))
	ts.want(t, http.DefaultClient, "GET", "/client/freedos", "", 200, "#!ipxe\nprompt ")
}

func TestFreeDOSLimit(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	const path = "/api/freedos/"
	writeCustom(t, ts.app.about.Data, map[string]string{"freedos/a.bin": ""})
	os.Truncate(filepath.Join(ts.app.dos.dir(), "a.bin"), dosLimit-3)
	ts.want(t, c, "POST", path+"b.bin", "1234", 413, "DOS gets at most 100 MiB together. This has 4 B, 3 B are left")
	ts.want(t, c, "POST", path+"b.zip", makeZIP(t, nil, "b.bin", "1234"), 204, "") // does not count
	ts.want(t, c, "POST", path+"b.zip/unpack", "", 400, "DOS gets at most")
	ts.want(t, c, "POST", path+"b.bin", "123", 204, "")
	writeCustom(t, ts.app.about.Data, map[string]string{"freedos/c.bin": "x"})
	ts.want(t, c, "GET", "/api/freedos", "", 200, `{"name":"c.bin","size":1,"problem":"DOS gets at most 100 MiB and 500 files"`)
}

func TestDOSName(t *testing.T) {
	seen, got := map[string]bool{}, []string{}
	for _, name := range []string{"FLASH.EXE", "bios-update-1.23.rom", "bios-update-1.24.rom", "7D75v1A+.1P5", "readme", "a.html", "a.htm", "x.tar.gz"} {
		got = append(got, dosName(name, seen))
	}
	if s := fmt.Sprint(got); s != "[FLASH.EXE BIOS-U~1.ROM BIOS-U~2.ROM 7D75V1A.1P5 README A.HTM A~1.HTM XTAR.GZ]" {
		t.Error(s)
	}
}

func TestLayers(t *testing.T) {
	l := layers{bytesAt(2, []byte("abcdef")), bytesAt(4, []byte("XY")), bytesAt(10, []byte("z"))}
	want := "\x00\x00abXYef\x00\x00z"
	for from := range len(want) + 1 {
		b, err := io.ReadAll(io.NewSectionReader(l, int64(from), 100))
		if string(b) != want[from:] || err != nil {
			t.Errorf("from %d: %q, %v", from, b, err)
		}
	}
}
