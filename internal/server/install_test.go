package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/GehirnInc/crypt/sha512_crypt"
	"golang.org/x/crypto/ssh"
)

const (
	testToken  = "abcdefghijklmnopqrstuv"
	installer1 = "52:54:00:00:00:01"
	answered   = `{"id":"ID","confirm":true,"image":"debian-13","disk":"sda","hostname":"box","user":"champ","password":"secret pässword","keys":"ssh-ed25519 AAAA me@home\n\n ssh-rsa BBBB ","address":"10.0.0.9/24","gateway":"10.0.0.1","dns":"","timezone":"Europe/Berlin","keymap":"de"}`
)

// machine posts what install.sh does and returns the answer.
func (ts *testApp) machine(t *testing.T, token string, more url.Values) string {
	t.Helper()
	more.Set("token", token)
	res, err := http.PostForm(ts.URL+"/client/install", more)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return string(b)
}

func (ts *testApp) newInstaller(t *testing.T, token string, image ...string) string {
	h := func(s string) string { return hex.EncodeToString([]byte(s)) }
	return ts.machine(t, token, url.Values{"new": {"1"}, "mac": {installer1}, "image": image, "address": {"10.0.0.7/24"}, "keymaps": {"us\nde"}, "zones": {"Etc/UTC\nEurope/Berlin"},
		"machine": {h("LENOVO") + "." + h("10T8") + "." + h("ThinkCentre M720q") + "...."},
		"disks":   {h("sda|20000000000|Samsung <b> sata|S1\n\tsda1 10G ext4 root\nsdb|5|x\nsdc|7|a|\n")}})
}

func newInstallApp(t *testing.T) (*testApp, *http.Client) {
	ts := newTestApp(t)
	dir := filepath.Join(ts.app.about.Data, "entries/quick-install/current")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "debian-13.qcow2"), nil, 0o644)
	ts.app.db.Exec(`UPDATE entries SET picked = 'debian-13' WHERE id = 'quick-install'`)
	return ts, ts.loggedIn(t)
}

// answers fills in the id of the run that waits.
func (ts *testApp) answers(token string) string {
	return strings.Replace(answered, "ID", ts.app.installs.runs[token].status.ID, 1)
}

