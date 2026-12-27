package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
)

func mustURL(t *testing.T, s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestSPA(t *testing.T) {
	fsys := fstest.MapFS{
		"index.html":             {Data: []byte("index")},
		"index.html.br":          {Data: []byte("index-br")},
		"_app/immutable/a.js":    {Data: []byte("js")},
		"_app/immutable/a.js.gz": {Data: []byte("js-gz")},
		"_app/immutable/b.js.gz": {Data: []byte("only-gz")},
		"favicon.svg":            {Data: []byte("<svg/>")},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /boot.ipxe", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "menu") })
	mux.Handle("/", spa(fsys))
	accept := "text/html,*/*;q=0.8"
	get := func(path, enc string) (int, string, http.Header) {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Accept-Encoding", enc)
		r.Header.Set("Accept", accept)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code, w.Body.String(), w.Header()
	}
	for _, c := range []struct{ path, enc, body, ctype, encoding string }{
		{"/", "", "index", "text/html", ""},
		{"/", "gzip, br", "index-br", "text/html", "br"},
		{"/settings", "br;q=0", "index", "text/html", ""},
		{"/some/deep/route", "br", "index-br", "text/html", "br"},
		{"/clients/02:fa:ce:00:00:01", "", "index", "text/html", ""},
		{"/_app/immutable/a.js", "gzip", "js-gz", "text/javascript", "gzip"},
		{"/_app/immutable/b.js", "gzip, br", "only-gz", "text/javascript", "gzip"},
		{"/_app/immutable/a.js", "br", "js", "text/javascript", ""},
		{"/favicon.svg", "br, gzip", "<svg/>", "image/svg+xml", ""},
		{"/boot.ipxe", "br", "menu", "", ""},
	} {
		code, body, h := get(c.path, c.enc)
		if code != 200 || body != c.body || !strings.HasPrefix(h.Get("Content-Type"), c.ctype) || h.Get("Content-Encoding") != c.encoding {
			t.Errorf("%s (%s): %d %q %v", c.path, c.enc, code, body, h)
		}
	}
	// missing assets are a 404, not the index (a module import would fail with a MIME error)
	for _, p := range []string{"/_app/immutable/gone.js", "/missing.png", "/_app/"} {
		if code, _, _ := get(p, ""); code != 404 {
			t.Errorf("%s: %d, want 404", p, code)
		}
	}
	accept = "*/*" // curl, cloud-init, iPXE
	if code, _, _ := get("/configs/vendor-data", ""); code != 404 {
		t.Errorf("a missing file is %d for cloud-init, want 404", code)
	}
}
