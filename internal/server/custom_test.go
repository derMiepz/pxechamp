package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCustom(t *testing.T, data string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(data, "custom", name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// The files for the UEFI Shell: only plain ones with a name that cannot break the script.
func TestUEFIShellFiles(t *testing.T) {
	ts := newTestApp(t, func() []*Entry { e, _ := loadEntries(""); return e }()...)
	data := ts.app.about.Data
	if menu := ts.menu(t); !strings.Contains(menu, "\n:uefi-shell\n"+notSigned+loadCustom+"chain ") {
		t.Errorf("the shell does not ask for its files:\n%s", menu)
	}
	ts.want(t, http.DefaultClient, "GET", "/client/uefi-shell", "", 200, "#!ipxe\n")
	writeCustom(t, data, map[string]string{"uefi-shell/BIOS_1.F39": "bios", "uefi-shell/a b.efi": "", "uefi-shell/x||exit": "",
		"uefi-shell/${server}": "", "uefi-shell/.hidden": "", "uefi-shell/sub/x.efi": ""})
	os.Symlink("/etc/passwd", filepath.Join(data, "custom/uefi-shell/link"))
	want := "#!ipxe\ninitrd --timeout 60000 --name BIOS_1.F39 http://10.0.0.2/custom/uefi-shell/BIOS_1.F39 || prompt --timeout 10000 BIOS_1.F39 did not load, press any key to go on without it ||\n"
	if _, list := ts.call(t, http.DefaultClient, "GET", "/client/uefi-shell", ""); list != want {
		t.Errorf("want %q, got %q", want, list)
	}
	if status, body := ts.call(t, http.DefaultClient, "GET", "/custom/uefi-shell/BIOS_1.F39", ""); status != 200 || body != "bios" {
		t.Errorf("%d %q", status, body)
	}
}

// Nothing else of the folder is served.
func TestCustomFiles(t *testing.T) {
	ts := newTestApp(t)
	writeCustom(t, ts.app.about.Data, map[string]string{"install.sh": "no", "uefi-shell/a b": "no", "uefi-shell/.x": "no", "isos/x.iso": "no", "image-plugins/tinycore/entry.yaml": "no"})
	for _, path := range []string{"/custom/install.sh", "/install.sh", "/custom/uefi-shell/", "/custom/uefi-shell/a%20b", "/custom/uefi-shell/.x", "/custom/uefi-shell/..%2finstall.sh",
		"/custom/isos/x.iso", "/custom/image-plugins/tinycore/entry.yaml"} {
		if status, body := ts.call(t, http.DefaultClient, "GET", path, ""); status != 404 && !strings.Contains(body, "<html") || body == "no" {
			t.Errorf("%s: %d %.80q", path, status, body)
		}
	}
}
