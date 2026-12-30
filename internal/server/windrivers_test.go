package server

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
		row('b', "Windows 11 Client,  version 24H2 and later,  Upgrade &amp; Servicing Drivers, Windows - Server, version 24H2 and later, Upgrade &amp; Servicing Drivers, Windows Server 2016 and Later Servicing Drivers", c.version)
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
	if files, err := cab.Files(packDrivers(data, 26100)); err != nil || len(files) != 0 {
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
	put("chip/chip.inf", strings.Replace(netINF, "Net", "System", 1))
	put("arm/net.inf", strings.Replace(netINF, "amd64", "arm64", 1))
	files, err := cab.Files(packDrivers(data, 26100))
	got := map[string]string{}
	for _, f := range files {
		got[f.Name] = string(f.Data)
	}
	if err != nil || len(got) != 4 || got[`1\net.sys`] != "a" || got[`2\net.sys`] != "b" || got[`1\NET.INF`] != utf16 {
		t.Errorf("packed %v, %v", got, err)
	}
}

// TestOldWindowsDrivers: a setup before 24H2 knows no /InstallDrivers, its answer file names what is in drivers.cab.
func TestOldWindowsDrivers(t *testing.T) {
	const paths = `<Path>X:\drivers</Path>`
	for build, old := range map[int]bool{19045: true, 20348: true, 26100: false, 0: false} {
		files, err := cab.Files(packDrivers(t.TempDir(), build))
		if err != nil || (len(files) == 1 && files[0].Name == "drivers.xml" && strings.Contains(string(files[0].Data), paths)) != old {
			t.Errorf("%d: %d files, %v", build, len(files), err)
		}
		a := &installAnswers{Keymap: "us", Timezone: "UTC", Disk: "Disk 0"}
		s, err := a.answerFile(&winInstall{old: oldWindows(build)}, "")
		if err != nil || strings.Contains(s, paths) != old || xml.Unmarshal([]byte(s), new(struct{})) != nil {
			t.Errorf("%d: %v\n%s", build, err, s)
		}
	}
}

