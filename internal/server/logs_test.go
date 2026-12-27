package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// logRows lists the logs in the database, "MAC'S LAST DIGIT LABEL RESULT", the oldest first.
func (cs *clients) logRows(t *testing.T) string {
	t.Helper()
	rows, err := cs.db.Query(`SELECT mac, label, result FROM logs ORDER BY at`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var list []string
	for rows.Next() {
		var mac, label, result string
		rows.Scan(&mac, &label, &result)
		list = append(list, strings.TrimSpace(mac[len(mac)-1:]+" "+label+" "+result))
	}
	return strings.Join(list, ", ")
}

func TestLogsKept(t *testing.T) {
	ts := withTool(t)
	c, cs, path := ts.loggedIn(t), ts.app.clients, "/api/v1/machines/"+mac1
	want := func(rows string) {
		t.Helper()
		if got := cs.logRows(t); got != rows {
			t.Errorf("logs: %q, want %q", got, rows)
		}
	}
	boot := func(id string) {
		cs.asks(mac1, "127.0.0.1", "snponly.efi")
		ts.menu(t)
		ts.next(t, mac1, "efi")
		ts.pick(t, id)
		time.Sleep(2 * time.Millisecond) // the key of a log
	}
	boot("tool")
	cs.saveLogs(false)
	want("") // it may go on
	cs.byMAC[mac1].logged = time.Now().Add(-2 * bootPause)
	cs.saveLogs(false)
	want("1 Tool 1.0 loading")
	cs.sending("127.0.0.1", "HTTP", "vmlinuz", -1, false)
	cs.saveLogs(true)
	want("1 Tool 1.0 loading") // the same one

	// after a restart its log is still there
	cs.save()
	again, err := newClients(ts.app.db, newEvents())
	if err != nil {
		t.Fatal(err)
	}
	if l := again.lines(mac1); len(l) != 4 || l[3] != "HTTP !vmlinuz is missing on the server" {
		t.Errorf("after a restart: %q", l)
	}
	ts.app.clients, cs = again, again

	boot("local") // nothing to tell
	cs.byMAC[mac1].LastAt -= 60
	boot("tool")
	cs.asks(mac1, "127.0.0.1", "snponly.efi") // does not get to the menu
	cs.sending("127.0.0.1", "TFTP", "snponly.efi", 100, false)(50)
	time.Sleep(2 * time.Millisecond)
	boot("tool")
	cs.saveLogs(true)
	want("1 Tool 1.0 loading, 1 Tool 1.0 loading, 1, 1 Tool 1.0 loading")
	_, body := ts.call(t, c, "GET", path, "")
	if n := strings.Count(body, `"log":`); n != 3 || strings.Count(body, `"label":`) != 4 {
		t.Errorf("%d logs before the last one, want 3, and the start from the disk: %s", n, body)
	}
	var at int64
	cs.db.QueryRow(`SELECT MIN(at) FROM logs`).Scan(&at)
	old := fmt.Sprintf("%s/logs/%d", path, at)
	ts.want(t, c, "GET", old, "", 200, `"text":"vmlinuz is missing on the server","bad":true}]`)
	ts.want(t, ts.browser(), "GET", old, "", 401, "")
	ts.want(t, c, "GET", path+"/logs/1", "", 404, "deleted")

	ts.want(t, c, "DELETE", "/api/logs", "", 204, "")
	cs.saveLogs(true)
	want("")
	ts.want(t, c, "GET", path+"/log", "", 200, "[]")
	ts.want(t, c, "GET", path, "", 200, `{"label":"Boot from local disk"`) // the history stays

	boot("tool")
	cs.saveLogs(true)
	ts.want(t, c, "DELETE", "/api/clients/"+mac1, "", 204, "")
	want("")
}

func TestLogsPruned(t *testing.T) {
	ts := newTestApp(t)
	c, cs := ts.loggedIn(t), ts.app.clients
	add := func(mac string, days, size int) {
		cs.db.Exec(`INSERT INTO logs VALUES (?, ?, 0, ?, '', '', ?)`, mac, time.Now().AddDate(0, 0, -days).UnixMilli(), fmt.Sprint(days), make([]byte, size))
	}
	for _, days := range []int{100, 60, 20, 1} {
		add(mac1, days, 10)
	}
	set := func(days string, status int, want string) {
		t.Helper()
		ts.want(t, c, "PUT", "/api/settings", `{"update_time":"04:00","menu_timeout":5,"keep_logs":`+days+`}`, status, "")
		if got := cs.logRows(t); got != want {
			t.Errorf("%s days: %q, want %q", days, got, want)
		}
	}
	ts.want(t, c, "GET", "/api/state", "", 200, `"keep_logs":30`)
	set("0", 204, "1 100, 1 60, 1 20, 1 1")
	set("1", 400, "1 100, 1 60, 1 20, 1 1")
	set("90", 204, "1 60, 1 20, 1 1")
	set("7", 204, "1 1")
	set("0", 204, "1 1")
	for i := range 40 {
		add(mac2, 50-i, 100)
	}
	if err := cs.pruneLogs(2500); err != nil {
		t.Fatal(err)
	}
	if got := strings.Fields(cs.logRows(t)); got[0] != "2" || got[1] != "30," || got[len(got)-2] != "1" {
		t.Errorf("the machine with the most did not lose its oldest ones: %q", got)
	}
}

// A machine that boots from another card keeps its logs, a card in another machine takes none along.
func TestLogsNetworkCards(t *testing.T) {
	ts := withTool(t)
	cs := ts.app.clients
	boot := func(mac, serial, uuid string) {
		cs.asks(mac, "127.0.0.1", "snponly.efi")
		ts.menuOf(t, mac, serial, uuid)
		ts.want(t, http.DefaultClient, "GET", "/client/picked?mac="+mac+"&entry=tool", "", 200, noWish)
		time.Sleep(2 * time.Millisecond)
	}
	boot(mac1, "ABC1234", uuid1)
	boot(mac2, "ABC1234", uuid1)
	cs.saveLogs(true)
	if got := cs.logRows(t); got != "2 Tool 1.0 loading, 2 Tool 1.0 loading" {
		t.Errorf("another card: %q", got)
	}
	boot(mac2, "XYZ9876", uuid2)
	cs.save()
	cs.saveLogs(true)
	if got := cs.logRows(t); got != "1 Tool 1.0 loading, 1 Tool 1.0 loading, 2 Tool 1.0 loading" {
		t.Errorf("another machine: %q", got)
	}
}
