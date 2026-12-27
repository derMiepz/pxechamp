package server

import (
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const hwReport = "state running\nmac " + mac1 + "\nminutes 480\nseconds 130\ntemp 70\nhottest 75\nwarning PCIe corrected transfer errors.\ndisk 1|sda|WDC|36 °C, 12 bad sectors\n"

func TestHWTestReport(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	send := func(body string, status int) {
		t.Helper()
		ts.want(t, http.DefaultClient, "POST", "/client/hwtest", body, status, "")
	}
	clients := func(want string) { t.Helper(); ts.want(t, c, "GET", "/api/v1/machines", "", 200, want) }
	send(hwReport, 404) // a machine that is not in the list
	ts.next(t, mac1, "pcbios")
	send(hwReport, 204)
	clients(`"silent":false,"minutes":480,"seconds":130,"temp":70,"hottest":75,"failures":[],"warnings":["PCIe corrected transfer errors."],"disks":[{"health":"warn","name":"sda","model":"WDC","values":"36 °C, 12 bad sectors"}]`)

	cs := ts.app.clients
	cs.save()
	cs.mu.Lock()
	cs.byMAC[mac1].hwTest.At = time.Now().Truncate(10 * time.Minute)
	cs.mu.Unlock()
	send(hwReport, 204)
	if len(cs.dirty) > 0 {
		t.Error("a report without news is written to the disk")
	}
	cs.mu.Lock()
	cs.byMAC[mac1].hwTest.At = time.Now().Add(-2 * time.Minute)
	cs.mu.Unlock()
	clients(`"silent":true`)

	send(strings.Replace(hwReport, "state running", "state failed\nfailure bad RAM", 1), 204)
	cs.save()
	again, err := newClients(ts.app.db, ts.app.upd.ev)
	if err != nil || again.byMAC[mac1].hwTest == nil || again.byMAC[mac1].hwTest.State != "failed" {
		t.Errorf("not there after a restart: %v", err)
	}

	for _, bad := range []string{"", "state running\n", "mac " + mac1 + "\nstate great\n", strings.Repeat("x", 40<<10)} {
		send(bad, 400)
	}
	_, h := readHWTest("mac " + mac1 + "\nstate failed\nminutes -5\nseconds 1e9\ntemp 99999999999999999999\nhottest 9999\nother 1\ndisk 7|a\x1b[31m|b|c\ndisk x\n" +
		strings.Repeat("failure "+strings.Repeat("é", 400)+"\n", 50))
	if h.Minutes != 0 || h.Seconds != 0 || h.Temp != 200 || h.Hottest != 200 || len(h.Failures) != 20 || len([]rune(h.Failures[0])) != 300 || !slices.Equal(h.Disks, []hwDisk{{"", "a[31m", "b", "c"}}) {
		t.Errorf("made-up values: %+v", h)
	}
}

// The tests before the last one stay, 5 in all. Reports of the same test are one.
func TestHWTestHistory(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	ts.next(t, mac1, "pcbios")
	send := func(state string, minutes, seconds int) {
		t.Helper()
		ts.want(t, http.DefaultClient, "POST", "/client/hwtest", fmt.Sprintf("mac %s\nstate %s\nminutes %d\nseconds %d\n", mac1, state, minutes, seconds), 204, "")
	}
	history := func(want ...string) {
		t.Helper()
		m := ts.app.clients.byMAC[mac1]
		got := []string{}
		for _, h := range append([]*hwTest{m.hwTest}, m.Tests...) {
			got = append(got, fmt.Sprintf("%s %d", h.State, h.Seconds))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q, want %q", got, want)
		}
	}
	send("running", 1, 0)
	send("running", 1, 50)
	send("passed", 1, 61)
	send("passed", 1, 61) // the answer to the one before was lost
	history("passed 61")
	send("running", 1, 0)
	send("running", 1, 30) // froze, then a new one
	send("running", 1, 10)
	history("running 10", "running 30", "passed 61")
	ts.want(t, c, "GET", "/api/v1/machines/"+mac1, "", 200, `"hwtests":[{"state":"running",`)
	send("failed", 1, 20)
	send("passed", 1, 62) // the server was away until its end
	send("stopped", 5, 70)
	send("running", 5, 0)
	history("running 0", "stopped 70", "passed 62", "failed 20", "running 30")
	ts.app.clients.save()
	again, err := newClients(ts.app.db, ts.app.upd.ev)
	if err != nil || len(again.byMAC[mac1].Tests) != maxTests {
		t.Errorf("not there after a restart: %v", err)
	}
	ts.want(t, c, "DELETE", "/api/clients/"+mac1, "", 204, "")
}

// A machine that was known by two network cards keeps the tests of both.
func TestHWTestAbsorb(t *testing.T) {
	at := func(day int) *hwTest { return &hwTest{Minutes: day, At: time.Date(2027, 1, day, 0, 0, 0, 0, time.UTC)} }
	cs := newTestApp(t).app.clients
	c := &client{MAC: mac1, hwTest: at(5), profile: profile{Tests: []*hwTest{at(2)}}}
	o := &client{MAC: "52:54:00:99:00:02", hwTest: at(6), profile: profile{Tests: []*hwTest{at(4), at(3), at(1)}}}
	cs.byMAC[c.MAC], cs.byMAC[o.MAC] = c, o
	cs.absorb(c, o)
	days := []int{c.hwTest.Minutes}
	for _, h := range c.Tests {
		days = append(days, h.Minutes)
	}
	if !slices.Equal(days, []int{6, 5, 4, 3, 2}) {
		t.Errorf("tests %v", days)
	}
}

// The test in a database of 0.1.0-beta.1 stays, and the next one does not replace it.
func TestHWTestOfBeta1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pxechamp.db")
	old, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`CREATE TABLE clients (
		mac TEXT PRIMARY KEY, hostname TEXT NOT NULL, ip TEXT NOT NULL, arch TEXT NOT NULL,
		model TEXT NOT NULL DEFAULT '', serial TEXT NOT NULL DEFAULT '',
		last_seen INT NOT NULL, next TEXT NOT NULL,
		last_entry TEXT NOT NULL, last_at INT NOT NULL, last_result TEXT NOT NULL, last_reason TEXT NOT NULL DEFAULT '',
		hwtest TEXT NOT NULL DEFAULT '', pass TEXT NOT NULL DEFAULT '', profile TEXT NOT NULL DEFAULT '');
		INSERT INTO clients VALUES ('` + mac1 + `', 'nas', '', 'efi', '', '', 1, '', '', 0, '', '',
		'{"state":"failed","at":"2026-12-27T14:02:00+01:00","silent":false,"minutes":20,"seconds":1203,"temp":60,"hottest":78,"failures":["bad RAM"],"warnings":[],"disks":[{"health":"ok","name":"sda","model":"WDC","values":"36 °C"}]}',
		'', '{"Name":"NAS","Boots":[{"Entry":"Tool","Result":"loaded","At":5}]}')`); err != nil {
		t.Fatal(err)
	}
	old.Close()
	for range 2 { // the first start writes it anew
		db, err := openDB(path)
		if err != nil {
			t.Fatal(err)
		}
		cs, err := newClients(db, newEvents())
		if err != nil {
			t.Fatal(err)
		}
		m := cs.byMAC[mac1]
		if m == nil || m.Name != "NAS" || len(m.Boots) != 1 || m.hwTest == nil || m.hwTest.Hottest != 78 || !slices.Equal(m.hwTest.Failures, []string{"bad RAM"}) || len(m.hwTest.Disks) != 1 || len(m.Tests) != 0 {
			t.Fatalf("the test is gone: %+v", m)
		}
		if err := cs.flush(mac1); err != nil {
			t.Fatal(err)
		}
		db.Close()
	}
}

