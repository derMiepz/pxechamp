package server

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wubbl0rz/pxechamp/internal/isofs"
	"github.com/wubbl0rz/pxechamp/internal/ui"
)

// partSuffix ends the name of an upload that is not complete.
const partSuffix = ".pxechamp-part"

func (app *webApp) registerISOs(api *http.ServeMux) {
	api.HandleFunc("POST /api/isos", app.auth.protect(app.handleISOLink))
	api.HandleFunc("POST /api/isos/{file}", app.auth.protect(app.handleISOUpload))
	api.HandleFunc("PUT /api/isos/{file}", app.auth.protect(app.handleISORename))
	api.HandleFunc("DELETE /api/isos/{file}", app.auth.protect(app.handleISODelete))
}

// isoFileProblem says what is wrong with the name of an upload, "" = nothing.
func isoFileProblem(name string) string {
	switch {
	case !strings.EqualFold(filepath.Ext(name), ".iso"):
		return "this is no .iso file"
	case name != filepath.Base(name) || !isISO(name) || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || r == 0x7f }) || len(name) > 200:
		return "a file can't have this name"
	}
	return ""
}

// handleISOUpload takes an ISO into DATA/custom/isos.
func (app *webApp) handleISOUpload(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if p := isoFileProblem(name); p != "" {
		problem(w, http.StatusBadRequest, p)
		return
	}
	if app.isos.loading(name) {
		problem(w, http.StatusConflict, name+" is loading already")
		return
	}
	if receive(w, r, app.isos.dir, name, "The ISO", isoWhole) {
		app.isos.uploaded(name)
		w.WriteHeader(http.StatusNoContent)
	}
}

// isoWhole checks that the ISO f, which has n bytes, has all of them.
func isoWhole(f *os.File, n int64) error {
	if total := isofs.Size(f); total > n {
		return errors.New("The ISO is not complete: it has " + ui.Bytes(n) + " of " + ui.Bytes(total))
	}
	return nil
}

// receive writes the body of the request into dir as name, else it answers and returns false. The body goes straight
// to the disk under a hidden name, and an upload that is cut off, or that check refuses, leaves nothing.
func receive(w http.ResponseWriter, r *http.Request, dir, name, what string, check func(f *os.File, n int64) error) bool {
	if r.ContentLength < 0 {
		problem(w, http.StatusLengthRequired, "the size of the file is missing")
		return false
	}
	if r.ContentLength == 0 {
		problem(w, http.StatusBadRequest, "the file is empty")
		return false
	}
	dst := filepath.Join(dir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		internal(w, err)
		return false
	}
	if _, err := os.Lstat(dst); err == nil {
		problem(w, http.StatusConflict, name+" is there already: delete it first")
		return false
	}
	need := &space{left: r.ContentLength}
	defer need.release()
	if err := need.reserve(dir, r.ContentLength); err != nil {
		problem(w, http.StatusInsufficientStorage, strings.Replace(err.Error(), "the download", what, 1))
		return false
	}
	part := filepath.Join(dir, "."+name+partSuffix)
	f, err := os.OpenFile(part, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		problem(w, http.StatusConflict, name+" is uploaded already, somewhere else")
		return false
	}
	if err != nil {
		internal(w, err)
		return false
	}
	defer os.Remove(part) // after the rename there is none
	defer f.Close()
	n, err := io.Copy(f, &uploadReader{r: r.Body, rc: http.NewResponseController(w), need: need})
	if err == nil && n != r.ContentLength {
		err = io.ErrUnexpectedEOF
	}
	if err != nil {
		problem(w, http.StatusBadRequest, "the upload broke off: "+err.Error())
		return false
	}
	if err := check(f, n); err != nil {
		problem(w, http.StatusBadRequest, err.Error())
		return false
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		internal(w, err)
		return false
	}
	if err := os.Rename(part, dst); err != nil {
		internal(w, err)
		return false
	}
	return true
}

// removeParts removes the uploads into dir that a crash cut off.
func removeParts(dir string) {
	parts, _ := filepath.Glob(filepath.Join(dir, ".*"+partSuffix))
	for _, p := range parts {
		os.Remove(p)
	}
}

// uploadReader ends an upload that gets no data for a minute.
type uploadReader struct {
	r    io.Reader
	rc   *http.ResponseController
	need *space
}

func (u *uploadReader) Read(b []byte) (int, error) {
	u.rc.SetReadDeadline(time.Now().Add(stallTimeout))
	n, err := u.r.Read(b)
	u.need.got(n)
	return n, err
}

func (app *webApp) isoOr404(w http.ResponseWriter, r *http.Request) *isoFile {
	f := app.isos.file(r.PathValue("file"))
	if f == nil {
		problem(w, http.StatusNotFound, "no ISO "+r.PathValue("file"))
	}
	return f
}

func (app *webApp) handleISORename(w http.ResponseWriter, r *http.Request) {
	f := app.isoOr404(w, r)
	var req struct {
		Name string `json:"name"`
	}
	if f == nil || !readJSON(w, r, &req) {
		return
	}
	if err := app.isos.rename(f, strings.TrimSpace(req.Name)); err != nil {
		problem(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (app *webApp) handleISODelete(w http.ResponseWriter, r *http.Request) {
	if app.isos.stop(r.PathValue("file")) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	f := app.isoOr404(w, r)
	if f == nil {
		return
	}
	if err := app.isos.remove(f); err != nil {
		internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
