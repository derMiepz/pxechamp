package server

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// The files of DATA/custom/uefi-shell, which the UEFI Shell gets when it starts (customFiles in custom.go), on its page
// in the web UI.

type shellFile struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Problem string `json:"problem"` // why the shell does not get it, "" = it does
	Folder  bool   `json:"folder"`
}

const shellFileNames = "The name can only have letters, digits and ._+-, and no spaces"

func (app *webApp) registerShellFiles(api *http.ServeMux) {
	removeParts(app.shellDir())
	api.HandleFunc("GET /api/uefi-shell", app.auth.protect(app.handleShellFiles))
	api.HandleFunc("POST /api/uefi-shell/{file}", app.auth.protect(app.handleShellUpload))
	api.HandleFunc("DELETE /api/uefi-shell/{file}", app.auth.protect(app.handleShellDelete))
}

func (app *webApp) shellDir() string { return filepath.Join(app.about.Data, "custom", "uefi-shell") }

// shellFiles lists the folder, without what is hidden.
func (app *webApp) shellFiles() ([]shellFile, error) {
	list, err := os.ReadDir(app.shellDir())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	files := []shellFile{}
	for _, d := range list {
		if strings.HasPrefix(d.Name(), ".") {
			continue
		}
		f := shellFile{Name: d.Name(), Folder: d.IsDir()}
		switch {
		case d.IsDir():
			f.Problem = "The shell does not get folders"
		case !d.Type().IsRegular():
			f.Problem = "The shell gets only plain files, no links"
		case !validFile.MatchString(f.Name):
			f.Problem = shellFileNames
		}
		if st, err := d.Info(); err == nil && !f.Folder {
			f.Size = st.Size()
		}
		files = append(files, f)
	}
	return files, nil
}

func (app *webApp) handleShellFiles(w http.ResponseWriter, r *http.Request) {
	files, err := app.shellFiles()
	if err != nil {
		internal(w, err)
		return
	}
	writeJSON(w, files)
}

func (app *webApp) handleShellUpload(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if !validFile.MatchString(name) || len(name) > 100 {
		problem(w, http.StatusBadRequest, shellFileNames)
		return
	}
	files, err := app.shellFiles()
	if err != nil {
		internal(w, err)
		return
	}
	for _, f := range files { // in the shell upper and lower case are the same
		if strings.EqualFold(f.Name, name) {
			problem(w, http.StatusConflict, f.Name+" is there already: delete it first")
			return
		}
	}
	if receive(w, r, app.shellDir(), name, "The file", func(*os.File, int64) error { return nil }) {
		app.upd.ev.send("images", nil)
		w.WriteHeader(http.StatusNoContent)
	}
}

func (app *webApp) handleShellDelete(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	files, err := app.shellFiles()
	if err != nil {
		internal(w, err)
		return
	}
	for _, f := range files {
		if f.Name == name && !f.Folder {
			if err := os.Remove(filepath.Join(app.shellDir(), name)); err != nil {
				internal(w, err)
				return
			}
			app.upd.ev.send("images", nil)
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	problem(w, http.StatusNotFound, "no file "+name)
}
