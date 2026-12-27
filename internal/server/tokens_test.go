package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// bearerClient sends its token with every request.
type bearerClient string

func (b bearerClient) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

func withToken(token string) *http.Client { return &http.Client{Transport: bearerClient(token)} }

func (ts *testApp) newToken(t *testing.T, c *http.Client, body string) apiToken {
	t.Helper()
	status, answer := ts.call(t, c, "POST", "/api/tokens", body)
	var tok apiToken
	if err := json.Unmarshal([]byte(answer), &tok); err != nil || status != 200 {
		t.Fatalf("%d %s", status, answer)
	}
	return tok
}

func TestTokens(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	ts.want(t, c, "GET", "/api/tokens", "", 200, "[]")
	tok := ts.newToken(t, c, `{"name":" ansible ","kind":"read"}`)
	if !regexp.MustCompile(`^pc_[A-Za-z0-9_-]{43}$`).MatchString(tok.Token) || tok.Name != "ansible" || tok.ExpiresAt != nil || tok.LastUsed != nil {
		t.Errorf("%+v", tok)
	}
	var stored string
	ts.app.db.QueryRow(`SELECT token_hash || name || kind FROM tokens`).Scan(&stored)
	if stored != sha(tok.Token)+"ansibleread" {
		t.Errorf("stored: %s", stored)
	}
	ts.want(t, c, "GET", "/api/tokens", "", 200, `"expires_at":null,"last_used":null}]`)
	script := withToken(tok.Token)
	ts.want(t, script, "GET", "/api/v1/machines", "", 200, "[]")
	if _, list := ts.call(t, c, "GET", "/api/tokens", ""); strings.Contains(list, "pc_") || strings.Contains(list, `"last_used":null`) {
		t.Errorf("the list: %s", list)
	}
	for body, want := range map[string]string{
		`{"kind":"read"}`:                                                "enter a name",
		`{"name":"a\nb","kind":"read"}`:                                  "line break",
		`{"name":"a","kind":"admin"}`:                                    "read or control",
		`{"name":"a","kind":"read","expires_at":"2020-01-01T00:00:00Z"}`: "over already",
	} {
		ts.want(t, c, "POST", "/api/tokens", body, 422, want)
	}
	// deleted, and expired
	ts.want(t, c, "DELETE", "/api/tokens/99", "", 404, "")
	ts.want(t, c, "DELETE", "/api/tokens/1", "", 204, "")
	ts.want(t, script, "GET", "/api/v1/machines", "", 401, "deleted or expired")
	tok = ts.newToken(t, c, `{"name":"a","kind":"read","expires_at":"`+time.Now().Add(time.Hour).Format(time.RFC3339)+`"}`)
	ts.want(t, withToken(tok.Token), "GET", "/api/v1/machines", "", 200, "")
	ts.app.db.Exec(`UPDATE tokens SET expires_at = ?`, time.Now().Unix())
	ts.want(t, withToken(tok.Token), "GET", "/api/v1/machines", "", 401, "")
}

// Each kind can do what is in tokenRoutes and nothing else, whatever routes there are.
func TestTokenRoutes(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	read, control := ts.newToken(t, c, `{"name":"r","kind":"read"}`).Token, ts.newToken(t, c, `{"name":"c","kind":"control"}`).Token
	status := func(token, method, path string) int {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, method, ts.URL+path, strings.NewReader("{}"))
		res, err := withToken(token).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close() // the events go on
		return res.StatusCode
	}
	public := []string{"/api/auth", "/api/setup", "/api/login", "/api/logout"} // they look at no token
	checked := 0
	for _, r := range routes(t) {
		method, path, ok := strings.Cut(r, " ")
		if !ok {
			method, path = "GET", r+"nope"
		}
		if !strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/api/dev") && !devBuild {
			continue
		}
		skip := false
		for _, p := range public {
			skip = skip || path == p
		}
		if skip {
			continue
		}
		checked++
		path = regexp.MustCompile(`\{\w+\}`).ReplaceAllString(path, "x")
		for kind, token := range map[string]string{"read": read, "control": control} {
			need, open := tokenRoutes[r]
			allowed := open && (need == "read" || kind == "control")
			if got := status(token, method, path); (got != 403) != allowed || got == 401 {
				t.Errorf("%s with a %s token: %d, allowed %v", r, kind, got, allowed)
			}
		}
	}
	if checked < 30 {
		t.Errorf("only %d routes checked", checked)
	}
	// the login page tells a token nothing, and a method that a route does not have opens nothing
	ts.want(t, withToken(control), "GET", "/api/auth", "", 200, `"authenticated":false`)
	ts.want(t, withToken(control), "PUT", "/api/v1/images", "{}", 403, "")
}

