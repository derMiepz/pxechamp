package server

import (
	"io"
	"net/http"
	"net/http/httptest"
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
