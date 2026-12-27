package server

import (
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
)

// webFS is the SvelteKit build; only a .gitkeep when the web UI was not built (go test).
var webFS fs.FS

// spa serves the web UI and falls back to index.html for page routes. The build has a .br and
// .gz of most files (precompress): sent instead when the browser accepts them.
func spa(fsys fs.FS) http.Handler {
	files := http.FileServerFS(fsys)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		_, err := fs.Stat(fsys, name)
		if err != nil && acceptsEncoding(r, "gzip") { // a big script may be there only as .gz
			_, err = fs.Stat(fsys, name+".gz")
		}
		if err != nil {
			// a missing asset is a 404: index.html instead makes a module import fail with a MIME error;
			// so is a missing file for what is no browser (cloud-init would read the page as its config)
			if strings.HasPrefix(r.URL.Path, "/_app/") || path.Ext(r.URL.Path) != "" || !strings.Contains(r.Header.Get("Accept"), "text/html") {
				http.NotFound(w, r)
				return
			}
			r.URL.Path, name = "/", ""
		}
		if name == "" || strings.HasSuffix(name, "/") {
			name += "index.html"
		}
		w.Header().Add("Vary", "Accept-Encoding")
		for _, c := range []struct{ enc, ext string }{{"br", ".br"}, {"gzip", ".gz"}} {
			if !acceptsEncoding(r, c.enc) {
				continue
			}
			if _, err := fs.Stat(fsys, name+c.ext); err != nil {
				continue
			}
			ctype := mime.TypeByExtension(path.Ext(name))
			if ctype == "" {
				ctype = "application/octet-stream"
			}
			w.Header().Set("Content-Type", ctype) // the original's type, not the .br's
			w.Header().Set("Content-Encoding", c.enc)
			http.ServeFileFS(w, r, fsys, name+c.ext)
			return
		}
		files.ServeHTTP(w, r)
	})
}

// acceptsEncoding: is enc in the request's Accept-Encoding (and not with q=0)?
func acceptsEncoding(r *http.Request, enc string) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		token, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.EqualFold(strings.TrimSpace(token), enc) {
			q := strings.ReplaceAll(params, " ", "")
			return q != "q=0" && q != "q=0.0" && q != "q=0.00" && q != "q=0.000"
		}
	}
	return false
}
