package server

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

// fakeFAT is a FAT12 file system of 1.44 MB with the empty file /EFI/BOOT/name.
func fakeFAT(name string) []byte {
	b := make([]byte, 1440<<10)
	le.PutUint16(b[11:], 512)
	b[13], b[14], b[16] = 1, 1, 2
	le.PutUint16(b[17:], 224)
	le.PutUint16(b[19:], 2880)
	le.PutUint16(b[22:], 9)
	le.PutUint16(b[510:], 0xaa55)
	copy(b[512:], "\xf0\xff\xff\xff\x4f\x00\xff\x0f") // cluster 2 ends, 3 goes on in 4
	entry := func(at int, name string, attr byte, cluster uint16) {
		copy(b[at:], name)
		b[at+11] = attr
		le.PutUint16(b[at+26:], cluster)
	}
	root, data := 19*512, 33*512
	entry(root, "A LABEL    ", 8, 0)
	entry(root+32, "EFI        ", 16, 2)
	entry(data, "BOOT       ", 16, 3)
	for i := range 16 { // fills the first cluster
		entry(data+512+32*i, "X       EFI", 0, 0)
	}
	entry(data+1024, name, 0, 5)
	return b
}

// fakeDisk is a hard disk with that file system.
func fakeDisk(fat []byte) []byte {
	b := make([]byte, 63*512, 63*512+len(fat))
	b[450] = 6
	le.PutUint32(b[454:], 63)
	le.PutUint32(b[458:], uint32(len(fat)/512))
	le.PutUint16(b[510:], 0xaa55)
	return append(b, fat...)
}

type cdEntry struct {
	platform, media byte
	image           []byte
}

// addBoot makes a boot CD of an ISO.
func addBoot(iso []byte, entries ...cdEntry) []byte {
	iso = append(bytes.Clone(iso), make([]byte, -len(iso)&(isoSector-1))...)
	catalog := make([]byte, isoSector)
	catalog[0], catalog[1] = 1, entries[0].platform
	le.PutUint16(catalog[30:], 0xaa55)
	at := len(iso) + isoSector
	var images []byte
	for i, e := range entries {
		n := 32
		if i > 0 { // a section of its own, with a header
			n = 64 * i
			catalog[n], catalog[n+1] = 0x91, e.platform
			n += 32
		}
		catalog[n], catalog[n+1], catalog[n+6] = 0x88, e.media, 4
		le.PutUint32(catalog[n+8:], uint32((at+len(images))/isoSector))
		images = append(images, e.image...)
		images = append(images, make([]byte, -len(images)&(isoSector-1))...)
	}
	copy(iso[17*isoSector:], "\x00CD001\x01EL TORITO SPECIFICATION")
	clear(iso[17*isoSector+30 : 18*isoSector])
	le.PutUint32(iso[17*isoSector+71:], uint32(len(iso)/isoSector))
	return append(append(iso, catalog...), images...)
}