// The script tells how the test goes, and gives the same result when nobody listens.
func TestHardwareTestReports(t *testing.T) {
	t.Parallel()
	const pass = "sleep 6; echo 'Status: PASS - please verify no corrected errors'\n"
	var mu sync.Mutex
	var reports []*hwTest
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/client/hardware" {
			return
		}
		mac, h := readHWTest(string(b))
		if mac != mac1 || r.URL.Path != "/client/hwtest" {
			t.Errorf("%s: %q", r.URL.Path, b)
			return
		}
		mu.Lock()
		reports = append(reports, h)
		mu.Unlock()
	}))
	defer s.Close()
	run := func(server string) string {
		return hwtest(t, map[string]string{
			"../proc/cmdline":      "ip=dhcp ar_source=" + server + "/files/hwtest ar_attempts=5 hwtest.mac=" + mac1 + " hwtest.minutes=1\n",
			"class/block/sda/size": "8\n", "class/block/sda/device/model": "x\n", "smart/sda": hddBad,
			"class/block/sdb/size": "8\n", "class/block/sdb/device/model": "x\n", "smart/sdb": noSmart,
		}, "", pass)
	}
	run(s.URL)
	var last *hwTest
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline) && (last == nil || last.State == "running"); time.Sleep(50 * time.Millisecond) {
		mu.Lock()
		if n := len(reports); n > 0 {
			last = reports[n-1]
		}
		mu.Unlock()
	}
	mu.Lock()
	defer mu.Unlock()
	if len(reports) < 3 || reports[0].State != "running" {
		t.Fatalf("%d reports", len(reports))
	}
	want := []hwDisk{{"warn", "sda", "WDC WD40EFRX-68N3", "36 °C, 12 bad sectors, 31044 h"}, {"", "sdb", "QEMU QEMU HARDDIS", ""}}
	if last.State != "warnings" || last.Minutes != 1 || last.Seconds < 6 || len(last.Warnings) != 1 || !slices.Equal(last.Disks, want) {
		t.Errorf("the last report: %+v", last)
	}
	if out := run("http://127.0.0.1:1"); !strings.Contains(out, "with warnings") {
		t.Errorf("without a server:\n%s", out)
	}
}
