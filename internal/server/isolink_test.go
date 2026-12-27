package server

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(b)
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// The server loads an ISO by its link, and nobody sees the link again.
func TestISOLink(t *testing.T) {
	var log safeBuffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(old)
	defer func(p time.Duration) { resumePause = p }(resumePause)
	resumePause = time.Millisecond

	iso := append(liveISO(t), make([]byte, 200_000)...)
	html := []byte("<!doctype html><title>Log in</title>")
	asked := map[string]int{}
	var mu sync.Mutex
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked[r.URL.Path]++
		first := asked[r.URL.Path] == 1
		mu.Unlock()
		if r.URL.Query().Get("token") != "SECRET" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		send := func(name string, b []byte) {
			if name != "" {
				w.Header().Set("Content-Disposition", "attachment; filename="+name)
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			http.ServeContent(w, r, "", time.Unix(1_800_000_000, 0), bytes.NewReader(b))
		}
		switch r.URL.Path {
		case "/get": // breaks off once
			if first {
				w = &cutWriter{w, 150_000}
			}
			send("VMware-VMvisor 8.0U3e.x86_64.iso", iso)
		case "/runs-out.iso":
			if !first {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w = &cutWriter{w, 150_000}
			send("", iso)
		case "/slow.iso":
			w.Header().Set("Content-Length", "1000000")
			w.Write(iso[:150_000])
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		case "/mirror":
			http.Redirect(w, r, "/found.iso?token=SECRET", http.StatusFound)
		case "/found.iso":
			w.Write(iso) // its size is not known
		case "/broken":
			w.Header().Set("Location", "http://x y/%zz?token=SECRET")
			w.WriteHeader(http.StatusFound)
		case "/huge.iso":
			w.Header().Set("Content-Length", "1000000000000000000")
			w.Write(iso)
		case "/page":
			w.Write(html)
		case "/page.iso":
			send("", html)
		case "/text":
			send("notes.txt", iso)
		case "/up":
			send(`"../up.iso"`, iso)
		case "/zeros.iso":
			send("", make([]byte, 100_000))
		case "/half.iso":
			send("", iso[:40_000])
		default:
			http.NotFound(w, r)
		}
	}))
	defer s.Close()

	ts := newTestApp(t)
	c := ts.loggedIn(t)
	go ts.app.isos.run()
	link := func(path string) string { return `{"url":" ` + s.URL + path + `?token=SECRET "}` }
	if code, _ := ts.call(t, http.DefaultClient, "POST", "/api/isos", link("/get")); code != 401 {
		t.Fatalf("without login: %d", code)
	}
	for path, want := range map[string]string{
		"/page": "This is a web page, not an ISO. Copy the link", "/page.iso": "This is a web page", "/text": "no .iso file", "/up": "can't have this name",
		"/zeros.iso": "This is no ISO", "/half.iso": "The ISO is not complete", "/none.iso": "404 Not Found", "/huge.iso": "are free", "/broken": "broken address",
	} {
		_, body := ts.call(t, c, "POST", "/api/isos", link(path))
		if !strings.Contains(body, want) || strings.Contains(body, "SECRET") {
			t.Errorf("%s: %s, want %q", path, body, want)
		}
	}
	ts.want(t, c, "POST", "/api/isos", `{"url":"`+s.URL+`/get?token=OLD-SECRET"}`, 400, "The link has run out. Get a new one.")
	ts.want(t, c, "POST", "/api/isos", `{"url":"ftp://x/SECRET.iso"}`, 400, "This is no link")
	ts.want(t, c, "POST", "/api/isos", `{"url":"http://127.0.0.1:1/x.iso?token=SECRET"}`, 400, "127.0.0.1:1: ")

	ts.want(t, c, "POST", "/api/isos", link("/get"), 200, `"file":"VMware-VMvisor 8.0U3e.x86_64.iso"`)
	ts.waitState(t, c, `"iso":"VMware-VMvisor 8.0U3e.x86_64.iso"`)
	if b, err := os.ReadFile(filepath.Join(ts.app.isos.dir, "VMware-VMvisor 8.0U3e.x86_64.iso")); !bytes.Equal(b, iso) {
		t.Errorf("another file: %d bytes, %v", len(b), err)
	}
	ts.want(t, c, "POST", "/api/isos", link("/get"), 400, "delete it first")
	ts.want(t, c, "POST", "/api/isos", link("/mirror"), 200, `"file":"found.iso"`)
	ts.waitState(t, c, `"iso":"found.iso"`)

	// it ends after it has begun: the list says why, until somebody removes that or tries again
	ts.want(t, c, "POST", "/api/isos", link("/runs-out.iso"), 200, "runs-out.iso")
	ts.waitState(t, c, `"state":"failed","text":"The link has run out. Get a new one."`)
	ts.want(t, c, "DELETE", "/api/isos/runs-out.iso", "", 204, "")

	ts.want(t, c, "POST", "/api/isos", link("/slow.iso"), 200, "slow.iso")
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"total":1000000,"state":"loading","text":"from 127.0.0.1:`)
	ts.want(t, c, "POST", "/api/isos", link("/slow.iso"), 400, "is loading already")
	ts.want(t, c, "POST", "/api/isos/slow.iso", "x", 409, "is loading already")
	ts.want(t, c, "DELETE", "/api/isos/slow.iso", "", 204, "")
	_, body := ts.call(t, c, "GET", "/api/v1/images", "")
	if strings.Contains(body, "slow.iso") || strings.Contains(body, "runs-out.iso") || strings.Contains(body, "SECRET") {
		t.Error("still in the list: ", body)
	}
	for i := 0; ; i++ {
		files, _ := os.ReadDir(ts.app.isos.dir)
		if len(files) == 2 {
			break
		}
		if i == 100 {
			t.Fatalf("left: %v", files)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if text := log.String(); strings.Contains(text, "SECRET") || !strings.Contains(text, "download broke off") {
		t.Errorf("the log:\n%s", text)
	}
}