func TestCD(t *testing.T) {
	fat, other := fakeFAT("BOOTX64 EFI"), fakeFAT("BOOTAA64EFI")
	const none = "its boot program is neither for BIOS nor for 64-bit UEFI"
	for _, c := range []struct {
		name       string
		entries    []cdEntry
		bios, uefi string
		image      int // its size
		err        string
	}{
		{"both", []cdEntry{{0, 0, []byte("isolinux")}, {0xef, 0, fat}}, "--drive 0x80 {{.URL}}/medium.iso", "{{.URL}}/medium.iso", 0, ""},
		{"UEFI only", []cdEntry{{0xef, 0, fat}}, "", "{{.URL}}/medium.iso", 0, ""},
		{"floppy", []cdEntry{{0, 2, other}}, "--drive 0x00 {{.URL}}/medium.img", "", 1440 << 10, ""},
		{"floppy and UEFI", []cdEntry{{0, 2, other}, {0xef, 0, fat}}, "--drive 0x00 {{.URL}}/medium.img", "{{.URL}}/medium.iso", 1440 << 10, ""},
		{"hard disk", []cdEntry{{0, 4, fakeDisk(other)}}, "--drive 0x80 {{.URL}}/medium.img", "", 63*512 + 1440<<10, ""},
		{"hard disk with UEFI", []cdEntry{{0, 4, fakeDisk(fat)}}, "--drive 0x80 {{.URL}}/medium.img", "{{.URL}}/medium.img", 63*512 + 1440<<10, ""},
		{"ARM", []cdEntry{{0xef, 0, other}}, "", "", 0, none},
		{"empty floppy", []cdEntry{{0, 2, make([]byte, 1440<<10)}}, "", "", 0, none},
		{"cut floppy", []cdEntry{{0, 3, fat}}, "", "", 0, none},
	} {
		iso := addBoot(make([]byte, 20*isoSector), c.entries...)
		cd, image, err := readCD(bytes.NewReader(iso), int64(len(iso)))
		if err != nil {
			if err.Error() != c.err {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		size := 0
		if image != nil {
			size = int(image.Size())
		}
		if c.err != "" || cd.BIOS != c.bios || cd.UEFI != c.uefi || size != c.image {
			t.Errorf("%s: %+v, image %d", c.name, *cd, size)
		}
	}
	if _, _, err := readCD(bytes.NewReader(make([]byte, 20*isoSector)), 20*isoSector); err == nil || err.Error() != "it is no boot CD" {
		t.Errorf("no boot CD: %v", err)
	}
}

func FuzzCD(f *testing.F) {
	iso := addBoot(make([]byte, 20*isoSector), cdEntry{0, 4, fakeDisk(fakeFAT("BOOTX64 EFI"))})
	f.Add(iso[17*isoSector:][:512], iso[len(iso)-1440<<10-63*512:][:40<<10])
	f.Fuzz(func(t *testing.T, head, disk []byte) {
		b := bytes.Clone(iso)
		copy(b[17*isoSector:], head)
		copy(b[len(iso)-1440<<10-63*512:], disk)
		readCD(bytes.NewReader(b), int64(len(b)))
	})
}

// An ISO without a Linux is in the menu as a CD, and its boot image is served as a disk of its own.
func TestCDInMenu(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	go ts.app.isos.run()
	floppy := fakeFAT("NOTHING    ")
	iso := addBoot(makeISO(t, map[string]string{"/setup.exe": "x"}), cdEntry{0, 2, floppy})
	ts.want(t, c, "POST", "/api/isos/Old.iso", string(iso), 204, "")
	ts.waitState(t, c, `"state":"ok","text":"Starts like a CD with BIOS, may not work"`)
	id := isoID("Old.iso")
	at := ts.URL + "/files/" + id + "/" + ts.app.isos.file("Old.iso").stamp() + "/" + isoImage
	menu := ts.menu(t)
	if !strings.Contains(menu, " pcbios && item "+id+" Old") || !strings.Contains(menu, "\niseq ${platform} pcbios && sanboot --drive 0x00 http://") || !strings.Contains(menu, isoImage+" ||\ngoto failed\n") {
		t.Fatalf("menu:\n%s", menu)
	}
	resp, err := http.Get(at)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if b, _ := io.ReadAll(resp.Body); resp.StatusCode != 200 || !bytes.Equal(b, floppy) {
		t.Errorf("image: %d, %d bytes", resp.StatusCode, len(b))
	}
}

// What is known not to work stays out of the menu, also when it could start like a CD.
func TestCDNot(t *testing.T) {
	boot := cdEntry{0, 0, []byte("isolinux")}
	for want, files := range map[string]map[string]string{
		"Can't start this Windows: the ISO has no boot/bcd.":   {"/sources/boot.wim": "x"},
		noNetwork + "this system needs a disk or a USB stick.": {"/boot/isoboot": "x"},
		"Starts like a CD with BIOS, may not work":             {"/x": "x"},
	} {
		f, err := os.CreateTemp(t.TempDir(), "")
		if err != nil {
			t.Fatal(err)
		}
		f.Write(addBoot(makeISO(t, files), boot))
		if info := inspectISO(f, "x.iso"); info.verdict() != want {
			t.Errorf("%v: %s", files, info.verdict())
		}
		f.Close()
	}
}
