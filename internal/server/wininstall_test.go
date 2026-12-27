package server

import (
	"encoding/hex"
	"encoding/xml"
	"io"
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
	ts.get(t, "/client/picked?entry="+server2025+"&mac="+mac1)
	program := ts.get(t, "/client/watcher?windows&mac="+mac1)
	_, config, _ := strings.Cut(program[len(program)-watcherConfig:], " ")
	boot, _, _ := strings.Cut(config, " ")
	hello := func(boot string) string {
		return ts.machine(t, testToken, url.Values{"new": {"1"}, "boot": {boot}, "firmware": {"uefi"}, "disks": {hex.EncodeToString([]byte("Disk 0|64000000000|QEMU|1\n"))}})
	}
	if got := hello("abc"); !strings.Contains(got, "no Windows Setup") {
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
	ts.machine(t, testToken, url.Values{"state": {"done"}})
	ts.want(t, c, "GET", path, "", 200, `"state":"done"`)
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `Windows Server 2025 Standard (Desktop Experience)`)
}
