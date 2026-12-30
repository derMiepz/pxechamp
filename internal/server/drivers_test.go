package server

import (
	"bytes"
	"cmp"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wubbl0rz/pxechamp/internal/cab"
)

const cardINF = `; a card
[Version]
Class = "Net" ; not a disk
Provider = %Maker%
DriverVer = 6/2/2025,1.2.3.4
CatalogFile.NTamd64 = card.cat
[Manufacturer]
%Maker% = Cards, NTx86, NTamd64.10.0...22000, NTamd64.10.0...26100
[Cards.NTamd64.10.0...22000]
%Fast% = Install, PCI\VEN_1234&DEV_0001
%Fast% = Install, PCI\VEN_1234&DEV_0002
"Slow; card" = Install, PCI\VEN_1234&DEV_0003
[SourceDisksFiles]
card.sys = 1
[Strings]
maker = "Card ""Inc"""
Fast = "Fast card"
`

func TestReadINF(t *testing.T) {
	name := filepath.Join(t.TempDir(), "card.inf")
	read := func(text string) inf {
		os.WriteFile(name, []byte(text), 0o644)
		return readINF(filepath.Dir(name), filepath.Base(name))
	}
	want := inf{class: "Net", provider: `Card "Inc"`, version: "1.2.3.4", date: "2025-06-02", devices: []string{"Fast card", "Slow; card"}, amd64: true,
		build: 22000, models: []infModels{{22000, []string{`PCI\VEN_1234&DEV_0001`, `PCI\VEN_1234&DEV_0002`, `PCI\VEN_1234&DEV_0003`}}, {26100, nil}}, catalogs: []string{"card.cat"}, programs: []string{"card.sys"}}
	i := read(cardINF)
	if !reflect.DeepEqual(i, want) {
		t.Errorf("got  %+v\nwant %+v", i, want)
	}
	if s := i.windows(); s != "Windows 11" || !i.inWinPE() {
		t.Errorf("for %q, network %v", s, i.inWinPE())
	}
	for _, c := range []struct{ old, new, files, want string }{
		{"", "", "card.sys card.cat", ""},
		{"", "", "card.sy_ card.cat", ""},
		{"", "", "card.cat", "card.sys is missing"},
		{"", "", "card.sys", "Not signed"},
		{"CatalogFile", ";", "card.sys card.cat", "Not signed"},
		{"NTamd64", "NTarm64", "card.sys card.cat", "Only for ARM"},
		{"NTamd64", "NTia64", "card.sys card.cat", "Only for 32-bit Windows"},
	} {
		files := map[string]bool{}
		for _, f := range strings.Fields(c.files) {
			files[f] = true
		}
		if s := read(strings.NewReplacer(cmp.Or(c.old, "-"), c.new).Replace(cardINF)).problem(files); !strings.HasPrefix(s, c.want) || c.want == "" && s != "" {
			t.Errorf("%+v: %q", c, s)
		}
	}
	if i := read(cardINF + "[Install]\n*IfType = 71 ; Wi-Fi\n"); i.class != "Wi-Fi" || i.inWinPE() {
		t.Errorf("Wi-Fi: %q", i.class)
	}
	read("")
	read("[")
}

