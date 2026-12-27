package server

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The script is inside the programs, which scripts/start-system.sh makes.
func TestStartSystem(t *testing.T) {
	read := func(name string) []byte {
		return embedded("entries/start-system/" + name)
	}
	for _, program := range []string{"start.efi", "secure.img"} {
		for _, cfg := range []string{"grub.cfg", "kernels.cfg"} {
			if !bytes.Contains(read(program), read(cfg)) {
				t.Errorf("%s has changed: run scripts/start-system.sh", cfg)
			}
		}
	}
	if !bytes.Contains(read("start.efi"), []byte("the firmware has no HTTP")) {
		t.Error("start.efi is without scripts/start-system.patch: it hangs when the firmware has no HTTP")
	}
}

// A GRUB that never asked gets no addresses the next time, until one has asked.
func TestStartAlone(t *testing.T) {
	app := newTestApp(t)
	get := func(path string) string {
		_, b := app.call(t, http.DefaultClient, "GET", path, "")
		return b
	}
	const mac = "52:54:00:00:00:01"
	for i, want := range []bool{true, false, false, true} {
		get("/client/next?platform=efi&mac=" + mac)
		get("/client/picked?entry=start-system&mac=" + mac)
		if got := strings.Contains(get("/files/start-system/secure.img?net=192.168.1.20/255.255.255.0"), "192.168.1.20/24"); got != want {
			t.Errorf("start %d: addresses %v, want %v", i, got, want)
		}
		if i == 2 {
			get("/client/grub?")
		}
	}
}

// GRUB asks once a second: only the first question and those with a choice or an error are in the log.
func TestStartQuiet(t *testing.T) {
	var log bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(old)
	app := newTestApp(t)
	h := logRequests(handler(app.app))
	ask := func(path string, want int) {
		t.Helper()
		log.Reset()
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = "127.0.0.1:1"
		h.ServeHTTP(httptest.NewRecorder(), r)
		if got := strings.Count(log.String(), "path=/client/grub"); got != want {
			t.Errorf("%s: %d lines in the log, want %d", path, got, want)
		}
	}
	const one = "&s=Debian+13+(hd0,gpt1)"
	ask("/client/grub?"+one, 1) // 404: nobody knows the machine
	ask("/client/next?platform=efi&mac=52:54:00:00:00:01", 0)
	ask("/client/grub?&t=....."+one, 1)
	ask("/client/grub?&t=...."+one, 0)
	ask("/client/grub?&t=...."+one, 0)
	app.app.clients.byMAC["52:54:00:00:00:01"].found.pick = 0
	ask("/client/grub?&t=..."+one, 1)
}

// GRUB asks, the page shows what it has found and picks one, GRUB gets its number.
func TestStartFound(t *testing.T) {
	app := newTestApp(t)
	page := app.loggedIn(t)
	get := func(path string) string {
		_, b := app.call(t, http.DefaultClient, "GET", path, "")
		return b
	}
	const mac, ask = "52:54:00:00:00:01", "/client/grub?&s=Debian+13+(hd0,gpt1)&s=Windows+(hd1,gpt1)"
	pick := func(system string, status int) {
		t.Helper()
		app.want(t, page, "POST", "/api/clients/"+mac+"/start", `{"system":"`+system+`"}`, status, "")
	}
	shown := func(want string) {
		t.Helper()
		app.want(t, page, "GET", "/api/v1/machines", "", 200, want)
	}
	get("/client/next?platform=efi&mac=" + mac)
	get("/client/picked?entry=start-system&mac=" + mac)
	shown(`"found":{"state":"starting"`)
	for range 2 {
		if got := get(ask); got != "answer=none\n" {
			t.Errorf("got %q", got)
		}
	}
	shown(`"found":{"state":"menu","systems":["Debian 13 (hd0,gpt1)","Windows (hd1,gpt1)"]}`)
	pick("another", 409)
	pick("Windows (hd1,gpt1)", 204)
	for range 2 { // UEFI fetches it twice
		if got := get(ask); got != "answer=1   \n" {
			t.Errorf("got %q", got)
		}
	}
	shown(`"found":{"state":"started","systems":["Windows (hd1,gpt1)"]}`)
	pick("Windows (hd1,gpt1)", 409)

	// the only one starts by itself, unless somebody cancels that
	const one = "&s=Debian+13+(hd0,gpt1)"
	get("/client/grub?&t=.....&own=hd1" + one)
	shown(`"systems":["Debian 13 (hd0,gpt1)"],"own":"hd1","seconds":5}`)
	get("/client/grub?&t=...." + one)
	shown(`"seconds":4}`)
	pick("", 204)
	shown(`"systems":["Debian 13 (hd0,gpt1)"],"own":"hd1"}`)
	for range 2 {
		if got := get("/client/grub?start&t=" + one); got != "answer=wait\n" {
			t.Errorf("got %q", got)
		}
	}
	if got := get("/client/grub?&t=" + one); got != "answer=none\n" {
		t.Errorf("got %q", got)
	}
	get("/client/grub?start&t=" + one)
	shown(`"found":{"state":"menu"`)

	// nothing found: it asks all the same, and reboots from here, a token may do that, too
	const nothing = "/client/grub?"
	for range 2 {
		if got := get(nothing); got != "answer=none\n" {
			t.Errorf("got %q", got)
		}
	}
	shown(`"found":{"state":"menu","systems":[]}`)
	app.want(t, page, "PUT", "/api/v1/machines/"+mac, `{"next":"netinfo"}`, 204, "")
	app.want(t, page, "POST", "/api/v1/machines/"+mac+"/restart", "", 204, "")
	app.want(t, page, "POST", "/api/v1/machines/"+mac+"/restart", "", 409, "already")
	shown(`"found":{"state":"reboots"`)
	for range 2 {
		if got := get(nothing); got != "answer=boot\n" {
			t.Errorf("got %q", got)
		}
	}
	if got := get("/client/next?platform=efi&mac=" + mac); !strings.Contains(got, "set target netinfo\n") {
		t.Errorf("the next boot: %q", got)
	}
	app.want(t, page, "POST", "/api/v1/machines/"+mac+"/restart", "", 404, "no Linux")

	const line = `pxechamp="http://10.0.0.2 192.168.1.20/24 `
	for _, name := range []string{"start.efi", "secure.img"} {
		old := get("/files/start-system/" + name)
		if b := get("/files/start-system/" + name + "?net=192.168.1.20/255.255.255.0"); !strings.Contains(b, line) || len(b) != len(old) {
			t.Errorf("%s does not know its addresses", name)
		}
		if b := get("/files/start-system/" + name + "?net=192.168.1.20/$(reboot)"); b != old {
			t.Errorf("%s has changed", name)
		}
	}
}
