package server

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wubbl0rz/pxechamp/internal/cab"
	"github.com/wubbl0rz/pxechamp/internal/smb/smbtest"
)

func init() { updateCatalog = "http://127.0.0.1:1" } // no test asks the real one

const netINF = "[Version]\r\nClass = Net\r\n[Manufacturer]\r\n%R%=R, NTamd64.10.0\r\n"

// fakeCatalog answers like the Update Catalog, with one driver of the given version.
type fakeCatalog struct {
	version, sum string
	cab          []byte
	downloads    int
}

func (c *fakeCatalog) RoundTrip(r *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	switch {
	case r.URL.Path == "/Search.aspx":
		row := func(id byte, products, version string) {
			fmt.Fprintf(rec, "<tr id=\"%s_R0\">", strings.Repeat(string(id), 36))
			for i, s := range []string{"", "<a>Realtek Net</a>", products, "Drivers", "6/2/2026", version} {
				fmt.Fprintf(rec, "<td class=\"x\" id=\"x_C%d_R0\">\r\n   %s\r\n </td>", i, s)
			}
			io.WriteString(rec, "</tr>")
		}
		row('a', "Windows 11 Client,  version 24H2 and later,  Upgrade &amp; Servicing Drivers", "10.79.50.1003")
		row('b', "Windows 11 Client,  version 24H2 and later,  Upgrade &amp; Servicing Drivers", c.version)
		row('c', "Windows 11 Client,  version 22H2 and later,  Upgrade &amp; Servicing Drivers", "9999.1")
	case r.URL.Path == "/DownloadDialog.aspx":
		if !strings.Contains(r.FormValue("updateIDs"), `"updateID":"`+strings.Repeat("b", 36)+`"`) {
			rec.WriteHeader(http.StatusBadRequest)
			break
		}
		fmt.Fprintf(rec, "downloadInformation[0].files[0].url = 'https://catalog.s.download.windowsupdate.com/x.cab';\ndownloadInformation[0].files[0].sha256 = '%s';", c.sum)
	default:
		c.downloads++
		rec.Write(c.cab)
	}
	res := rec.Result()
	res.Request = r
	return res, nil
}

func (c *fakeCatalog) publish(version string, files ...cab.File) {
	c.version, c.cab = version, cab.Pack(files)
	sum := sha256.Sum256(c.cab)
	c.sum = base64.StdEncoding.EncodeToString(sum[:])
}

func TestUpdateDrivers(t *testing.T) {
	c := &fakeCatalog{}
	withTransport(t, c)
	data := t.TempDir()
	run := func() string {
		var logs []string
		updateDrivers(context.Background(), data, func(s string) { logs = append(logs, s) })
		return strings.Join(logs, "\n")
	}
	have := func(version string) {
		t.Helper()
		dirs, _ := filepath.Glob(filepath.Join(catalogDir(data), "rtl8127_*"))
		if len(dirs) != 1 || filepath.Base(dirs[0]) != "rtl8127_"+version || len(missingDrivers(data)) > 0 {
			t.Errorf("have %v, missing %v, want %s", dirs, missingDrivers(data), version)
		}
	}
	inf := cab.File{Name: "a.inf", Data: []byte(netINF)}

	c.publish("1127.9", inf)
	c.sum = "wrong"
	if s := run(); !strings.Contains(s, "checksum mismatch") || len(missingDrivers(data)) != len(catalogDrivers) {
		t.Errorf("a wrong checksum: %q", s)
	}
	c.publish("1127.9", inf)
	run()
	have("1127.9")
	n := c.downloads
	if run(); c.downloads != n {
		t.Error("downloaded the same again")
	}
	for _, name := range []string{"../a.inf", `x\a.inf`, "a.txt"} { // the last one is no driver
		c.publish("1127.10", cab.File{Name: name, Data: []byte(netINF)})
		run()
		have("1127.9")
	}
	c.publish("1127.10", inf)
	run()
	have("1127.10")
}

func TestPackDrivers(t *testing.T) {
	data := t.TempDir()
	put := func(name, text string) {
		p := filepath.Join(data, driversDir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
	}
	if files, err := cab.Files(packDrivers(data)); err != nil || len(files) != 0 || hasDrivers(data) {
		t.Errorf("without drivers: %v %v", files, err)
	}
	utf16 := "\xff\xfe"
	for _, c := range netINF {
		utf16 += string([]byte{byte(c), 0})
	}
	put("a/NET.INF", utf16)
	put("a/net.sys", "a")
	put("a/net.pdb", "large")
	put("b/deep/net.inf", netINF)
	put("b/deep/net.sys", "b")
	put("disk/disk.inf", strings.Replace(netINF, "Net", "SCSIAdapter", 1))
	put("arm/net.inf", strings.Replace(netINF, "amd64", "arm64", 1))
	files, err := cab.Files(packDrivers(data))
	got := map[string]string{}
	for _, f := range files {
		got[f.Name] = string(f.Data)
	}
	if err != nil || len(got) != 4 || got[`1\net.sys`] != "a" || got[`2\net.sys`] != "b" || got[`1\NET.INF`] != utf16 || !hasDrivers(data) {
		t.Errorf("packed %v, %v", got, err)
	}
}

// TestWindowsDrivers: WinPE and setup.exe get what is in DATA/drivers, and nothing else of DATA.
func TestWindowsDrivers(t *testing.T) {
	ts, addr := withWindows(t, true)
	ts.app.syncShare()
	c, get := ts.loggedIn(t), "/files/"+server2025+"/"
	ts.want(t, c, "GET", "/api/v1/images", "", 200, "could not be downloaded")
	ts.want(t, c, "GET", get+"drivers.cab", "", 200, "MSCF")
	if _, s := ts.call(t, c, "GET", get+"winpeshl.ini", ""); strings.Contains(s, "InstallDrivers") {
		t.Errorf("without drivers: %s", s)
	}
	dir := filepath.Join(ts.app.about.Data, driversDir, "disk")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "disk.inf"), []byte("disk"), 0o644)
	os.Symlink("../../pxechamp.db", filepath.Join(dir, "db"))
	ts.want(t, c, "GET", get+"winpeshl.ini", "", 200, "setup.exe, /InstallDrivers \\\\127.0.0.1\\"+share2025+"\\drivers\r\n")
	share, err := mount(t, addr, ts.app.share.password, share2025)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := share.ReadFile(`drivers\disk\disk.inf`); err != nil || string(b) != "disk" {
		t.Errorf("disk.inf on the share: %q %v", b, err)
	}
	if _, _, err := share.Create(`drivers\disk\db`, smbtest.Read, smbtest.OpenFile); err == nil {
		t.Error("the share follows a link out of the folder")
	}
}