func TestDriverPage(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	const path = "/api/drivers"
	dir := ts.app.driversDir()
	list := func() (packs []driverPack) {
		t.Helper()
		_, b := ts.call(t, c, "GET", path, "")
		if err := json.Unmarshal([]byte(b), &packs); err != nil {
			t.Fatal(err, b)
		}
		return packs
	}
	ts.want(t, http.DefaultClient, "POST", path+"/a.zip", "x", 401, "")
	ts.want(t, c, "GET", path, "", 200, "[]")

	// a .zip stays packed until somebody says yes
	good := map[string]string{"net/card.inf": cardINF, "net/x64/card.sys": "sys", "net/card.cat": "cat", "disk/disk.inf": strings.Replace(cardINF, "Net", "Display", 1), "__MACOSX/net/._card.inf": "", "readme": ""}
	ts.want(t, c, "POST", path+"/My%20card.zip", zipped(t, good), 204, "")
	if p := list(); len(p) != 1 || !p[0].Archive || p[0].Found != 2 || len(p[0].Drivers) != 0 || len(pickDrivers(ts.app.about.Data, 0)) > 0 {
		t.Errorf("packed: %+v", p)
	}
	ts.want(t, c, "POST", path+"/my%20CARD.cab", "x", 409, "") // its folder would be the same for Windows
	ts.want(t, c, "POST", path+"/My%20card.zip/unpack", "", 204, "")
	p := list()
	if len(p) != 1 || p[0].Name != "My card" || p[0].Archive || len(p[0].Drivers) != 2 || p[0].Loads != int64(len(cardINF)+6) {
		t.Fatalf("unpacked: %+v", p)
	}
	if d := p[0].Drivers[0]; d != (driverJSON{File: "net/card.inf", Name: "Fast card", Devices: 2, Class: "Net", Provider: `Card "Inc"`, Version: "1.2.3.4", Date: "2025-06-02", Windows: "Windows 11"}) {
		t.Errorf("the usable one comes first: %+v", d)
	}
	if d := p[0].Drivers[1]; d.Problem != "card.sys is missing" {
		t.Errorf("%+v", d)
	}
	files, err := cab.Files(packDrivers(ts.app.about.Data, 26100))
	if err != nil || len(files) != 3 || files[2].Name != `1\x64\card.sys` {
		t.Errorf("WinPE gets %d files, %v", len(files), err)
	}
	ts.want(t, c, "POST", path+"/My%20card.zip", zipped(t, good), 409, "My card is there already")
	ts.want(t, c, "POST", path+"/My%20card/unpack", "", 400, "unpacked already")

	// a .cab, and a folder
	ts.want(t, c, "POST", path+"/b.CAB", string(cab.Pack([]cab.File{{Name: `x\card.inf`, Data: []byte(cardINF)}})), 204, "")
	ts.want(t, c, "POST", path+"/b.CAB/unpack", "", 204, "")
	folder := func(name string, files ...string) (int, string) {
		var b bytes.Buffer
		m := multipart.NewWriter(&b)
		for _, f := range files {
			w, _ := m.CreateFormFile(url.PathEscape(f), "x")
			w.Write([]byte(cardINF))
		}
		m.Close()
		resp, err := c.Post(ts.URL+path+"/"+name, m.FormDataContentType(), &b)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		text := new(bytes.Buffer)
		text.ReadFrom(resp.Body)
		return resp.StatusCode, text.String()
	}
	if status, s := folder("Folder", "sub dir/ä.inf", "card.sys"); status != 204 {
		t.Errorf("a folder: %d %s", status, s)
	}
	if _, err := os.Stat(filepath.Join(dir, "Folder", "sub dir", "ä.inf")); err != nil {
		t.Error(err)
	}
	for _, f := range [][]string{{"../../x.inf"}, {"/x.inf"}, {"a.inf", "a.inf"}, {"a.txt"}, {}, {"a:b.inf"}, {`..\x.inf`}} {
		if status, s := folder("bad", f...); status != 400 {
			t.Errorf("%q: %d %s", f, status, s)
		}
	}

	// what does not work leaves nothing
	for name, files := range map[string]map[string]string{"up": {"../x.inf": ""}, "abs": {"/x.inf": ""}, "back": {`..\x.inf`: ""}, "clash": {"x.inf": "", "x.inf/y": ""}} {
		ts.want(t, c, "POST", path+"/"+name+".zip", zipped(t, files), 204, "")
		ts.want(t, c, "POST", path+"/"+name+".zip/unpack", "", 400, "")
		ts.want(t, c, "DELETE", path+"/"+name+".zip", "", 204, "")
	}
	ts.want(t, c, "POST", path+"/c.zip", zipped(t, map[string]string{"setup.exe": "MZ"}), 400, "no .inf file")
	ts.want(t, c, "POST", path+"/c.zip", zipped(t, map[string]string{"x.inf": "", "l": "link"}), 400, "links")
	ts.want(t, c, "POST", path+"/c.zip", "MZ", 400, "neither")
	ts.want(t, c, "POST", path+"/c.cab", "MSCF", 400, "damaged")
	ts.want(t, c, "POST", path+"/setup.exe", "MZ", 400, "An installer")
	for _, bad := range []string{"microsoft.zip", ".x.zip", "a%2Fb.zip", "..%2Fx.zip", "a%3Ab.zip", ".zip"} {
		ts.want(t, c, "POST", path+"/"+bad, "x", 400, "The name does not work")
	}
	if p := list(); len(p) != 3 {
		t.Errorf("left: %+v", p)
	}
	if left, _ := os.ReadDir(filepath.Join(ts.app.about.Data, "tmp")); len(left) != 0 {
		t.Errorf("left in tmp: %v", left)
	}

	// those of PXEChamp stay, and what was put there by hand is shown
	own := filepath.Join(catalogDir(ts.app.about.Data), "rtl8127_1")
	os.MkdirAll(own, 0o755)
	os.WriteFile(filepath.Join(own, "card.inf"), []byte(cardINF), 0o644)
	os.WriteFile(filepath.Join(dir, "loose.inf"), []byte(cardINF), 0o644)
	ts.want(t, c, "GET", path, "", 200, `{"name":"rtl8127_1","size":`)
	if p := list(); len(p) != 5 || !p[3].Own || p[4].Name != "" || len(p[4].Drivers) != 1 {
		t.Errorf("own and loose: %+v", p)
	}
	for _, name := range []string{"rtl8127_1", "microsoft", "loose.inf", "..", "none"} {
		ts.want(t, c, "DELETE", path+"/"+url.PathEscape(name), "", 404, "")
	}
	ts.want(t, c, "DELETE", path+"/My%20card", "", 204, "")
	if _, err := os.Stat(filepath.Join(dir, "My card")); err == nil {
		t.Error("still there")
	}
}
