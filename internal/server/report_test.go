package server

import (
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestScriptReport(t *testing.T) {
	ts := newTestApp(t)
	c, cs, path := ts.loggedIn(t), ts.app.clients, "/api/v1/machines/"+mac1
	const token = "abcdefghijklmnopqrstuv"
	install := func(scripts string) {
		ts.next(t, mac1, "efi")
		cs.mu.Lock()
		cs.starts(cs.byMAC[mac1], target{label: "Quick install"})
		cs.mu.Unlock()
		ts.app.installs.runs[token] = &installRun{until: time.Now().Add(time.Hour), offer: installOffer{MAC: mac1}, status: installStatus{State: "writing", Hostname: "nas"}}
		ts.machine(t, token, url.Values{"state": {"done"}, "scripts": {hex.EncodeToString([]byte(scripts))}})
	}
	report := func(token, state, result, output string, status int) {
		t.Helper()
		res, err := http.PostForm(ts.URL+"/client/report", url.Values{"token": {token}, "state": {state}, "result": {result}, "output": {output}})
		if err != nil {
			t.Fatal(err)
		}
		if res.Body.Close(); res.StatusCode != status {
			t.Errorf("report: %d, want %d", res.StatusCode, status)
		}
	}
	const good = `{"v1": {"datasource": "DataSourceNoCloud", "errors": []}}`
	report("", "done", good, "", 403)
	install("")
	ts.want(t, c, "GET", path, "", 200, `"scripts":null`)
	report(token, "done", good, "", 403) // it has none

	install("one\n")
	ts.want(t, c, "GET", path, "", 200, `"scripts":{"state":"waiting","failed":[]}`)
	report(token, "done", good, "", 204)
	ts.want(t, c, "GET", path, "", 200, `"scripts":{"state":"ok","failed":[]}`)
	report(token, "done", good, "", 403) // once
	if rows := cs.logRows(t); rows != "" {
		t.Errorf("logs of what went well: %s", rows)
	}

	install("one\ndocker setup\n")
	report(token, "done", `{"v1": {"errors": ["('package_update_upgrade_install', ProcessExecutionError('x'))", "('scripts_user', RuntimeError('Runparts: 2 failures (part-002,runcmd) in 3 attempted commands'))"]}}`, "10%\r20%\r\n\x1b[31mE: no\x1b[0m package\n\n", 204)
	ts.want(t, c, "GET", path, "", 200, `"failed":["packages","docker setup","runcmd"]`)
	if rows := cs.logRows(t); rows != "1 First start of  scripts" {
		t.Errorf("logs: %q", rows)
	}
	var at string
	cs.db.QueryRow(`SELECT at FROM logs`).Scan(&at)
	_, log := ts.call(t, c, "GET", path+"/logs/"+at, "")
	if !strings.Contains(log, `"text":"20%"`) || !strings.Contains(log, `"text":"E: no package"`) || !strings.Contains(log, `"bad":true`) {
		t.Errorf("the output: %s", log)
	}
	_, made := ts.call(t, c, "POST", "/api/tokens", `{"name":"script","kind":"control"}`)
	_, made, _ = strings.Cut(made, `"token":"`)
	made, _, _ = strings.Cut(made, `"`)
	req, _ := http.NewRequest("GET", ts.URL+path+"/logs/"+at, nil)
	req.Header.Set("Authorization", "Bearer "+made)
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 403 {
		t.Errorf("a token reads the output: %v %v", res, err)
	}

	install("one\n")
	report(token, "restarted", "", "Rebooting", 204)
	ts.want(t, c, "GET", path, "", 200, `"scripts":{"state":"restarted","failed":[]}`)
	install("one\n")
	cs.byMAC[mac1].Installed.At -= 25 * 3600
	report(token, "done", good, "", 403) // too late
	ts.want(t, c, "GET", path, "", 200, `"scripts":{"state":"silent","failed":[]}`)
}
