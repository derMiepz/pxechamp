package server

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// row is what the images page shows of an entry.
func (ts *testApp) row(t *testing.T, id string) string {
	t.Helper()
	w := httptest.NewRecorder()
	ts.app.handleImages(w, httptest.NewRequest("GET", "/api/v1/images", nil))
	var s struct{ Images []entryJSON }
	if err := json.NewDecoder(w.Body).Decode(&s); err != nil {
		t.Fatal(err)
	}
	for _, e := range s.Images {
		if e.ID == id {
			return strings.TrimSpace(e.Status + " " + e.Version + " " + e.Error)
		}
	}
	return "none"
}

// Two switches, one download: the menu and the images page show what is on, the files stay while
// one of the two is on.
func TestSharedFiles(t *testing.T) {
	for _, c := range []struct {
		rescue, test bool
		rows, needed string
	}{
		{true, true, "ok 13.04, ok 13.04", "systemrescue"},
		{false, true, "off, ok 13.04", "hwtest"},
		{true, false, "ok 13.04, off", "systemrescue"},
		{false, false, "off, off", ""},
	} {
		ts := newTestApp(t)
		data := ts.app.about.Data
		install(t, data, "systemrescue", "13.04")
		if err := syncEntries(ts.app.db, data, ts.app.upd.list()); err != nil {
			t.Fatal(err)
		}
		setEnabled(ts.app.db, "systemrescue", c.rescue)
		setEnabled(ts.app.db, "hwtest", c.test)
		if got := ts.row(t, "systemrescue") + ", " + ts.row(t, "hwtest"); got != c.rows {
			t.Errorf("%+v: rows %s", c, got)
		}
		ts.app.db.Exec(`UPDATE entries SET error = 'no network' WHERE id = 'systemrescue'`)
		failed := strings.ReplaceAll(strings.ReplaceAll(c.rows, "ok", "failed"), "13.04", "13.04 no network")
		if got := ts.row(t, "systemrescue") + ", " + ts.row(t, "hwtest"); got != failed {
			t.Errorf("%+v: rows after a failed update %s", c, got)
		}
		m := ts.menu(t)
		if strings.Contains(m, "item systemrescue ") != c.rescue || strings.Contains(m, "item hwtest ") != c.test {
			t.Errorf("%+v: menu\n%s", c, m)
		}
		for id, on := range map[string]bool{"systemrescue": c.rescue, "hwtest/20-min": c.test} {
			if got, _ := ts.app.target(id, ""); (got.problem == "") != on {
				t.Errorf("%+v: next boot %s: %q", c, id, got.problem)
			}
		}
		states, _ := loadStates(ts.app.db)
		needed := ""
		if e := userOf(ts.app.upd.list(), states, "systemrescue"); e != nil {
			needed = e.ID
		}
		if needed != c.needed {
			t.Errorf("%+v: needed by %q", c, needed)
		}
		ts.app.upd.enqueueEnabled(false) // the daily update
		if run, _ := ts.app.upd.status("systemrescue"); (run == "queued") != (c.needed != "") {
			t.Errorf("%+v: the daily update: %q", c, run)
		}
	}
}

// The download is stopped and the files are deleted with the last one turned off, not before.
func TestSharedDownload(t *testing.T) {
	u, s := newSlowApp(t, "a")
	if err := u.add(&Entry{ID: "b", Name: "b", Uses: "a"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { u.drop("b") })
	u.setEnabled("b", true) // joins the download of a
	u.setEnabled("a", false)
	u.wait(t, "a downloading")
	u.setEnabled("b", false)
	u.wait(t, "a ")

	u.setEnabled("b", true)
	u.wait(t, "a downloading")
	s.gate("a") <- false
	u.wait(t, "a failed")
	<-s.gate("a")          // closed again
	u.enqueueEnabled(true) // the start of serve, with a data directory from before
	u.wait(t, "a downloading")
	s.gate("a") <- true
	u.wait(t, "a installed")

	u.setEnabled("a", true)
	u.wait(t, "a installed")
	u.setEnabled("b", false)
	u.wait(t, "a installed")
	u.setEnabled("b", true)
	u.setEnabled("a", false)
	u.wait(t, "a installed")
	u.setEnabled("b", false)
	u.wait(t, "a ")
	if _, err := os.Stat(filepath.Join(u.data, "entries", "a")); err == nil {
		t.Error("the files are still there")
	}
}

// pxechamp update hwtest downloads the files of the other entry without turning that one on.
func TestSharedUpdateCmd(t *testing.T) {
	up := newTestUpstream(t)
	dir, data := testEntryDir(t, up.URL, toolYAML), t.TempDir()
	os.MkdirAll(filepath.Join(dir, "user"), 0o755)
	os.WriteFile(filepath.Join(dir, "user", "entry.yaml"), []byte("name: User\nuses: tool\nboot: {kernel: boot/vmlinuz}\n"), 0o644)
	tgz := makeTar(t, bootFiles, "gz")
	for _, c := range []struct{ version, id string }{{"1.0", "user"}, {"1.1", ""}} { // named, then daily
		up.release(c.version, "tool-"+c.version+".tar.gz", tgz, sum256(tgz))
		if err := updateCmd(strings.Fields("--data " + data + " --entries " + dir + " " + c.id)); err != nil {
			t.Fatal(err)
		}
		if v := installed(data, "tool"); v != c.version {
			t.Errorf("installed %q, want %s", v, c.version)
		}
	}
	db, err := openDB(filepath.Join(data, "pxechamp.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if st, _ := loadStates(db); st["tool"].Enabled || !st["user"].Enabled {
		t.Errorf("states %+v", st)
	}
}
