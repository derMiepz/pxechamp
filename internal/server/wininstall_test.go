package server

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestQuickWindows: Windows Setup of a machine offers its disks, gets the answer file once, and the new Windows reports.
func TestQuickWindows(t *testing.T) {
	ts, _ := withWindows(t, true)
	sources := filepath.Join(ts.app.about.Data, "entries", server2025, "26100.1/sources")
	os.Remove(filepath.Join(sources, "install.esd"))
	os.WriteFile(filepath.Join(sources, "install.wim"), []byte(fakeWIM(
		winImage{"Windows Server 2025 SERVERSTANDARDCORE", "Server Core", 9, 26100, "Windows Server 2025 Standard"},
		winImage{"Windows Server 2025 SERVERSTANDARD", "Server", 9, 26100, "Windows Server 2025 Standard (Desktop Experience)"})), 0o644)
	ts.app.syncShare()
	c := ts.loggedIn(t)
	http.Get(ts.URL + "/client/next?platform=efi&mac=" + mac1)
	const quick = "quick-install/" + server2025
	menu := ts.menu(t)
	for _, want := range []string{"item quick-install Quick install", "\n:quick-install\nset target " + quick + "\n", "\n:" + quick + "\n", "/quick/winpeshl.ini winpeshl.ini", "/quick/pxechamp.cmd pxechamp.cmd", "/"+server2025+"/winpeshl.ini winpeshl.ini", "\n:" + server2025 + "\n"} {
		if !strings.Contains(menu, want) {
			t.Errorf("the menu lacks %q:\n%s", want, menu)
		}
	}
	if ini, _ := io.ReadAll(must(windowsFS{app: ts.app, id: share2025}.Open("winpeshl.ini"))); strings.Contains(string(ini), "pxechamp-screen") {
		t.Errorf("the normal entry: %s", ini)
	}
	if ini, _ := io.ReadAll(must(windowsFS{app: ts.app, id: share2025}.Open("quick/winpeshl.ini"))); !strings.Contains(string(ini), "pxechamp-screen.exe, setup \\\\") {
		t.Errorf("Quick install: %s", ini)
	}
	ts.want(t, c, "GET", "/files/"+server2025+"/quick/winpeshl.ini", "", 200, "pxechamp-screen.exe, setup")
	ts.want(t, c, "GET", "/files/"+server2025+"/quick/pxechamp.cmd", "", 200, "pxechamp-screen.exe ask")
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"variants":[{"id":"`+quick+`","label":"Windows Server 2025","arch":["bios","efi"]}]`)
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"quick-install/linux"}`, 400, "not downloaded")
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"`+quick+`"}`, 204, "")
	if got := ts.get(t, "/client/next?platform=efi&mac="+mac1); !strings.Contains(got, "set target "+quick+"\n") || !strings.Contains(got, "set watch 1\n") {
		t.Errorf("next boot: %s", got)
	}
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"label":"Quick install · Windows Server 2025"`)
	program := ts.get(t, "/client/watcher?windows&mac="+mac1)
	_, config, _ := strings.Cut(program[len(program)-watcherConfig:], " ")
	boot, _, _ := strings.Cut(config, " ")
	hello := func(boot string) string {
		return ts.machine(t, testToken, url.Values{"new": {"1"}, "boot": {boot}, "firmware": {"uefi"}, "disks": {hex.EncodeToString([]byte("Disk 0|64000000000|QEMU|1\n"))}})
	}
	if got := hello("abc"); !strings.Contains(got, "has not started Quick install") {
		t.Errorf("a wrong token: %q", got)
	}
	hello(boot)
	path := "/api/install/" + mac1
	ts.want(t, c, "GET", path+"?offer=1", "", 200, `"image":"Windows Server 2025 SERVERSTANDARD"`)
	ts.want(t, c, "GET", path+"?offer=1", "", 200, `"windows":{"server":true}`)
	answers := `{"id":"` + ts.app.installs.runs[testToken].status.ID + `","confirm":true,"image":"Windows Server 2025 SERVERSTANDARD","disk":"Disk 0","hostname":"box","user":"Administrator","password":"a <b> & 1","timezone":"Europe/Berlin","keymap":"de"}`
	ts.want(t, c, "PUT", path, strings.Replace(answers, "a <b> & 1", "secret", 1), 422, "Windows Server wants")
	ts.want(t, c, "PUT", path, strings.Replace(answers, "Disk 0", "Disk 1", 1), 422, "pick a disk")
	const own = "/api/install/answer-files"
	ts.want(t, c, "POST", own, `{"name":"a","text":"<unattend>"}`, 422, "no complete XML")
	ts.want(t, c, "POST", own, `{"name":"a","text":"<html></html>"}`, 422, "no answer file")
	ts.want(t, c, "POST", own, `{"name":"lab","text":"<unattend><DiskConfiguration><Disk><DiskID>1</DiskID></Disk></DiskConfiguration>secret</unattend>"}`, 204, "")
	if _, d := ts.call(t, c, "GET", "/api/install/defaults", ""); !strings.Contains(d, `"disks":["Disk 1"]`) || strings.Contains(d, "secret") {
		t.Errorf("defaults: %s", d)
	}
	d, _ := loadInstallDefaults(ts.app.db)
	ts.want(t, c, "PUT", path, `{"id":"`+ts.app.installs.runs[testToken].status.ID+`","image":"file:`+d.AnswerFiles[0].ID+`","disk":"Disk 1"}`, 422, "for Disk 1, which the machine does not have")
	ts.want(t, c, "PUT", path, answers, 204, "")
	got := ts.machine(t, testToken, url.Values{})
	state, file, _ := strings.Cut(got, "\n")
	for _, want := range []string{"<DiskID>0</DiskID>", "<PartitionID>3</PartitionID>", "W. Europe Standard Time", "0407:00000407", testToken, "<AdministratorPassword>"} {
		if state != "state=start" || !strings.Contains(file, want) {
			t.Errorf("the answer file lacks %s:\n%s", want, got)
		}
	}
	for d := xml.NewDecoder(strings.NewReader(file)); ; {
		if _, err := d.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
	}
	if got := ts.machine(t, testToken, url.Values{}); strings.Contains(got, "unattend") {
		t.Error("the answer file is given out twice")
	}
	http.Get(ts.URL + "/client/next?platform=efi&mac=" + mac1)
	ts.want(t, c, "GET", path, "", 200, `"state":"finishing"`)
	if strings.Contains(file, "YQAgADwAYgA+") { // "a <b>" as in the answer file
		t.Error("the answer file has the password")
	}
	if got := ts.machine(t, testToken, url.Values{"state": {"password"}}); got != base64.StdEncoding.EncodeToString([]byte("a <b> & 1")) {
		t.Errorf("the password: %q", got)
	}
	ts.machine(t, testToken, url.Values{"state": {"done"}})
	if got := ts.machine(t, testToken, url.Values{"state": {"password"}}); got != "state=gone\n" {
		t.Errorf("the password again: %q", got)
	}
	ts.want(t, c, "GET", path, "", 200, `"state":"done"`)
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `Windows Server 2025 Standard (Desktop Experience)`)
}

func must(f fs.File, err error) fs.File {
	if err != nil {
		panic(err)
	}
	return f
}
