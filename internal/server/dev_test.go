//go:build dev

package server

import (
	"strings"
	"testing"
)

func TestDevEndpoints(t *testing.T) {
	ts := newTestApp(t)
	a := ts.loggedIn(t) // password1
	b := ts.browser()
	ts.want(t, b, "GET", "/api/dev", "", 401, "log in first")
	ts.want(t, b, "POST", "/api/login", `{"password":"password1"}`, 204, "")
	ts.want(t, a, "GET", "/api/dev", "", 200, `{"dev_password":false,"fake_clients":0,"fake_entries":0,"password_set":true}`)
	ts.want(t, a, "POST", "/api/dev/reset-password", "", 200, `"logged_out":1`)
	ts.want(t, a, "GET", "/api/dev", "", 200, `"dev_password":true`) // this session stays
	ts.want(t, b, "GET", "/api/state", "", 401, "")                  // the other one is gone
}

// The fake clients show every state; the last one boots while you watch.
func TestFakeClients(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	ts.want(t, c, "POST", "/api/dev/clients", "", 204, "")
	ts.want(t, c, "GET", "/api/dev", "", 200, `"fake_clients":21`)
	for _, want := range []string{`"result":"loaded"`, `"result":"broken"`, `"result":"skipped"`, `"id":"netinfo","label":"Network info","problem":""`, `"problem":"does not boot on BIOS"`, `"next":null,"last":null`} {
		ts.want(t, c, "GET", "/api/v1/machines", "", 200, want)
	}
	ts.want(t, c, "DELETE", "/api/dev/clients", "", 204, "")
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, "[]")
}

// The fake entries run through the real pipeline and end in their states.
func TestFakeEntries(t *testing.T) {
	ts := newTestApp(t)
	ts.app.about.Listen = strings.TrimPrefix(ts.URL, "http://")
	go ts.app.upd.run()
	c := ts.loggedIn(t)
	events := ts.listen(t, c)
	ts.want(t, c, "POST", "/api/dev/fake", "", 204, "")
	var runs string // they run side by side: in any order
	for range 5 {
		runs += waitEvent(t, events, "run", "")
	}
	for _, want := range []string{
		`"id":"fake-newer","name":"Fake: new version","new":"1.0","old":"","result":"installed"`,
		`"id":"fake-current","name":"Fake: up to date","new":"1.0","old":"","result":"installed"`,
		`"error":"checksum mismatch for fake-1.0.tar.gz`,
		`"error":"GET http://`, // fake-source: 503
		`"error":"extract fake-1.0.tar.gz: gzip: invalid header"`,
	} {
		if !strings.Contains(runs, want) {
			t.Errorf("no %s in %s", want, runs)
		}
	}
	waitEvent(t, events, "progress", `"id":"fake-slow","phase":"downloading"`)
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"id":"fake-newer","name":"Fake: new version","category":"install","arch":["bios","efi"],"downloads":true,"kernel":true,"enabled":true,"version":"1.0","size":`)
	ts.want(t, c, "GET", "/fake/fake-newer/version.json", "", 200, `"version":"1.1"`) // once 1.0 is downloaded
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"id":"fake-slow","name":"Fake: slow download","category":"tools","arch":["bios","efi"],"downloads":true,"kernel":true,"enabled":true,"version":"","size":0,"error":"","args":"","installed_at":null,"checked_at":null,"status":"updating","progress":{"id":"fake-slow","phase":"downloading"`)
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"id":"fake-off","name":"Fake: off","category":"tools","arch":["bios","efi"],"downloads":true,"kernel":true,"enabled":false`)
	ts.want(t, c, "GET", "/api/dev", "", 200, `"fake_entries":9`)
	if menu := ts.menu(t); !strings.Contains(menu, "item fake-current Fake: up to date 1.0") {
		t.Fatalf("fake-current is not in the menu:\n%s", menu)
	}
	ts.want(t, c, "DELETE", "/api/dev/fake", "", 204, "") // stops the slow ones
	ts.want(t, c, "GET", "/api/dev", "", 200, `"fake_entries":0`)
	if _, body := ts.call(t, c, "GET", "/api/v1/images", ""); strings.Contains(body, "fake-") {
		t.Fatalf("fake entries left: %s", body)
	}
}
