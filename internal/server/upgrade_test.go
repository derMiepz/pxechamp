package server

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUpgradeAPI(t *testing.T) {
	name, files, sign, key, _ := fakeReleases(t, "#!/bin/sh\necho 1.2.0\n")
	sign(key)
	t.Cleanup(func() { release = "" })
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	none := func(why string) {
		t.Helper()
		ts.app.lookForRelease()
		if ts.app.upgradeState() != nil {
			t.Error(why + ": there is a newer release")
		}
	}
	none("a dev build")
	ts.want(t, c, "GET", "/api/state", "", 200, `"upgrade":null`)
	ts.want(t, c, "POST", "/api/upgrade", "", 409, "no newer release")
	ts.want(t, c, "POST", "/api/upgrade/look", "", 409, "test build")
	release = "1.2.0"
	none("the newest one")
	release = "1.2.0-beta.1"
	set := func(on string) {
		ts.want(t, c, "PUT", "/api/settings", `{"update_time":"04:00","menu_timeout":5,"look_for_releases":`+on+`}`, 204, "")
	}
	set("false")
	none("turned off")
	ts.want(t, c, "POST", "/api/upgrade/look", "", 204, "") // Look now goes without the daily look
	ts.want(t, c, "GET", "/api/state", "", 200, `"upgrade":{"version":"1.2.0"`)
	ts.app.newer, ts.app.askedForRelease = nil, false
	sums := files["/latest/download/SHA256SUMS"]
	setSetting(ts.app.db, "look_for_releases", "true")
	files["/latest/download/SHA256SUMS"] += "x"
	none("a wrong signature")
	ts.want(t, c, "POST", "/api/upgrade/look", "", 502, "wrong signature")
	files["/latest/download/SHA256SUMS"] = sums

	ts.app.lookForRelease()
	ts.want(t, c, "GET", "/api/state", "", 200, `"upgrade":{"version":"1.2.0","url":"`+releases+`/tag/v1.2.0","by":"web","command":"","busy":false,"error":""}`)
	ts.want(t, ts.browser(), "POST", "/api/upgrade", "", 401, "log in")

	// a download that is not what was signed: the old program stays, and the reason is there
	exe := filepath.Join(t.TempDir(), "pxechamp")
	os.WriteFile(exe, []byte("old"), 0o755)
	ts.app.newer.exe = exe
	files["/download/v1.2.0/"+name] = "something else"
	ts.want(t, c, "POST", "/api/upgrade", "", 204, "")
	for i := 0; ts.app.upgradeState().Busy && i < 100; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	ts.want(t, c, "GET", "/api/state", "", 200, "wrong checksum")
	if b, _ := os.ReadFile(exe); string(b) != "old" {
		t.Errorf("the program is %q", b)
	}
	ts.app.newer.By, ts.app.newer.Command = "package", "sudo apt install pxechamp"
	ts.want(t, c, "POST", "/api/upgrade", "", 409, "sudo apt install")
	set("false")
	ts.want(t, c, "GET", "/api/state", "", 200, `"upgrade":null`)
}

// The new program takes the place of the old one, and the old one comes back when serve of the new one fails.
func TestStartAnew(t *testing.T) {
	switch os.Getenv("START_ANEW") {
	case "up":
		_, _, sign, key, _ := fakeReleases(t, "#!/bin/sh\n[ \"$1\" = version ] && echo 1.2.0 || echo \"new: $PXECHAMP_UPGRADE $*\"\n")
		sign(key)
		release = "1.1.0"
		ts := newTestApp(t)
		ts.app.lookForRelease()
		ts.app.newer.exe = os.Getenv("START_EXE")
		ts.app.upgrade(*ts.app.newer)
		t.Fatal(ts.app.newer.Error)
	case "back":
		t.Fatal(orOld(errors.New("port 67 is taken")))
	}
	dir := t.TempDir()
	run := func(program, exe, how string) string {
		cmd := exec.Command(program, "-test.run=^TestStartAnew$")
		cmd.Dir = "internal/server" // TestMain goes up from there
		cmd.Env = append(os.Environ(), "START_ANEW="+how, "START_EXE="+exe, upgradeEnv+"=new")
		out, _ := cmd.CombinedOutput()
		return string(out)
	}
	exe := filepath.Join(dir, "pxechamp")
	os.WriteFile(exe, []byte("old"), 0o755)
	if out := run(os.Args[0], exe, "up"); !strings.Contains(out, "new: new -test.run=^TestStartAnew$") {
		t.Errorf("the new program did not start:\n%s", out)
	}
	if b, _ := os.ReadFile(exe + ".old"); string(b) != "old" {
		t.Errorf("the old program is %q", b)
	}

	me, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(exe)
	os.WriteFile(exe, me, 0o755)
	os.WriteFile(exe+".old", []byte("#!/bin/sh\necho \"old: $PXECHAMP_UPGRADE\"\n"), 0o755)
	if out := run(exe, exe, "back"); !strings.Contains(out, "old: failed: the new version did not start: port 67 is taken") {
		t.Errorf("the old program did not come back:\n%s", out)
	}
	if orOld(nil) != nil || orOld(errHelp) != errHelp {
		t.Error("orOld changes the error of a program that was not upgraded")
	}
}
