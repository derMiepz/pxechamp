package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A Windows in two languages is one row of the menu and one image, but each has its own files, share and update.
func TestTwoLanguages(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	data := ts.app.about.Data
	const id, en, path = "windows-10-pro", "windows-10-pro.en-us", "/api/entries/windows-10-pro"
	there := func(id, version string) {
		install(t, data, id, version)
		if err := syncEntries(ts.app.db, data, ts.app.upd.list()); err != nil {
			t.Fatal(err)
		}
	}
	menu := func(want, not []string) {
		t.Helper()
		got := ts.menu(t)
		for _, s := range want {
			if !strings.Contains(got, s) {
				t.Errorf("the menu has no %q", s)
			}
		}
		for _, s := range not {
			if strings.Contains(got, s) {
				t.Errorf("the menu has %q", s)
			}
		}
	}
	ts.want(t, c, "PUT", path, `{"enabled":true,"language":"de-de"}`, 204, "")
	there(id, "19045.1-de-de")
	ts.want(t, c, "PUT", path, `{"remove_language":"de-de"}`, 409, "delete the image")

	ts.want(t, c, "PUT", path, `{"enabled":true,"language":"en-us"}`, 204, "")
	one := []string{"item windows-10-pro Windows 10 Pro 19045.1-de-de ${} >\n", "item windows-10-pro/setup Setup\n", "item windows-10-pro/unattended Unattended\n"}
	menu(one, []string{en, "German"}) // the other one is not there yet
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `{"id":"windows-10-pro.en-us","language":"en-us","name":"English","version":"","size":0,"status":"queued","error":"","progress":null}`)

	there(en, "19045.1")
	menu([]string{
		"item windows-10-pro Windows 10 Pro ${} >\n",
		"item windows-10-pro/setup German (Setup)\nitem windows-10-pro/unattended German (Unattended)\nitem windows-10-pro.en-us/setup English (Setup)\nitem windows-10-pro.en-us/unattended English (Unattended)\n",
		"choose --default windows-10-pro/setup ", "/files/windows-10-pro/unattended/wimboot ", "/files/windows-10-pro.en-us/wimboot ", "/files/windows-10-pro.en-us/unattended/wimboot ",
	}, []string{"item windows-10-pro.en-us "})
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `{"id":"windows-10-pro.en-us/unattended","label":"English (Unattended)"}`)
	if got, ok := ts.app.target(en+"/unattended", "efi"); !ok || got.problem != "" || !got.unattended || got.image() != "Windows 10 Pro · English (Unattended)" || got.files[0] != en+"/unattended/wimboot" {
		t.Errorf("%+v", got)
	}

	// each has an error of its own, and the menu keeps both
	ts.app.db.Exec(`UPDATE entries SET error = 'no checksum' WHERE id = ?`, en)
	ts.app.upd.mu.Lock()
	ts.app.upd.queue = nil
	ts.app.upd.mu.Unlock()
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"error":"English: no checksum"`)
	menu([]string{"English (Setup)", "German (Setup)"}, nil)
	ts.want(t, c, "POST", "/api/v1/images/"+en+"/update", "", 204, "")
	if got := strings.Join(ts.app.upd.queue, " "); got != en {
		t.Errorf("queued: %s", got)
	}
	ts.want(t, c, "POST", "/api/v1/images/"+id+"/update", "", 204, "")
	if got := strings.Join(ts.app.upd.queue, " "); got != en+" "+id {
		t.Errorf("queued: %s", got)
	}

	// after a restart both are there
	again, err := newUpdater(ts.app.db, data, []*Entry{ts.app.upd.entry(id)})
	if err != nil || len(again.list()) != 2 || again.entry(en).shareName(data) != en+"_19045.1" {
		t.Errorf("after a restart: %v, %v", again.list(), err)
	}

	// the first one goes, and with it the next boots of it
	ts.get(t, "/client/next?mac="+mac1+"&platform=efi")
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"windows-10-pro/unattended"}`, 204, "")
	ts.want(t, c, "PUT", path, `{"remove_language":"de-de"}`, 204, "")
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"next":null`)
	menu([]string{"item windows-10-pro.en-us Windows 10 Pro 19045.1 ${} >\n", "item windows-10-pro.en-us/setup Setup\n"}, []string{"German", "item windows-10-pro/"})
	if got := ts.app.startID(id); got != en+"/setup" {
		t.Errorf("%s starts %s", id, got)
	}
	ts.want(t, c, "PUT", path, `{"enabled":true}`, 204, "") // it is on
	if states, _ := loadStates(ts.app.db); states[id].Enabled || !states[en].Enabled {
		t.Errorf("on: %+v", states)
	}

	ts.want(t, c, "PUT", path, `{"enabled":false}`, 204, "")
	ts.app.upd.mu.Lock()
	j := ts.app.upd.running[en]
	ts.app.upd.mu.Unlock()
	if j != nil {
		<-j.done
	}
	if _, err := os.Stat(filepath.Join(data, "entries", en)); err == nil {
		t.Error("its files are still there")
	}
	menu(nil, []string{id})
	ts.want(t, c, "PUT", path, `{"enabled":true,"language":"fr-fr"}`, 204, "")
	states, _ := loadStates(ts.app.db)
	if on := spoken(ts.app.upd.list(), states, ts.app.upd.entry(id)); len(on) != 1 || on[0].ID != id {
		t.Errorf("added anew: %v", on)
	}
}

// Each language has a name of its own.
func TestLanguageNames(t *testing.T) {
	seen := map[string]string{}
	for tag, name := range languageNames {
		if seen[name] != "" {
			t.Errorf("%s and %s are both %s", tag, seen[name], name)
		}
		seen[name] = tag
	}
	for _, e := range newTestApp(t).app.upd.list() {
		for _, l := range e.Languages {
			if languageNames[l] == "" {
				t.Errorf("%s: no name for %s", e.ID, l)
			}
		}
	}
}

// An ID with a dot is no language of what is before it, and all images are in the list.
func TestNoLanguage(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	_, list := ts.call(t, c, "GET", "/api/v1/images", "")
	for _, e := range ts.app.upd.list() {
		if e.base() != e.ID {
			t.Errorf("%s is a language of %s", e.ID, e.base())
		}
		if !strings.Contains(list, `{"id":"`+e.ID+`","name"`) {
			t.Errorf("%s is not in the list of images", e.ID)
		}
	}
	const id = "ubuntu-server-22.04"
	ts.want(t, c, "PUT", "/api/entries/"+id, `{"enabled":true,"args":"quiet"}`, 204, "")
	again, err := withLanguages(ts.app.db, ts.app.upd.list())
	states, _ := loadStates(ts.app.db)
	if on := spoken(again, states, ts.app.upd.entry("ubuntu-server-24.04")); err != nil || len(again) != len(ts.app.upd.list()) || len(on) != 0 || !states[id].Enabled {
		t.Errorf("%d images, 24.04 is on as %v: %v", len(again), on, err)
	}

	// a folder of the user can not take the ID of a language, there or not
	dir := filepath.Join(pluginDir(ts.app.about.Data), "windows-11-pro.de-de")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "entry.yaml"), []byte("name: Mine\nscript: exit\n"), 0o644)
	ts.app.plugins.scan()
	if e := ts.app.upd.entry("windows-11-pro.de-de"); e != nil || !strings.Contains(ts.app.plugins.faults()[0].Problem, "only small letters, digits and -") {
		t.Errorf("a plugin is a language: %+v, %v", e, ts.app.plugins.faults())
	}
	ts.want(t, c, "PUT", "/api/entries/windows-11-pro", `{"enabled":true}`, 204, "")
	ts.want(t, c, "PUT", "/api/entries/windows-11-pro", `{"language":"de-de"}`, 204, "")
	os.WriteFile(filepath.Join(dir, "entry.yaml"), []byte("name: Mine too\nscript: exit\n"), 0o644)
	ts.app.plugins.scan()
	if e := ts.app.upd.entry("windows-11-pro.de-de"); e == nil || !e.Windows {
		t.Errorf("the plugin took the language away: %+v", e)
	}
	os.RemoveAll(dir)
	ts.app.plugins.scan()
	if states, _ := loadStates(ts.app.db); ts.app.upd.entry("windows-11-pro.de-de") == nil || !states["windows-11-pro.de-de"].Enabled {
		t.Error("the language went with the plugin")
	}
}