// Wrong tokens have a limit, which stops neither valid ones nor the login. A wrong token next to a
// valid session is refused, one in the URL is none, and another scheme belongs to a proxy.
func TestWrongTokens(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	tok := ts.newToken(t, c, `{"name":"a","kind":"read"}`).Token
	ts.want(t, http.DefaultClient, "GET", "/api/v1/machines?token="+url.QueryEscape(tok)+"&access_token="+url.QueryEscape(tok), "", 401, "log in first")
	c.Transport = bearerClient("pc_wrong")
	for range maxFails {
		ts.want(t, c, "GET", "/api/v1/machines", "", 401, "wrong")
	}
	ts.want(t, c, "GET", "/api/v1/machines", "", 429, "too many")
	c.Transport = nil
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, "")
	ts.want(t, withToken(tok), "GET", "/api/v1/machines", "", 200, "")
	ts.want(t, ts.browser(), "POST", "/api/login", `{"password":"password1"}`, 204, "")
	for _, h := range []string{"Basic YTpi", "Bearer", "Bearer "} { // of a proxy, and of the API page without a token
		req, _ := http.NewRequest("GET", ts.URL+"/api/v1/machines", nil)
		req.Header.Set("Authorization", h)
		if res, err := c.Do(req); err != nil || res.StatusCode != 200 {
			t.Errorf("%q with a session: %v %v", h, res, err)
		}
	}
	// a page of another origin can't use a token either
	req, _ := http.NewRequest("POST", ts.URL+"/api/v1/images/update", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Origin", "https://evil.example")
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 403 {
		t.Errorf("another origin: %v %v", res, err)
	}
}

// A token sets the next boot and restarts, but never while Quick install works on the disk: there
// the web UI asks.
func TestTokenControl(t *testing.T) {
	ts := withTool(t)
	c := ts.loggedIn(t)
	script := withToken(ts.newToken(t, c, `{"name":"cron","kind":"control"}`).Token)
	path := "/api/v1/machines/" + mac1
	ts.typedLinux(t, mac1, "nas")
	ts.want(t, script, "PUT", path, `{"next":"tool"}`, 204, "")
	run := &installRun{until: time.Now().Add(time.Hour), offer: installOffer{MAC: mac1}}
	ts.app.installs.runs["x"] = run
	for _, state := range []string{"keyboard", "answered", "started", "loading", "writing"} {
		ts.app.installs.mu.Lock()
		run.status.State = state
		ts.app.installs.mu.Unlock()
		ts.want(t, script, "POST", path+"/restart", "", 409, "Quick install runs")
	}
	ts.app.installs.mu.Lock()
	run.status.State = "done"
	ts.app.installs.mu.Unlock()
	ts.want(t, script, "POST", path+"/restart", "", 204, "")
	ts.want(t, script, "GET", path+"/log", "", 200, "Rebooted with the API token cron")
	ts.app.clients.mu.Lock()
	if !ts.app.clients.byMAC[mac1].rebooted.IsZero() {
		t.Error("the menu waits for a script")
	}
	ts.app.clients.mu.Unlock()
}
