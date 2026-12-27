package server

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// esxiISO has the names of an ISO of ESXi and made-up contents.
func esxiISO(t *testing.T) []byte {
	return makeISO(t, map[string]string{
		"/BOOT.CFG": "bootstate=0\ntitle=Loading ESXi installer\ntimeout=5\nprefix=\nkernel=/b.b00\nkernelopt=runweasel cdromBoot\n" +
			"modules=/jumpstrt.gz --- /useropts.gz --- /k.b00 --- /s.v00\nbuild=8.0.3-0.0.1\nupdated=0\n",
		"/EFI/BOOT/BOOTX64.EFI": "loader", "/B.B00": "kernel", "/S.V00": "module"})
}

func TestESXi(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	go ts.app.isos.run()
	ts.want(t, c, "POST", "/api/isos/VMware.iso", string(addBoot(esxiISO(t), cdEntry{0, 0, []byte("isolinux")})), 204, "")
	ts.waitState(t, c, `"name":"VMware ESXi 8.0.3"`)
	ts.waitState(t, c, `"state":"ok","text":"Should start with BIOS and UEFI · needs about 8 GB of RAM"`)
	at := ts.URL + "/files/" + isoID("VMware.iso") + "/" + ts.app.isos.file("VMware.iso").stamp()
	menu := ts.menu(t)
	if !strings.Contains(menu, "/efi/boot/bootx64.efi -c http://") || !strings.Contains(menu, "/boot.cfg || goto failed\nboot || goto failed\n") || !strings.Contains(menu, " pcbios && sanboot --drive 0x80 http://") || !strings.Contains(menu, " item "+isoID("VMware.iso")+" VMware ESXi 8.0.3") {
		t.Errorf("menu:\n%s", menu)
	}
	for name, want := range map[string]string{
		"efi/boot/bootx64.efi": "loader", "b.b00": "kernel", "S.V00": "module",
		"boot.cfg": "prefix=" + at + "\nbootstate=0\ntitle=Loading ESXi installer\ntimeout=5\nkernel=b.b00\nkernelopt=runweasel\n" +
			"modules=jumpstrt.gz --- useropts.gz --- k.b00 --- s.v00\nbuild=8.0.3-0.0.1\nupdated=0\n",
	} {
		resp, err := http.Get(at + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || string(b) != want {
			t.Errorf("%s: %d %q", name, resp.StatusCode, b)
		}
	}
}