// TestPickDrivers: of several drivers for one card each Windows gets the one made for it.
func TestPickDrivers(t *testing.T) {
	data := t.TempDir()
	put := func(dir, system, ids, tested string) {
		p := filepath.Join(data, driversDir, dir)
		os.MkdirAll(p, 0o755)
		os.WriteFile(filepath.Join(p, "a.inf"), []byte("[Version]\nClass = Net\nCatalogFile = A.cat\n[Manufacturer]\n%R%=R, "+system+"\n[R."+system+"]\n%D% = I, "+ids+"\n"), 0o644)
		os.WriteFile(filepath.Join(p, "a.cat"), []byte(strings.Join(strings.Split(tested, ""), "\x00")), 0o644)
	}
	check := func(build int, want string) {
		t.Helper()
		var got []string
		for _, p := range pickDrivers(data, build) {
			rel, _ := filepath.Rel(filepath.Join(data, driversDir), filepath.Dir(p))
			got = append(got, rel)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%d gets %v, want %s", build, got, want)
		}
	}
	const card, other = `PCI\VEN_1&DEV_1`, `PCI\VEN_1&DEV_2`
	put("microsoft/new_1", "NTamd64.10.0...16299", card+`&REV_01, `+card, "Server_v100_X64_24H20")
	put("microsoft/old_1", "NTamd64.10.0", card, "Server_v100_X64_RS1")
	put("microsoft/one_1", "NTamd64.10.0", other, "_v100_X64_24H2,_v100_X64_25H2") // the only one for its card
	check(26100, "microsoft/new_1 microsoft/one_1")
	check(0, "microsoft/new_1 microsoft/one_1")
	check(19045, "microsoft/old_1 microsoft/one_1")
	put("too new", "NTamd64.10.0...28000", card, "")
	check(26100, "microsoft/new_1 microsoft/one_1")
	os.RemoveAll(filepath.Join(data, driversDir, "too new"))

	// those of the user come before ours, but not one for another Windows
	put("virtio/w11", "NTamd64.10.0...16299", card, "")
	check(26100, "microsoft/one_1 virtio/w11")
	check(19045, "microsoft/old_1 microsoft/one_1")
	put("virtio/2k25", "NTamd64.10.0...16299", card, "")
	put("virtio/w10", "NTamd64.10.0", card, "")
	check(26100, "microsoft/one_1 virtio/2k25")
	check(22631, "microsoft/one_1 virtio/w11")
	check(19045, "microsoft/one_1 virtio/w10")
	os.RemoveAll(filepath.Join(data, driversDir, "virtio"))
	put("unsigned", "NTamd64.10.0", card, "")
	os.Remove(filepath.Join(data, driversDir, "unsigned", "a.cat"))
	check(26100, "microsoft/new_1 microsoft/one_1 unsigned")
	os.RemoveAll(filepath.Join(data, driversDir, "unsigned"))
	put("server", "NTamd64.10.0.3", card, "") // nobody knows whether it is one
	check(26100, "microsoft/new_1 microsoft/one_1 server")

	files, _ := fs.Glob(withDrivers{os.DirFS(t.TempDir()), data, 19045}, "drivers/*/*/a.*")
	if s := strings.Join(files, " "); s != "drivers/microsoft/new_1/a.cat drivers/microsoft/old_1/a.cat drivers/microsoft/old_1/a.inf drivers/microsoft/one_1/a.cat drivers/microsoft/one_1/a.inf" {
		t.Errorf("on the share of Windows 10: %s", s)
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

// putDriver writes an .inf file with its .cat into the folder dir of DATA/drivers; tested "-": without a .cat.
func putDriver(data, dir, class, system, ids, tested string) {
	p := filepath.Join(data, driversDir, dir)
	os.MkdirAll(p, 0o755)
	os.WriteFile(filepath.Join(p, "a.inf"), []byte("[Version]\nClass = "+class+"\nCatalogFile = A.cat\n[Manufacturer]\n%R%=R, "+system+"\n[R."+system+"]\n%D% = I, "+ids+"\n"), 0o644)
	if tested != "-" {
		os.WriteFile(filepath.Join(p, "a.cat"), []byte(tested), 0o644)
	}
}

func pickedFolders(data string, build int) string {
	var got []string
	for _, p := range pickDrivers(data, build) {
		rel, _ := filepath.Rel(filepath.Join(data, driversDir), filepath.Dir(p))
		got = append(got, rel)
	}
	return strings.Join(got, " ")
}

// TestPickDriversClass: the .inf file of a chipset or an extension has the hardware ID of the card, too, and is no driver for it.
func TestPickDriversClass(t *testing.T) {
	const card = `PCI\VEN_1&DEV_1`
	data := t.TempDir()
	putDriver(data, "chipset", "System", "NTamd64.10.0...22000", card, "")
	putDriver(data, "disk", "SCSIAdapter", "NTamd64.10.0...19041", card, "")
	if got := pickedFolders(data, 26100); got != "chipset disk" {
		t.Errorf("picked %s", got)
	}
	if files, err := cab.Files(packDrivers(data, 26100)); err != nil || len(files) != 2 {
		t.Errorf("WinPE gets %d files, %v", len(files), err)
	}
	data = t.TempDir()
	putDriver(data, "microsoft/netkvm_1", "Net", "NTamd64.10.0...16299", card, "_v100_X64_24H2")
	putDriver(data, "mine", "Extension", "NTamd64.10.0", card, "")
	if got := pickedFolders(data, 26100); got != "microsoft/netkvm_1 mine" {
		t.Errorf("picked %s", got)
	}
}

// TestPickDriversOnce: the files are read once, until one of them changes.
func TestPickDriversOnce(t *testing.T) {
	data := t.TempDir()
	putDriver(data, "a", "Net", "NTamd64.10.0", `PCI\VEN_1&DEV_1`, "")
	putDriver(data, "b", "Net", "NTamd64.10.0...17763", `PCI\VEN_1&DEV_1`, "")
	list := func() string {
		files, _ := fs.Glob(withDrivers{os.DirFS(data), data, 26100}, "drivers/*/a.inf")
		return strings.Join(files, " ")
	}
	if got := list(); got != "drivers/b/a.inf" {
		t.Fatalf("on the share: %s", got)
	}
	// another text with the same size and time: only who reads the file again sees it
	file := filepath.Join(data, driversDir, "a", "a.inf")
	st, _ := os.Stat(file)
	b, _ := os.ReadFile(file)
	os.WriteFile(file, []byte(strings.ReplaceAll(string(b), "DEV_1", "DEV_2")), 0o644)
	os.Chtimes(file, st.ModTime(), st.ModTime())
	for _, build := range []int{26100, 19045} {
		if got := pickedFolders(data, build); got != "b" {
			t.Errorf("%d: read again: %s", build, got)
		}
	}
	if got := list(); got != "drivers/b/a.inf" {
		t.Errorf("read again for the share: %s", got)
	}
	os.Chtimes(file, st.ModTime(), st.ModTime().Add(time.Second))
	if got := pickedFolders(data, 26100); got != "a b" {
		t.Errorf("a file has changed: %s", got)
	}
}

// TestOldWindowsBadDriver: the answer file of an older setup names all that is in the cabinet, and one that Windows refuses could stop it.
func TestOldWindowsBadDriver(t *testing.T) {
	data := t.TempDir()
	putDriver(data, "unsigned", "SCSIAdapter", "NTamd64.10.0", `PCI\VEN_1&DEV_1`, "-")
	putDriver(data, "good", "Net", "NTamd64.10.0", `PCI\VEN_1&DEV_2`, "")
	for build, want := range map[int]string{19045: `1\a.cat 1\a.inf drivers.xml`, 26100: `1\a.cat 1\a.inf 2\a.inf`} {
		files, err := cab.Files(packDrivers(data, build))
		var names []string
		for _, f := range files {
			names = append(names, f.Name)
		}
		if got := strings.Join(names, " "); err != nil || got != want {
			t.Errorf("%d: %s %v, want %s", build, got, err, want)
		}
	}
}

// TestDriverPath: only a folder in DATA/drivers can name a Windows, not the path of DATA.
func TestDriverPath(t *testing.T) {
	data := filepath.Join(t.TempDir(), "w11", "pxechamp")
	putDriver(data, "old", "Net", "NTamd64.10.0", `PCI\VEN_1&DEV_1`, "")
	putDriver(data, "w11", "Net", "NTamd64.10.0", `PCI\VEN_1&DEV_2`, "")
	app := &webApp{about: about{Data: data}, upd: &updater{}}
	packs, err := app.driverPacks()
	if err != nil || len(packs) != 2 || packs[0].Drivers[0].Windows != "" || packs[1].Drivers[0].Windows != "Windows 11" {
		t.Errorf("%+v %v", packs, err)
	}
}

type slowCatalog struct{ http.RoundTripper }

func (c slowCatalog) RoundTrip(r *http.Request) (*http.Response, error) {
	select {
	case <-r.Context().Done():
		return nil, r.Context().Err()
	case <-time.After(100 * time.Millisecond):
		return c.RoundTripper.RoundTrip(r)
	}
}

// TestUpdateDriversSlow: on a slow line all drivers come, each has its own time.
func TestUpdateDriversSlow(t *testing.T) {
	old := hookTimeout
	hookTimeout = time.Second
	t.Cleanup(func() { hookTimeout = old })
	c := &fakeCatalog{}
	c.publish("1127.9", cab.File{Name: "a.inf", Data: []byte(netINF)})
	withTransport(t, slowCatalog{c})
	data := t.TempDir()
	updateDrivers(context.Background(), data, func(string) {})
	if m := missingDrivers(data); len(m) > 0 {
		t.Errorf("missing: %v", m)
	}
}

// TestDriverLoads: a machine loads the drivers for its Windows, not those for each.
func TestDriverLoads(t *testing.T) {
	ts := newTestApp(t)
	data := ts.app.about.Data
	putDriver(data, "microsoft/net_1", "Net", "NTamd64.10.0", `PCI\VEN_1&DEV_1`, "_v100_X64_24H2")
	putDriver(data, "microsoft/net-old_1", "Net", "NTamd64.10.0", `PCI\VEN_1&DEV_1`, "_v100_X64_RS1")
	for _, c := range [][2]string{{"", "net_1"}, {"19045.1", "net-old_1"}} {
		version, want := c[0], c[1]
		if version != "" {
			install(t, data, "windows-10-pro", version)
		}
		packs, err := ts.app.driverPacks()
		var loads []string
		for _, p := range packs {
			if p.Loads > 0 {
				loads = append(loads, p.Name)
			}
		}
		if got := strings.Join(loads, " "); err != nil || got != want {
			t.Errorf("Windows %q loads %s %v, want %s", version, got, err, want)
		}
	}
}
