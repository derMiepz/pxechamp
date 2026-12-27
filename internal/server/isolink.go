package server

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/wubbl0rz/pxechamp/internal/isofs"
)

// isoLoad is an ISO that PXEChamp loads by a link. Whoever has the link can often load the file, too: so the
// list, the log and errors show only its host and the name of the file.
type isoLoad struct {
	host        string
	done, total int64
	problem     string // why it has ended, "" = it runs
	cancel      context.CancelFunc
}

// handleISOLink starts to load an ISO. It answers when the first bytes are there and are of an ISO.
func (app *webApp) handleISOLink(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	link, err := url.Parse(strings.TrimSpace(req.URL))
	if err != nil || link.Scheme != "https" && link.Scheme != "http" || link.Host == "" {
		problem(w, http.StatusBadRequest, "This is no link. It starts with https:// or http://")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	started, failed := make(chan string, 1), make(chan string, 1)
	go func() {
		defer cancel()
		if err := app.isos.load(ctx, cancel, link, started); err != nil {
			failed <- linkProblem(err)
		}
	}()
	select {
	case name := <-started:
		writeJSON(w, map[string]string{"file": name})
	case text := <-failed:
		problem(w, http.StatusBadRequest, text)
	case <-r.Context().Done():
		cancel()
	}
}

// load loads the ISO at link into the folder. started gets its name.
func (s *isos) load(ctx context.Context, cancel context.CancelFunc, link *url.URL, started chan<- string) (err error) {
	l := &isoLoad{host: link.Host, cancel: cancel}
	name, running := "", false
	defer func() {
		if err == nil {
			return
		}
		s.mu.Lock()
		if s.loads[name] == l { // not stopped
			slog.Warn("iso", "file", name, "from", l.host, "err", linkProblem(err))
			if l.problem = linkProblem(err); !running {
				delete(s.loads, name)
			}
		}
		s.mu.Unlock()
		s.upd.ev.send("images", nil)
	}()
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, ".*"+partSuffix)
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // after the rename there is none
	defer f.Close()
	if err := f.Chmod(0o644); err != nil {
		return err
	}
	need := &space{}
	defer need.release()
	t := &transfer{url: link.String(), shown: link.Host, once: true, out: f, need: need, report: func(done, total int64) {
		s.mu.Lock()
		l.done, l.total = done, total
		s.mu.Unlock()
		s.upd.ev.send("progress", map[string]any{"id": isoID(name), "phase": "downloading", "done": done, "total": max(total, 0)})
	}}
	t.begin = func(resp *http.Response) error {
		if name != "" { // it starts again at 0
			return nil
		}
		file := linkFile(resp, link)
		if p := isoFileProblem(file); p != "" {
			return refused{errors.New(p)}
		}
		if _, err := os.Lstat(filepath.Join(s.dir, file)); err == nil {
			return refused{errors.New(file + " is there already: delete it first")}
		}
		if s.loading(file) {
			return refused{errors.New(file + " is loading already")}
		}
		s.mu.Lock()
		name, s.loads[file] = file, l
		s.mu.Unlock()
		t.shown += "/…/" + file
		return nil
	}
	t.look = func() error {
		if err := isoStart(f); err != nil {
			return err
		}
		if t.total < 0 { // the server does not say it
			if err := need.reserve(s.dir, isofs.Size(f)-t.done); err != nil {
				return err
			}
		}
		running = true
		started <- name
		s.upd.ev.send("images", nil)
		return nil
	}
	if err := t.run(ctx); err != nil {
		return err
	}
	if err := isoStart(f); err != nil { // shorter than lookSize, or another file after a break
		return refused{err}
	}
	if err := isoWhole(f, t.done); err != nil {
		return refused{err}
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return err
	}
	dst := filepath.Join(s.dir, name)
	if _, err := os.Lstat(dst); err == nil { // copied there meanwhile
		return refused{errors.New(name + " is there already")}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := os.Rename(f.Name(), dst); err != nil {
		return err
	}
	s.uploaded(name)
	if !running {
		started <- name
	}
	return nil
}

func (s *isos) loading(file string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.loads[file]
	return l != nil && l.problem == ""
}

// stop ends the load of file, or forgets one that has failed.
func (s *isos) stop(file string) bool {
	s.mu.Lock()
	l := s.loads[file]
	delete(s.loads, file)
	s.mu.Unlock()
	if l == nil {
		return false
	}
	l.cancel()
	s.upd.ev.send("images", nil)
	return true
}

// isoStart checks the first bytes of a file.
func isoStart(f *os.File) error {
	b := make([]byte, 16*isoSector+6)
	n, _ := f.ReadAt(b, 0)
	switch id := string(b[16*isoSector+1:]); {
	case id == "CD001" || id == "BEA01": // ISO 9660, UDF
		return nil
	case strings.HasPrefix(http.DetectContentType(b[:n]), "text/html"):
		return errWebPage
	}
	return errors.New("This is no ISO.")
}

var bareFilename = regexp.MustCompile(`(?i)\bfilename="?([^";]+)`)

// linkFile returns the name of the file: as the server says it, else that in the address.
func linkFile(resp *http.Response, link *url.URL) string {
	says := resp.Header.Get("Content-Disposition")
	if _, p, _ := mime.ParseMediaType(says); p["filename"] != "" {
		return p["filename"]
	}
	if m := bareFilename.FindStringSubmatch(says); m != nil { // with spaces, but no quotes
		return strings.TrimSpace(m[1])
	}
	if name := path.Base(resp.Request.URL.Path); isISO(name) {
		return name
	}
	return path.Base(link.Path)
}

// linkProblem says why a link did not work.
func linkProblem(err error) string {
	var no refused
	var status badStatus
	var disk *fs.PathError
	errors.As(err, &status)
	switch {
	case errors.Is(err, errWebPage):
		return "This is a web page, not an ISO. Copy the link of the download itself."
	case status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusGone:
		return "The link has run out. Get a new one."
	case errors.As(err, &no):
		return no.Error()
	case errors.As(err, &disk):
		return disk.Err.Error()
	}
	return strings.TrimPrefix(err.Error(), "GET ")
}