func TestInstallFromWebUI(t *testing.T) {
	ts, c := newInstallApp(t)
	const path = "/api/install/" + installer1
	ts.want(t, http.DefaultClient, "GET", path, "", 401, "")
	ts.want(t, http.DefaultClient, "PUT", path, answered, 401, "")
	ts.want(t, c, "GET", path, "", 200, `"state":"none"`)
	ts.want(t, c, "PUT", path, answered, 404, "does not wait")
	if got := ts.machine(t, testToken, url.Values{}); got != "state=gone\n" {
		t.Errorf("without new: %q", got)
	}
	if got := ts.newInstaller(t, testToken); !strings.Contains(got, "█▀") {
		t.Errorf("no QR code: %s", got)
	}
	if got := ts.newInstaller(t, testToken); strings.Contains(got, "█") {
		t.Error("a token was taken twice")
	}
	if got := ts.machine(t, testToken, url.Values{}); got != "state=waiting\n" || ts.app.installs.now(installer1).State != "waiting" {
		t.Error(got)
	}
	_, body := ts.call(t, c, "GET", path+"?offer=1", "")
	var s installStatus
	if err := json.Unmarshal([]byte(body), &s); err != nil || s.State != "waiting" || s.Offer.Machine != "Lenovo ThinkCentre M720q" || len(s.Offer.Disks) != 2 ||
		s.Offer.Disks[0].Has[0] != "sda1 10G ext4 root" || s.Offer.Disks[0].Size != 20000000000 || len(s.Offer.Systems) != 1 || s.Offer.Systems[0].ID != "debian-13" {
		t.Fatalf("%v %s", err, body)
	}
	if strings.Contains(body, testToken) {
		t.Error("the web UI got the token")
	}
	if got := ts.machine(t, testToken, url.Values{}); got != "state=open\n" {
		t.Error(got)
	}
	old := ts.answers(testToken)
	ts.machine(t, testToken, url.Values{"disks": {hex.EncodeToString([]byte("sda|1|new|\n"))}})
	ts.want(t, c, "PUT", path, old, 409, "other disks now")
	ts.want(t, c, "GET", path+"?offer=1", "", 200, `"disks":[{"name":"sda","size":1,"model":"new","serial":"","has":[]}]`)
	good := ts.answers(testToken)
	// nothing that could leave its line or its quotes in install.sh
	for old, bad := range map[string][2]string{
		"debian-13": {"debian-12", "pick a system"}, "sda": {"sdx", "pick a disk"}, "box": {"box\\nuser=x", "name of the machine"},
		"champ": {"root", "already"}, "me@home": {"it's", "SSH key"}, "AAAA": {"AAAA\\nhash=x", "SSH key"}, "10.0.0.9/24": {"10.0.0.9", "address"},
		"10.0.0.1": {"fe80::1", "gateway"}, "Europe/Berlin": {"Mars/Base", "time zone"}, `"de"`: {`"xx"`, "keyboard"}, "secret pässword": {"", "password"},
	} {
		ts.want(t, c, "PUT", path, strings.Replace(good, old, bad[0], 1), 422, bad[1])
	}
	ts.want(t, c, "PUT", path, strings.Replace(good, "true", "false", 1), 204, "") // only checked
	if got := ts.machine(t, testToken, url.Values{}); got != "state=open\n" {
		t.Error(got)
	}
	ts.want(t, c, "PUT", path, good, 204, "")
	ts.want(t, c, "PUT", path, good, 409, "started already")
	if got := ts.machine(t, strings.Repeat("x", 22), url.Values{}); got != "state=gone\n" {
		t.Errorf("the answers for another token: %q", got)
	}
	got := ts.machine(t, testToken, url.Values{"keyboard": {"1"}}) // too late, the web UI was first
	hash := regexp.MustCompile(`\nhash=(\$6\$rounds=100000\$[./A-Za-z0-9]{16}\$[./A-Za-z0-9]{86})\n`).FindStringSubmatch(got)
	if hash == nil || sha512_crypt.New().Verify(hash[1], []byte("secret pässword")) != nil || strings.Contains(got, "secret") ||
		!strings.HasPrefix(got, "state=start\nimage=debian-13\ndisk=sda\nhostname=box\nuser=champ\n") ||
		!strings.HasSuffix(got, "\nkey=ssh-ed25519 AAAA me@home\nkey=ssh-rsa BBBB\n") {
		t.Errorf("answers: %s", got)
	}
	if got := ts.machine(t, testToken, url.Values{}); got != "state=gone\n" {
		t.Errorf("the answers were given out twice: %q", got)
	}
	ts.machine(t, testToken, url.Values{"state": {"writing"}, "percent": {"42"}})
	ts.want(t, c, "GET", path, "", 200, `"state":"writing","percent":42,"text":"","hostname":"box","address":"10.0.0.9/24"`)
	events := ts.listen(t, c)
	waitEvent(t, events, "ping", "{}")
	ts.machine(t, testToken, url.Values{"state": {"writing"}, "percent": {"43"}})
	waitEvent(t, events, "machine", "")
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"install":{"state":"writing","percent":43,"hostname":"box","system":"Debian 13"}`)
	ts.machine(t, testToken, url.Values{"state": {"failed"}, "text": {hex.EncodeToString([]byte("too small"))}})
	ts.want(t, c, "GET", path, "", 200, `"state":"failed","percent":0,"text":"too small"`)
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"install":{"state":"failed","percent":0,"hostname":"box","system":"Debian 13","text":"too small"}`)
	ts.want(t, c, "PUT", path, good, 409, "started already")
}

