package server

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"html"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestUnattended: Windows Setup of a machine offers its disks, gets the answer file once, and the new Windows reports.
func TestUnattended(t *testing.T) {
	ts, _ := withWindows(t, true)
	sources := filepath.Join(ts.app.about.Data, "entries", server2025, "26100.1/sources")
	os.Remove(filepath.Join(sources, "install.esd"))
	os.WriteFile(filepath.Join(sources, "install.wim"), []byte(fakeWIM(
		winImage{"Windows Server 2025 SERVERSTANDARDCORE", "Server Core", 9, 26100, "Windows Server 2025 Standard"},
		winImage{"Windows Server 2025 SERVERSTANDARD", "Server", 9, 26100, "Windows Server 2025 Standard (Desktop Experience)"})), 0o644)
	ts.app.syncShare()
	c := ts.loggedIn(t)
	http.Get(ts.URL + "/client/next?platform=efi&mac=" + mac1)
	const alone = server2025 + "/unattended"
	menu := ts.menu(t)
	for _, want := range []string{"item " + server2025 + " Windows Server 2025 26100.1 ${} >\n", "item " + server2025 + "/setup Setup\nitem " + alone + " Unattended\n", "choose --default " + server2025 + "/setup ", "\n:" + alone + "\n", "/" + alone + "/winpeshl.ini winpeshl.ini", "/" + server2025 + "/winpeshl.ini winpeshl.ini"} {
		if !strings.Contains(menu, want) {
			t.Errorf("the menu lacks %q:\n%s", want, menu)
		}
	}
	if ini, _ := io.ReadAll(must(windowsFS{app: ts.app, id: share2025}.Open("winpeshl.ini"))); strings.Contains(string(ini), "pxechamp-screen") {
		t.Errorf("the normal entry: %s", ini)
	}
	if ini, _ := io.ReadAll(must(windowsFS{app: ts.app, id: share2025}.Open(unattended + "/winpeshl.ini"))); !strings.Contains(string(ini), "pxechamp-screen.exe, setup \\\\") {
		t.Errorf("Unattended: %s", ini)
	}
	ts.want(t, c, "GET", "/files/"+server2025+"/unattended/winpeshl.ini", "", 200, "pxechamp-screen.exe, setup")
	ts.want(t, c, "GET", "/files/"+server2025+"/unattended/pxechamp.cmd", "", 200, "pxechamp-screen.exe ask")
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"variants":[{"id":"`+server2025+`/setup","label":"Setup"},{"id":"`+alone+`","label":"Unattended"}]`)
	// the plain id is the setup, also as a next boot that an older version has saved
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"`+server2025+`"}`, 204, "")
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"next":{"id":"`+server2025+`/setup","label":"Windows Server 2025","variant":"Setup","problem":""}`)
	if got := ts.get(t, "/client/next?platform=efi&mac="+mac1); !strings.Contains(got, "set target "+server2025+"/setup\n") {
		t.Errorf("next boot of the plain id: %s", got)
	}
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"label":"Windows Server 2025 26100.1 · Setup"`)
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"`+alone+`"}`, 204, "")
	if got := ts.get(t, "/client/next?platform=efi&mac="+mac1); !strings.Contains(got, "set target "+alone+"\n") || !strings.Contains(got, "set watch 1\n") {
		t.Errorf("next boot: %s", got)
	}
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"label":"Windows Server 2025 26100.1 · Unattended"`)
	program := ts.get(t, "/client/watcher?windows&mac="+mac1)
	_, config, _ := strings.Cut(program[len(program)-watcherConfig:], " ")
	boot, _, _ := strings.Cut(config, " ")
	hello := func(boot string) string {
		return ts.machine(t, testToken, url.Values{"new": {"1"}, "boot": {boot}, "firmware": {"uefi"}, "disks": {hex.EncodeToString([]byte("Disk 0|64000000000|QEMU|1\n"))}})
	}
	if got := hello("abc"); !strings.Contains(got, "has not started Windows Unattended") {
		t.Errorf("a wrong token: %q", got)
	}
	ts.want(t, c, "PUT", "/api/install/defaults", `{"user":"linus","password":"","keymap":"fr"}`, 204, "")
	const defaults = "/api/install/windows-defaults"
	ts.want(t, c, "PUT", defaults, `{"user":"Administrator","keymap":"de"}`, 422, "Windows uses this name itself")
	ts.want(t, c, "PUT", defaults, `{"user":"","keymap":"xx"}`, 422, "pick a keyboard layout")
	ts.want(t, c, "PUT", defaults, `{"user":"","keymap":"","timezone":"x"}`, 422, "pick a time zone")
	ts.want(t, c, "PUT", defaults, `{"user":"bill","keymap":"de","timezone":"Asia/Tokyo"}`, 204, "")
	ts.want(t, c, "GET", "/api/install/defaults", "", 200, `{"user":"linus","keys":"","keymap":"fr"`)
	for server, want := range map[bool]string{true: "Administrator", false: "bill"} {
		i := &installRun{offer: installOffer{Windows: &winInstall{Server: server}}}
		if err := ts.app.fillOffer(i); err != nil || i.offer.Defaults.User != want || i.offer.Defaults.Keymap != "de" || i.offer.Defaults.Zone != "Asia/Tokyo" {
			t.Errorf("the offer for a Windows: %+v %v", i.offer.Defaults, err)
		}
	}
	linux := &installRun{}
	if err := ts.app.fillOffer(linux); err != nil || linux.offer.Defaults.User != "linus" || linux.offer.Defaults.Keymap != "fr" {
		t.Errorf("the offer for a Linux: %+v %v", linux.offer.Defaults, err)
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
	commands := regexp.MustCompile("<Order>(\\d)</Order>\\s*<CommandLine>(.*)</CommandLine>").FindAllStringSubmatch(file, -1)
	for i, m := range commands {
		if line := html.UnescapeString(m[2]); m[1] != strconv.Itoa(i+1) || len(line)+len("192.168.100.200:65535")-len("127.0.0.1") > 260 {
			t.Errorf("command %s has %d characters, Windows 10 runs none of more than 260: %s", m[1], len(line), line)
		}
	}
	if len(commands) != len(firstLogon) {
		t.Errorf("%d commands at the first sign-in", len(commands))
	}
	http.Get(ts.URL + "/client/next?platform=efi&mac=" + mac1)
	ts.want(t, c, "GET", path, "", 200, `"state":"finishing"`)
	l := &ts.app.installs
	l.mu.Lock()
	run := l.runs[testToken]
	if left := time.Until(run.until); left < 89*time.Minute || left > 90*time.Minute {
		t.Errorf("the new Windows has %s", left)
	}
	run.until = time.Now()
	l.mu.Unlock()
	ts.want(t, c, "GET", path, "", 200, "No word from the new Windows")
	// a word that comes later still counts
	if strings.Contains(file, "YQAgADwAYgA+") { // "a <b>" as in the answer file
		t.Error("the answer file has the password")
	}
	if got := ts.machine(t, testToken, url.Values{"state": {"password"}}); !strings.Contains(got, "'"+base64.StdEncoding.EncodeToString([]byte("a <b> & 1"))+"'") || !strings.Contains(got, "Set-LocalUser $env:USERNAME ") {
		t.Errorf("the password: %q", got)
	}
	ts.machine(t, testToken, url.Values{"state": {"done"}})
	if got := ts.machine(t, testToken, url.Values{"state": {"password"}}); got != "state=gone\n" {
		t.Errorf("the password again: %q", got)
	}
	ts.want(t, c, "GET", path, "", 200, `"state":"done"`)
	if left := time.Until(ts.app.installs.runs[testToken].until); left > installKept {
		t.Errorf("after the end it stays for %s", left)
	}
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `Windows Server 2025 Standard (Desktop Experience)`)
}

