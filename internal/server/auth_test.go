package server

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type testApp struct {
	*httptest.Server
	app *webApp
}

// newTestApp serves the web UI, the API and the boot files of entries (the built-in ones
// when none are given) on 10.0.0.2 (eth0), without PXE listeners.
func newTestApp(t *testing.T, entries ...*Entry) *testApp {
	t.Helper()
	if entries == nil {
		entries, _ = loadEntries("")
	}
	app, err := newWebApp(about{Listen: ":80", Data: t.TempDir()}, entries, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.db.Close() })
	app.net.Store(&netInfo{Interface: "eth0", IP: "10.0.0.2", Source: "route", base: "http://10.0.0.2"})
	ts := httptest.NewServer(handler(app))
	t.Cleanup(ts.Close)
	return &testApp{ts, app}
}

// browser is a client with its own cookies.
func (ts *testApp) browser() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar}
}

// call sends a JSON request and returns the status and body.
func (ts *testApp) call(t *testing.T, c *http.Client, method, path, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func (ts *testApp) want(t *testing.T, c *http.Client, method, path, body string, status int, contains string) {
	t.Helper()
	if got, b := ts.call(t, c, method, path, body); got != status || !strings.Contains(b, contains) {
		t.Errorf("%s %s: %d %q, want %d with %q", method, path, got, b, status, contains)
	}
}

// The link stands alone on its line, so that a terminal can open it.
func TestSetupLink(t *testing.T) {
	ts := newTestApp(t)
	var log strings.Builder
	ts.app.printSetup(&log)
	if link := "\nhttp://10.0.0.2/#setup=" + ts.app.auth.setupCode + "\n"; !strings.Contains(log.String(), link) {
		t.Errorf("no line %q in %q", link, log.String())
	}
	ts.app.auth.setupCode = "" // a password is set
	log.Reset()
	if ts.app.printSetup(&log); log.String() != "" {
		t.Errorf("a link without a setup: %q", log.String())
	}
}

// At the first start the program says where the data goes, unless somebody has chosen the place.
func TestDataHint(t *testing.T) {
	ts := newTestApp(t)
	files := containerFiles
	defer func() { containerFiles = files }()
	container := filepath.Join(t.TempDir(), ".dockerenv")
	os.WriteFile(container, nil, 0o644)
	line := "\nImages and settings are in " + defaultData + ". Another folder? Start with --data DIR.\n"
	for _, c := range []struct{ name, data, socket, file, code, want string }{
		{"first start", "", "", "", "1", line},
		{"--data", "/srv/pxechamp", "", "", "1", ""},
		{"--data with the usual folder", defaultData, "", "", "1", ""},
		{"service", "", "/run/systemd/notify", "", "1", ""},
		{"container", "", "", container, "1", ""},
		{"password set", "", "", "", "", ""},
	} {
		t.Setenv("NOTIFY_SOCKET", c.socket)
		containerFiles = []string{c.file}
		ts.app.auth.setupCode = c.code
		var got strings.Builder
		if ts.app.printData(&got, dataHint(c.data)); got.String() != c.want {
			t.Errorf("%s: %q, want %q", c.name, got.String(), c.want)
		}
	}
}

// loggedIn sets the password with the setup code and returns a logged in browser.
func (ts *testApp) loggedIn(t *testing.T) *http.Client {
	t.Helper()
	c := ts.browser()
	ts.want(t, c, "POST", "/api/setup", `{"code":"`+ts.app.auth.setupCode+`","password":"password1"}`, 204, "")
	return c
}

func TestSetup(t *testing.T) {
	ts := newTestApp(t)
	c := ts.browser()
	code := ts.app.auth.setupCode
	if len(code) != 9 || code[4] != '-' {
		t.Fatalf("setup code %q", code)
	}
	ts.want(t, c, "GET", "/api/auth", "", 200, `"setup":true`)
	ts.want(t, c, "POST", "/api/login", `{"password":"password1"}`, 409, "setup code")
	ts.want(t, c, "POST", "/api/setup", `{"code":"0000-0000","password":"password1"}`, 403, "wrong setup code")
	ts.want(t, c, "POST", "/api/setup", `{"code":"`+code+`","password":""}`, 422, "empty")
	ts.want(t, c, "POST", "/api/setup", `{"code":" `+strings.ReplaceAll(code, "-", "")+`","password":"password1"}`, 204, "")
	ts.want(t, c, "GET", "/api/auth", "", 200, `{"authenticated":true,"setup":false}`)
	ts.want(t, c, "GET", "/api/state", "", 200, `"interface":"eth0"`)
	ts.want(t, ts.browser(), "POST", "/api/setup", `{"code":"`+code+`","password":"password2"}`, 409, "set already")
}

func TestLoginLogout(t *testing.T) {
	ts := newTestApp(t)
	ts.loggedIn(t)
	c := ts.browser()
	ts.want(t, c, "POST", "/api/login", `{"password":"wrong-one"}`, 401, "wrong password")
	ts.want(t, c, "POST", "/api/login", `{"password":"password1"}`, 204, "")
	ts.want(t, c, "GET", "/api/state", "", 200, "")
	ts.want(t, c, "POST", "/api/logout", "", 204, "")
	ts.want(t, c, "GET", "/api/state", "", 401, "log in first")
	ts.want(t, c, "GET", "/api/auth", "", 200, `"authenticated":false`)
}

// Behind a proxy with https the cookie is Secure and has its own name, so that a login over http
// at the same name goes on working. Logging out ends both.
func TestLoginHTTPS(t *testing.T) {
	ts := newTestApp(t)
	ts.loggedIn(t)
	req := func(method, path, origin string, cookies ...*http.Cookie) *http.Response {
		r := httptest.NewRequest(method, path, strings.NewReader(`{"password":"password1"}`))
		r.Host = "pxechamp.home.arpa"
		r.Header.Set("Origin", origin)
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		ts.Config.Handler.ServeHTTP(w, r)
		return w.Result()
	}
	login := func(origin, name string, secure bool) *http.Cookie {
		t.Helper()
		c := req("POST", "/api/login", origin).Cookies()
		if len(c) != 1 || c[0].Name != name || c[0].Secure != secure {
			t.Fatalf("%s: cookies %v, want %s", origin, c, name)
		}
		if s := req("GET", "/api/state", origin, c[0]).StatusCode; s != 200 {
			t.Errorf("%s: %d with the cookie", origin, s)
		}
		return c[0]
	}
	sec := login("https://pxechamp.home.arpa", "__Host-pxechamp_session", true)
	plain := login("http://pxechamp.home.arpa", "pxechamp_session", false)
	if c := req("POST", "/api/logout", "https://pxechamp.home.arpa", sec, plain).Cookies(); len(c) != 2 || !c[0].Secure || c[1].Secure {
		t.Errorf("logout: cookies %v", c)
	}
	for _, c := range []*http.Cookie{sec, plain} {
		if s := req("GET", "/api/state", "", c).StatusCode; s != 401 {
			t.Errorf("%s: %d after the logout", c.Name, s)
		}
	}
}

func TestSessionRequired(t *testing.T) {
	ts := newTestApp(t)
	ts.loggedIn(t)
	c := ts.browser()
	for _, r := range [][2]string{{"GET", "/api/state"}, {"PUT", "/api/password"}, {"GET", "/api/nope"}, {"DELETE", "/api/auth"}} {
		ts.want(t, c, r[0], r[1], `{}`, 401, "log in first")
	}
	// a forged cookie is no session
	c.Jar.SetCookies(mustURL(t, ts.URL), []*http.Cookie{{Name: sessionCookie, Value: "forged"}})
	ts.want(t, c, "GET", "/api/state", "", 401, "")
}

func TestPasswordChange(t *testing.T) {
	ts := newTestApp(t)
	a := ts.loggedIn(t)
	b := ts.browser()
	ts.want(t, b, "POST", "/api/login", `{"password":"password1"}`, 204, "")
	ts.want(t, a, "PUT", "/api/password", `{"current":"nope-nope","password":"password2"}`, 403, "wrong current")
	ts.want(t, a, "PUT", "/api/password", `{"current":"password1","password":""}`, 422, "empty")
	ts.want(t, a, "PUT", "/api/password", `{"current":"password1","password":"password2"}`, 200, `"logged_out":1`)
	ts.want(t, a, "GET", "/api/state", "", 200, "") // this session stays
	ts.want(t, b, "GET", "/api/state", "", 401, "") // the other one is gone
	ts.want(t, b, "POST", "/api/login", `{"password":"password1"}`, 401, "")
	ts.want(t, b, "POST", "/api/login", `{"password":"password2"}`, 204, "")
}

func TestLoginRateLimit(t *testing.T) {
	ts := newTestApp(t)
	ts.loggedIn(t)
	c := ts.browser()
	for range maxFails {
		ts.want(t, c, "POST", "/api/login", `{"password":"wrong-one"}`, 401, "")
	}
	ts.want(t, c, "POST", "/api/login", `{"password":"password1"}`, 429, "too many")
}

func TestPasswd(t *testing.T) {
	ts := newTestApp(t)
	ts.loggedIn(t)
	data := ts.app.about.Data
	var out strings.Builder
	if err := passwd([]string{"--data", data}, strings.NewReader("password9\n"), &out); err == nil || !strings.Contains(err.Error(), "--stdin") {
		t.Errorf("no terminal: %v", err)
	}
	if err := passwd([]string{"--data", data, "--stdin"}, strings.NewReader("\n"), &out); err == nil {
		t.Error("empty password taken")
	}
	if err := passwd([]string{"--data", data, "--stdin"}, strings.NewReader("password9\n"), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "set the admin password · logged out 1 session\n") {
		t.Errorf("output %q", out.String())
	}
	c := ts.browser()
	ts.want(t, c, "POST", "/api/login", `{"password":"password9"}`, 204, "")
	if err := passwd([]string{"--help"}, nil, &out); err != errHelp || !strings.Contains(out.String(), "Usage: pxechamp passwd") {
		t.Errorf("--help: %v", err)
	}
	// a fresh data directory works too
	dir := filepath.Join(t.TempDir(), "new")
	if err := passwd([]string{"--data", dir, "--stdin"}, strings.NewReader("password9"), &out); err != nil {
		t.Fatal(err)
	}
	db, _ := openDB(filepath.Join(dir, "pxechamp.db"))
	defer db.Close()
	if h, _ := getSetting(db, "admin_hash"); !checkPassword(h, "password9") || checkPassword(h, "password8") {
		t.Errorf("hash %q", h)
	}
}

func TestSetupLockoutEnds(t *testing.T) {
	ts := newTestApp(t)
	for range maxFails {
		ts.app.auth.fails = append(ts.app.auth.fails, time.Now().Add(-2*time.Minute))
	}
	ts.want(t, ts.browser(), "POST", "/api/setup", `{"code":"`+ts.app.auth.setupCode+`","password":"x"}`, 204, "")
}

func TestLoginRateLimitParallel(t *testing.T) {
	slowPasswords(t) // so that they do overlap
	ts := newTestApp(t)
	ts.loggedIn(t)
	var tried atomic.Int32
	var wg sync.WaitGroup
	for range 3 * maxFails {
		wg.Go(func() {
			if status, _ := ts.call(t, ts.browser(), "POST", "/api/login", `{"password":"wrong"}`); status == 401 {
				tried.Add(1)
			}
		})
	}
	wg.Wait()
	if n := tried.Load(); n > maxFails {
		t.Errorf("%d passwords tried in parallel, want at most %d", n, maxFails)
	}
}

func TestDBPermissions(t *testing.T) {
	ts := newTestApp(t)
	st, _ := os.Stat(filepath.Join(ts.app.about.Data, "pxechamp.db"))
	if st.Mode().Perm() != 0o600 {
		t.Errorf("pxechamp.db is %v", st.Mode())
	}
}

// slowPasswords has a test take as long for a password as the program.
func slowPasswords(t *testing.T) {
	fast := argonMemory
	argonMemory = programMemory
	t.Cleanup(func() { argonMemory = fast })
}

func TestPasswordHash(t *testing.T) {
	slowPasswords(t)
	hash := hashPassword("password1")
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=65536,t=3,p=4$") || !checkPassword(hash, "password1") || checkPassword(hash, "password2") {
		t.Errorf("not as RFC 9106 wants it: %s", hash)
	}
}