// The entry that shows the hardware uses the small Linux of Quick install, with an install.sh of its own. It works
// without a system, and nothing calls it Quick install.
func TestHardwareEntry(t *testing.T) {
	ts, c := newInstallApp(t)
	current := filepath.Join(ts.app.about.Data, "entries/quick-install/current")
	os.Rename(current, filepath.Join(filepath.Dir(current), "1"))
	os.Symlink("1", current)
	os.WriteFile(filepath.Join(current, "debian-13.qcow2"), make([]byte, 900), 0o644)
	os.WriteFile(filepath.Join(current, "shimx64.efi"), nil, 0o644)
	ts.app.db.Exec(`UPDATE entries SET version = '1', size = 1000 WHERE id = 'quick-install'`)
	ts.next(t, mac1, "efi")
	const next = `{"next":"hwtest/info-only"}` // as 0.1.0-beta.1 called it
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, next, 400, "is not in the menu")
	var got struct{ Images []entryJSON }
	_, body := ts.call(t, c, "GET", "/api/v1/images", "")
	json.Unmarshal([]byte(body), &got)
	for _, e := range got.Images { // only the files of hwinfo are there
		if want, ok := map[string]bool{"hwinfo": false, "hwtest": true, "home-assistant": true}[e.ID]; ok && (e.DownloadSize > 0) != want {
			t.Errorf("%s: a download of %d bytes", e.ID, e.DownloadSize)
		}
	}
	setEnabled(ts.app.db, "hwinfo", true)
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"size":100,`) // without the system
	ts.app.db.Exec(`UPDATE entries SET picked = '' WHERE id = 'quick-install'`)
	states, _ := loadStates(ts.app.db)
	if u := userOf(ts.app.upd.list(), states, "quick-install"); u == nil || u.ID != "hwinfo" {
		t.Errorf("the files are kept for %v", u)
	}
	if m := ts.menu(t); !strings.Contains(m, "\nitem hwinfo ") || strings.Contains(m, "item quick-install") || !strings.Contains(m, "/files/hwinfo/shimx64.efi ||") {
		t.Error(m)
	}
	for file, want := range map[string]string{"install.sh": "restarts the machine", "hardware": "all_disks"} {
		ts.want(t, http.DefaultClient, "GET", "/files/hwinfo/"+file, "", 200, want)
	}
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, next, 204, "")
	if s := ts.next(t, mac1, "efi"); !strings.HasSuffix(s, "\nset target hwinfo\n") {
		t.Error(s)
	}
	if _, body := ts.call(t, c, "GET", "/api/v1/machines", ""); strings.Contains(body, `"install"`) || strings.Contains(body, "Quick install") {
		t.Error(body)
	}
}

// A whole disk: only the disk is asked for, and neither the saved password nor the scripts go out. Home Assistant
// OS is an image of its own: it is offered alone, and never beside the systems of Quick install.
func TestInstallWhole(t *testing.T) {
	ts, c := newInstallApp(t)
	current := filepath.Join(ts.app.about.Data, "entries/quick-install/current")
	os.Rename(current, filepath.Join(filepath.Dir(current), "1"))
	os.Symlink("1", current)
	file := filepath.Join(current, "homeassistant.img.xz")
	menu := func() string {
		var b strings.Builder
		states, _ := loadStates(ts.app.db)
		if err := writeMenu(&b, net.IPv4(10, 0, 0, 1), "http://s", ts.app.upd.list(), ts.app.about.Data, menuOptions{States: states}); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	picked := func() string {
		states, _ := loadStates(ts.app.db)
		return states["quick-install"].Picked
	}
	ts.want(t, c, "PUT", "/api/entries/quick-install", `{"add":"home-assistant-os"}`, 400, "has no system")
	ts.want(t, c, "PUT", "/api/entries/home-assistant", `{"enabled":true}`, 204, "")
	if got := menu(); picked() != "debian-13 home-assistant-os" || strings.Contains(got, "Home Assistant") {
		t.Errorf("picked %s, in the menu before its file is there", picked())
	}
	if got, _ := ts.app.target("home-assistant", "efi"); got.problem != "is not downloaded yet" {
		t.Error(got.problem)
	}
	os.WriteFile(file, nil, 0o644)
	if got := menu(); !strings.Contains(got, "item home-assistant Home Assistant OS\n") || !strings.Contains(got, "install.url=http://s/files/home-assistant install.image=homeassistant") {
		t.Error(got)
	}
	ts.want(t, c, "PUT", "/api/entries/quick-install", `{"picked":[]}`, 204, "")
	if got := menu(); picked() != "home-assistant-os" || strings.Contains(got, "item quick-install") || !strings.Contains(got, "item home-assistant") {
		t.Errorf("picked %s, menu %s", picked(), got)
	}
	ts.want(t, c, "PUT", "/api/entries/quick-install", `{"add":"debian-13"}`, 204, "")
	os.WriteFile(filepath.Join(filepath.Dir(file), "debian-13.qcow2"), nil, 0o644)
	if res, err := http.Get(ts.URL + "/files/home-assistant/install.sh"); err != nil || res.StatusCode != 200 {
		t.Errorf("the files of Quick install: %v %v", res, err)
	}
	if got := ts.newInstaller(t, strings.Repeat("b", 22)); strings.Contains(got, "homeassistant") || !strings.Contains(got, "system=debian-13|") {
		t.Error(got)
	}
	ts.app.installs.runs = map[string]*installRun{}
	const path = "/api/install/" + installer1
	if got := ts.newInstaller(t, testToken, "homeassistant"); !strings.Contains(got, "system=homeassistant|Home Assistant OS\nwhole=homeassistant\npage=http://homeassistant.local\n") || strings.Contains(got, "debian-13") || strings.Contains(got, "█") {
		t.Error(got)
	}
	ts.want(t, c, "GET", path+"?offer=1", "", 200, `{"id":"homeassistant","label":"Home Assistant OS","whole":true}`)
	id := ts.app.installs.runs[testToken].status.ID
	ts.want(t, c, "PUT", path, `{"id":"`+id+`","confirm":true,"image":"homeassistant","disk":"sdx"}`, 422, "pick a disk")
	ts.want(t, c, "PUT", path, `{"id":"`+id+`","confirm":true,"image":"homeassistant","disk":"sda","user":"root","password":"x"}`, 204, "")
	if got := ts.machine(t, testToken, url.Values{}); !strings.HasPrefix(got, "state=start\nimage=homeassistant\ndisk=sda\nhostname=homeassistant\nuser=\nhash=\n") {
		t.Error(got)
	}
	ts.machine(t, testToken, url.Values{"state": {"done"}})
	_, body := ts.call(t, c, "GET", path, "")
	if !strings.Contains(body, `"page":"http://homeassistant.local"`) || strings.Contains(body, "password") {
		t.Error(body)
	}
	ts.want(t, c, "PUT", "/api/entries/home-assistant", `{"enabled":false}`, 204, "")
	if _, err := os.Stat(file); err == nil || picked() != "debian-13" {
		t.Errorf("turned off: its file is there, picked %s", picked())
	}
}

// After Enter at the machine, when it is gone, and when two say they are it, nothing can be started
// from the web UI.
func TestInstallRefused(t *testing.T) {
	ts, c := newInstallApp(t)
	const path = "/api/install/" + installer1
	ts.newInstaller(t, testToken)
	if got := ts.machine(t, testToken, url.Values{"keyboard": {"1"}}); got != "" {
		t.Error(got)
	}
	if got := ts.machine(t, testToken, url.Values{}); got != "state=keyboard\n" {
		t.Error(got)
	}
	ts.want(t, c, "PUT", path, ts.answers(testToken), 409, "at the machine")
	ts.want(t, c, "GET", path, "", 200, "keyboard")

	second, third := strings.Repeat("x", 22), strings.Repeat("y", 22)
	ts.newInstaller(t, second) // started again
	ts.want(t, c, "GET", path, "", 200, "waiting")
	ts.newInstaller(t, third)
	ts.want(t, c, "GET", path, "", 200, "conflict")
	ts.want(t, c, "PUT", path, ts.answers(second), 409, "two installers")
	if got := ts.machine(t, second, url.Values{}); got != "state=conflict\n" {
		t.Error(got)
	}
	answers := ts.answers(third)
	ts.app.installs.runs[second].until = time.Now().Add(-time.Second)
	ts.want(t, c, "GET", path, "", 200, "waiting")
	ts.app.installs.runs[third].until = time.Now().Add(-time.Second)
	ts.want(t, c, "PUT", path, answers, 409, "started again") // what is left is the first one
}

// The saved answers: the password is a hash that the web UI never gets, and a machine only once, at
// the start of an installation right after it has booted into Quick install.
func TestInstallDefaults(t *testing.T) {
	ts, c := newInstallApp(t)
	const path = "/api/install/defaults"
	ts.want(t, http.DefaultClient, "GET", path, "", 401, "")
	ts.want(t, http.DefaultClient, "PUT", path, "{}", 401, "")
	ts.want(t, c, "GET", path, "", 200, `{"user":"","keys":"","keymap":"","timezone":"","saved":false,"zones":["Africa/Abidjan",`)
	for body, want := range map[string]string{`{"user":"root"}`: "already", `{"user":"a b"}`: "small letters", `{"timezone":"Mars/Olympus"}`: `"field":"timezone"`, `{"timezone":"Arctic/Longyearbyen"}`: `"field":"timezone"`, `{"keymap":"de us"}`: `"errors":[{"field":"keymap","detail":"pick`, `{"password":"a\nb"}`: "control",
		`{"user":"A","password":"\t"}`: `{"field":"password","detail":"the password holds`} {
		ts.want(t, c, "PUT", path, body, 422, want)
	}
	ts.app.db.Exec(`INSERT INTO settings (key, value) VALUES ('install_defaults', '{"keys":"ssh-rsa AA a\nssh-ed25519 BB b","packages":"tmux"}')`) // from before
	ts.want(t, c, "POST", "/api/install/scripts", `{"name":"Tür","type":"script","text":"#!/bin/sh\r\necho 'ä'\n","always":true}`, 204, "")
	ts.want(t, c, "POST", "/api/install/scripts", `{"name":"other","type":"script","text":"#!/bin/sh\nsecret","always":false}`, 204, "")
	ts.want(t, c, "PUT", path, `{"user":"champ","password":"geheim","keymap":"de","timezone":"Europe/Berlin"}`, 204, "")
	ts.want(t, c, "PUT", path, `{"user":"champ","keymap":"de","timezone":"Europe/Berlin","hash":"$6$x$y","keys":"","scripts":null}`, 204, "") // the password stays
	d, _ := loadInstallDefaults(ts.app.db)
	saved := strings.NewReplacer("ID1", d.Scripts[0].ID, "ID2", d.Scripts[1].ID).Replace(`{"user":"champ","keys":"ssh-rsa AA a\nssh-ed25519 BB b","keymap":"de","timezone":"Europe/Berlin","saved":true,"scripts":[{"id":"ID1","name":"Tür","type":"script","text":"#!/bin/sh\necho 'ä'\n","always":true},{"id":"ID2","name":"other","type":"script","text":"#!/bin/sh\nsecret","always":false}],"key_list":[{"line":"ssh-rsa AA a","type":"ssh-rsa","name":"a","fingerprint":"SHA256:`)
	ts.want(t, c, "GET", path, "", 200, saved)

	// a machine that has not booted into Quick install gets no password
	got := ts.newInstaller(t, testToken)
	if !strings.HasPrefix(got, "system=debian-13|Debian 13\nimage=\nuser=champ\nkeymap=de\ntimezone=Europe/Berlin\nscript=T?r\nkey=ssh-rsa AA a\nkey=ssh-ed25519 BB b\n\n█") {
		t.Error(got)
	}
	start := url.Values{"start": {"debian-13"}, "hostname": {"box"}, "address": {""}}
	ts.machine(t, testToken, url.Values{"keyboard": {"1"}})
	if got := ts.machine(t, testToken, start); got != "state=started\n" { // and no script
		t.Error(got)
	}
	ts.call(t, http.DefaultClient, "GET", "/client/picked?entry=quick-install&mac="+installer1, "")
	second, third := strings.Repeat("x", 22), strings.Repeat("y", 22)
	if got = ts.newInstaller(t, second); !strings.Contains(got, "\npassword=saved\n") || strings.Contains(got, "$6$") {
		t.Error(got)
	}
	if got := ts.machine(t, second, start); strings.Contains(got, "hash") { // nobody has pressed Enter there
		t.Error(got)
	}
	ts.machine(t, second, url.Values{"keyboard": {"1"}})
	got = ts.machine(t, second, start)
	const script = "\nscript=IyEvYmluL3NoCmVjaG8gJ8OkJwo= T?r\n"
	_, hash, _ := strings.Cut(got, "hash=")
	hash, ok := strings.CutSuffix(hash, script)
	if !ok || sha512_crypt.New().Verify(strings.TrimSpace(hash), []byte("geheim")) != nil {
		t.Error(got)
	}
	if got := ts.machine(t, second, start); strings.Contains(got, "hash") {
		t.Errorf("twice: %s", got)
	}
	if got := ts.newInstaller(t, third); strings.Contains(got, "password=saved") {
		t.Errorf("twice after one boot: %s", got)
	}

	ts.want(t, c, "PUT", "/api/install/"+installer1, strings.Replace(ts.answers(third), "{", `{"scripts":["gone"],`, 1), 422, `"field":"scripts"`)

	// the wizard: no password means the saved one. The system that was installed last is proposed
	ts.machine(t, second, url.Values{"state": {"done"}, "percent": {"100"}})
	ts.want(t, c, "GET", "/api/install/"+installer1+"?offer=1", "", 200, `"password":"","defaults":`+saved)
	ts.want(t, c, "PUT", "/api/install/"+installer1, strings.Replace(strings.Replace(ts.answers(third), "secret pässword", "", 1), `{`, `{"scripts":["`+d.Scripts[1].ID+`"],`, 1), 204, "")
	if got := ts.machine(t, third, url.Values{}); !strings.Contains(got, "\nhash="+strings.TrimSpace(hash)+"\n") || !strings.Contains(got, "\nscript=IyEvYmluL3NoCnNlY3JldA== other\n") || strings.Contains(got, script) {
		t.Error(got)
	}
	if got := ts.newInstaller(t, strings.Repeat("z", 22)); !strings.Contains(got, "\nimage=debian-13\n") {
		t.Error(got)
	}
	ts.want(t, c, "PUT", path, `{"forget":true}`, 204, "")
	ts.want(t, c, "GET", path, "", 200, `"saved":false`)
}

// Without a saved password there is a random one. The web UI shows it at the end, the
// machine never gets it.
func TestInstallRandomPassword(t *testing.T) {
	ts, c := newInstallApp(t)
	const path = "/api/install/" + installer1
	ts.newInstaller(t, testToken)
	_, body := ts.call(t, c, "GET", path+"?offer=1", "")
	var s installStatus
	json.Unmarshal([]byte(body), &s)
	if !regexp.MustCompile(`^([a-z]+-){3}[1-9][0-9]$`).MatchString(s.Offer.Password) || s.Password != "" {
		t.Fatal(body)
	}
	ts.want(t, c, "GET", path+"?offer=1", "", 200, s.Offer.Password)
	ts.want(t, c, "PUT", path, strings.Replace(ts.answers(testToken), "secret pässword", s.Offer.Password, 1), 204, "")
	if got := ts.machine(t, testToken, url.Values{}); !strings.HasPrefix(got, "state=start\n") || strings.Contains(got, s.Offer.Password) {
		t.Error(got)
	}
	if _, body := ts.call(t, c, "GET", path, ""); strings.Contains(body, s.Offer.Password) {
		t.Errorf("before the end: %s", body)
	}
	ts.machine(t, testToken, url.Values{"state": {"done"}, "percent": {"100"}})
	ts.want(t, c, "GET", path, "", 200, `"user":"champ","password":"`+s.Offer.Password+`"`)
	if left := time.Until(ts.app.installs.runs[testToken].until); left > installKept {
		t.Errorf("the password stays for %s", left)
	}
	ts.app.installs.runs[testToken].until = time.Now()
	ts.want(t, c, "GET", path, "", 200, `"state":"none"`)
}

// The page of the machine shows that Quick install starts, until it has come up or the machine does
// something else.
func TestInstallStarting(t *testing.T) {
	ts, c := newInstallApp(t)
	get := func(path string) { ts.call(t, http.DefaultClient, "GET", path, "") }
	starting := func(want bool) {
		t.Helper()
		if _, body := ts.call(t, c, "GET", "/api/v1/machines", ""); strings.Contains(body, `"install":{"state":"starting","percent":0`) != want {
			t.Errorf("starting is not %v: %s", want, body)
		}
	}
	const picked, menu = "/client/picked?entry=quick-install&mac=" + installer1, "/client/next?platform=efi&mac=" + installer1
	get(menu)
	starting(false)
	get(picked)
	starting(true)
	get(menu) // it was reset
	starting(false)
	get(picked)
	get("/client/failed?entry=quick-install&mac=" + installer1)
	starting(false)
	get(picked)
	ts.newInstaller(t, testToken)
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"install":{"state":"waiting","percent":0}`)
	ts.machine(t, testToken, url.Values{"keyboard": {"1"}})
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"install":{"state":"keyboard","percent":0}`)
	get(picked) // once more, while the last run is still known
	starting(true)
}

// The page of the machine says that it is installed, and that the network is not first there, until
// the machine boots something else.
func TestInstalled(t *testing.T) {
	ts, c := newInstallApp(t)
	const picked = "/client/picked?mac=" + installer1 + "&entry="
	for i, network := range []string{"late", "", "<b>"} {
		token := strings.Repeat(string(rune('a'+i)), 22)
		ts.call(t, http.DefaultClient, "GET", picked+"quick-install", "")
		ts.newInstaller(t, token)
		ts.machine(t, token, url.Values{"state": {"done"}, "network": {"late"}}) // not started
		if _, body := ts.call(t, c, "GET", "/api/v1/machines", ""); strings.Contains(body, `"result":"installed"`) {
			t.Errorf("installed before the start: %s", body)
		}
		ts.machine(t, token, url.Values{"keyboard": {"1"}})
		ts.machine(t, token, url.Values{"start": {"debian-13"}, "hostname": {"box"}})
		ts.machine(t, token, url.Values{"state": {"done"}, "percent": {"100"}, "network": {network}})
		ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"result":"installed","reason":"`+map[string]string{"late": "network"}[network]+`"`)
	}
	ts.call(t, http.DefaultClient, "GET", picked+"local", "")
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"result":"","reason":""`)
	ts.want(t, c, "GET", "/api/v1/machines/"+installer1, "", 200, `"result":"installed","reason":""}],"installed":{"system":"Debian 13","hostname":"box","at":"`)
}

// A deleted machine comes back without its old installation. While one runs, it can't be deleted.
func TestInstallDeleted(t *testing.T) {
	ts, c := newInstallApp(t)
	const path = "/api/clients/" + installer1
	boot := func() { ts.call(t, http.DefaultClient, "GET", "/client/next?mac="+installer1+"&platform=efi", "") }
	boot()
	ts.newInstaller(t, testToken)
	ts.want(t, c, "DELETE", path, "", 204, "") // it waits only
	if got := ts.machine(t, testToken, url.Values{}); got != "state=gone\n" {
		t.Errorf("the installer of a deleted machine: %q", got)
	}
	boot()
	token := strings.Repeat("b", 22)
	ts.newInstaller(t, token)
	ts.machine(t, token, url.Values{"keyboard": {"1"}})
	ts.want(t, c, "DELETE", path, "", 409, "an installation runs") // somebody answers at the machine
	ts.machine(t, token, url.Values{"start": {"debian-13"}, "hostname": {"box"}})
	ts.want(t, c, "DELETE", path, "", 409, "an installation runs")
	ts.machine(t, token, url.Values{"state": {"done"}})
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"install":{"state":"done"`)
	ts.want(t, c, "DELETE", path, "", 204, "")
	boot()
	if _, body := ts.call(t, c, "GET", "/api/v1/machines", ""); !strings.Contains(body, installer1) || strings.Contains(body, `"install":`) {
		t.Errorf("it came back with its old installation: %s", body)
	}
	ts.want(t, c, "GET", "/api/install/"+installer1, "", 200, `"state":"none"`)
}

// SSH keys of the defaults, one by one.
func TestInstallKeys(t *testing.T) {
	ts, c := newInstallApp(t)
	const path, key = "/api/install/keys", "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"
	ts.want(t, http.DefaultClient, "POST", path, "{}", 401, "")
	ts.want(t, http.DefaultClient, "DELETE", path+"/x", "", 401, "")
	for body, want := range map[string]string{
		`{"key":""}`: `"field":"key"`, `{"key":"nonsense"}`: "no public SSH key", `{"key":"-----BEGIN OPENSSH PRIVATE KEY-----\nx"}`: "private key", `{"key":"` + key + `\n` + key + `"}`: "one key at a time",
		`{"key":"` + key[:60] + `"}`: "not complete", `{"key":"from=\"x\" ` + key + `"}`: "no public SSH key", `{"key":"` + key + `","name":"it's"}`: `"field":"name"`, `{"key":"` + key + ` Jürgen"}`: `"field":"name"`,
	} {
		ts.want(t, c, "POST", path, body, 422, want)
	}
	ts.want(t, c, "POST", path, `{"check":true,"key":"`+key+` me@home"}`, 200, `{"line":"`+key+` me@home","type":"ssh-ed25519","name":"me@home","fingerprint":"SHA256:`)
	ts.want(t, c, "GET", "/api/install/defaults", "", 200, `"keys":""`)
	ts.want(t, c, "POST", path, `{"key":" `+key+` me@home ","name":"my  laptop"}`, 204, "")
	ts.want(t, c, "POST", path, `{"key":"`+key+`"}`, 422, "already, as my laptop")
	pub, _, _, _, _ := ssh.ParseAuthorizedKey([]byte(key))
	ts.want(t, c, "GET", "/api/install/defaults", "", 200, `"keys":"`+key+` my laptop"`)
	ts.want(t, c, "GET", "/api/install/defaults", "", 200, `"fingerprint":"`+ssh.FingerprintSHA256(pub)+`"`)
	ts.want(t, c, "DELETE", path+"/"+url.PathEscape(ssh.FingerprintSHA256(pub)), "", 204, "")
	ts.want(t, c, "GET", "/api/install/defaults", "", 200, `"keys":""`)

	// a key without a name gets one of its fingerprint, also one that was saved without
	sum := sha256.Sum256(pub.Marshal())
	named := fmt.Sprintf("key-%x", sum[:2])
	ts.want(t, c, "POST", path, `{"key":"`+key+`"}`, 204, "")
	ts.want(t, c, "GET", "/api/install/defaults", "", 200, `"keys":"`+key+" "+named+`"`)
	if k := readKey(key); k.Name != named {
		t.Errorf("an old key without a name is %q, want %q", k.Name, named)
	}
}

// Post-install scripts: a list, each saved on its own.
func TestInstallScripts(t *testing.T) {
	ts, c := newInstallApp(t)
	const path = "/api/install/scripts"
	for _, m := range [][2]string{{"POST", path}, {"PUT", path + "/x"}, {"DELETE", path + "/x"}} {
		ts.want(t, http.DefaultClient, m[0], m[1], "{}", 401, "")
	}
	ts.app.db.Exec(`INSERT INTO settings (key, value) VALUES ('install_defaults', '{"script":"#cloud-config\npackages: [tmux]"}')`) // the only one, from before
	first := `"scripts":[{"id":"first","name":"My script","type":"cloud-init","text":"#cloud-config\npackages: [tmux]","always":true}`
	ts.want(t, c, "GET", "/api/install/defaults", "", 200, first+"]")
	save := func(method, path, name, kind, text string, status int, want string) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"name": name, "type": kind, "text": text, "id": "mine"})
		ts.want(t, c, method, path, string(b), status, want)
	}
	for _, x := range [][4]string{
		{"x", "script", "apt install x", "#!/bin/sh"}, {"x", "script", "\n#!/bin/sh\nx", "#!/bin/sh"}, {"x", "script", "#cloud-config\nx: 1", "pick cloud-init"},
		{"x", "cloud-init", "#!/bin/sh\nx", "pick Script"}, {"x", "cloud-init", "#cloud-configs\nx: 1", "has to be #cloud-config"}, {"x", "cloud-init", "#include\nhttp://x", "has to be #cloud-config"},
		{"x", "script", "#!/bin/sh\n \n", "nothing below"}, {"x", "script", "#!/bin/sh\n\x00", "control"}, {"x", "script", "#!/bin/sh\n" + strings.Repeat("x", maxScript), "larger than 16"},
		{"x", "cloud-init", "#cloud-config\nusers: default", "users: has to be a list"}, {"x", "cloud-init", "#cloud-config\nusers:\n", "users: has to be a list"},
		{" ", "script", "#!/bin/sh\nx", `"field":"name"`}, {"a\nb", "script", "#!/bin/sh\nx", `"field":"name"`}, {"My script", "script", "#!/bin/sh\nx", "already"},
	} {
		save("POST", path, x[0], x[1], x[2], 422, x[3])
	}
	save("PUT", path+"/gone", "x", "script", "#!/bin/sh\nx", 422, "deleted")
	save("POST", path, "second", "script", "#!/usr/bin/env python3\nx", 204, "")
	d, _ := loadInstallDefaults(ts.app.db)
	second := path + "/" + d.Scripts[1].ID
	if d.Scripts[1].ID == "mine" {
		t.Error("the client picked the ID")
	}
	ts.want(t, c, "PUT", second, `{"always":true}`, 204, "") // the rest stays
	ts.want(t, c, "GET", "/api/install/defaults", "", 200, first+`,{"id":"`+d.Scripts[1].ID+`","name":"second","type":"script","text":"#!/usr/bin/env python3\nx","always":true}]`)
	for text, want := range map[string]string{"#cloud-config\npackages: [tmux\n": `"warning":"This looks like broken YAML`, "#cloud-config\n# x": `"warning":"This cloud-config has no settings`} {
		save("PUT", second, "second", "cloud-init", text, 204, "")
		ts.want(t, c, "GET", "/api/install/defaults", "", 200, want)
	}
	big := "#!/bin/sh\n" + strings.Repeat("x", maxScript-10)
	for _, name := range []string{"3", "4", "5"} {
		save("POST", path, name, "script", big, 204, "")
	}
	save("POST", path, "6", "script", big, 422, "all scripts together")
	ts.want(t, c, "DELETE", path+"/first", "", 204, "")
	ts.want(t, c, "GET", "/api/install/defaults", "", 200, `"scripts":[{"id":"`+d.Scripts[1].ID)
}
