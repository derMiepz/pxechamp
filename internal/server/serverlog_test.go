package server

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
)

// The web UI shows the last lines, and none of them has a secret in it.
func TestServerLog(t *testing.T) {
	old := slog.Default()
	defer slog.SetDefault(old)
	serverLog.lines = nil
	slog.SetDefault(slog.New(slog.NewTextHandler(io.MultiWriter(io.Discard, &serverLog), nil)))
	ts := newTestApp(t)
	code := ts.app.auth.setupCode
	ts.app.printSetup(io.Discard)
	c := ts.loggedIn(t)
	ts.want(t, c, "PUT", "/api/install/defaults", `{"user":"","password":"install-secret","keymap":"us"}`, 204, "")
	_, token := ts.call(t, c, "POST", "/api/tokens", `{"name":"script","kind":"read"}`)
	token = token[strings.Index(token, `"token":"`)+9:]
	token = token[:strings.Index(token, `"`)]
	req, _ := http.NewRequest("GET", ts.URL+"/api/v1/machines", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 200 {
		t.Fatalf("token: %v %v", res, err)
	}
	ts.want(t, ts.browser(), "GET", "/api/log", "", 401, "")
	_, log := ts.call(t, c, "GET", "/api/log", "")
	if !strings.Contains(log, "level=INFO msg=\"api token made\"") {
		t.Errorf("not the log of the server: %q", log)
	}
	hash, _ := getSetting(ts.app.db, "admin_hash")
	for name, secret := range map[string]string{"setup code": code, "password": "install-secret", "token": token, "hash": hash} {
		if secret == "" || strings.Contains(log, secret) {
			t.Errorf("%s %q is empty or in the log: %s", name, secret, log)
		}
	}
	for i := range 2 * maxServerLines {
		slog.Warn(fmt.Sprint("line ", i))
	}
	_, log = ts.call(t, c, "GET", "/api/log", "")
	if n := strings.Count(log, "\n"); n != maxServerLines || !strings.HasSuffix(log, "\"line 999\"\n") {
		t.Errorf("%d lines, want the last %d", n, maxServerLines)
	}
}