// TestWindowsLanguage: a Windows is added in one of its languages, English without a word.
func TestWindowsLanguage(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	const id = "windows-10-pro"
	path := "/api/entries/" + id
	ts.want(t, c, "PUT", path, `{"enabled":true,"language":"xx-xx"}`, 400, "not there in the language")
	ts.want(t, c, "PUT", path, `{"enabled":true,"language":"fr-fr"}`, 204, "")
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"language":"fr-fr"`)
	ts.want(t, c, "PUT", path, `{"enabled":false}`, 204, "")
	ts.want(t, c, "PUT", path, `{"enabled":true}`, 204, "")
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"language":"fr-fr"`)
	ts.want(t, c, "PUT", "/api/entries/"+server2025, `{"enabled":true}`, 204, "")
	for _, e := range ts.app.upd.list() {
		if e.Windows && !slices.Contains(e.Languages, "en-us") {
			t.Errorf("%s: languages %q", e.ID, e.Languages)
		}
		for _, l := range e.Languages { // each has formats and a keyboard
			if !slices.ContainsFunc(slices.Collect(maps.Values(winKeyboards)), func(k [2]string) bool { return strings.EqualFold(k[0], l) }) {
				t.Errorf("%s: no keyboard for %s", e.ID, l)
			}
		}
	}
}

// The switch for PCs without TPM 2.0 is off by itself, and only for Windows 11.
func TestWindowsNoTPM(t *testing.T) {
	ts := newTestApp(t)
	script := func(w11 bool) string {
		b, _ := io.ReadAll(must(windowsFS{app: ts.app, w11: w11}.Open("pxechamp.cmd")))
		return string(b)
	}
	if strings.Contains(script(true), "LabConfig") {
		t.Error("it is on")
	}
	ts.want(t, ts.loggedIn(t), "PUT", "/api/settings", `{"update_time":"04:00","menu_timeout":5,"windows_no_tpm":true}`, 204, "")
	if !strings.Contains(script(true), "\r\nfor %%i in (TPM SecureBoot) do reg add HKLM\\SYSTEM\\Setup\\LabConfig /v Bypass%%iCheck /t REG_DWORD /d 1 /f >nul\r\n") || strings.Contains(script(false), "LabConfig") {
		t.Errorf("pxechamp.cmd: %s", script(true))
	}
	if !ts.app.upd.entry("windows-11-pro").isWindows11() || ts.app.upd.entry(server2025).isWindows11() {
		t.Error("isWindows11")
	}
}

func must(f fs.File, err error) fs.File {
	if err != nil {
		panic(err)
	}
	return f
}

// TestOldTrialKey: only an evaluation from before 24H2 gets no key at all.
func TestOldTrialKey(t *testing.T) {
	a := installAnswers{Keymap: "de", Timezone: "Europe/Berlin", Disk: "Disk 0", User: "Administrator"}
	for _, old := range []bool{true, false} {
		got, err := a.answerFile(&winInstall{Server: true, languages: map[string]string{"": "en-US"}, oldTrial: old}, "token")
		if err != nil || strings.Contains(got, "<Key></Key>") == old || !strings.Contains(got, "<WillShowUI>Never</WillShowUI></ProductKey>") {
			t.Errorf("old trial %v: %v\n%s", old, err, got)
		}
	}
}
