package server

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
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
	api.HandleFunc("GET /api/uefi-shell/{file}/unpack", app.auth.protect(app.handleShellUnpack))
	api.HandleFunc("POST /api/uefi-shell/{file}/unpack", app.auth.protect(app.handleShellUnpack))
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

// Every machine that starts the shell loads all of it into its RAM.
var shellLimits = zipLimits{files: 200, size: 512 << 20}

// shellZIP is what unpacking a ZIP leads to. The shell gets no folders: all files go into one.
type shellZIP struct {
	Files []shellZIPFile `json:"files"`
	Left  []string       `json:"left"` // paths in the ZIP that the shell can not take: the name, or an empty file
}

type shellZIPFile struct {
	Name string `json:"name"`
	From string `json:"from"` // its path in the ZIP
	Size int64  `json:"size"`
	file *zip.File
}

// readShellZIP says what comes out of a ZIP. A name that is there already, or twice in the ZIP, is an error.
func readShellZIP(f *os.File, there []shellFile) (shellZIP, error) {
	z := shellZIP{Files: []shellZIPFile{}, Left: []string{}}
	st, err := f.Stat()
	if err != nil {
		return z, err
	}
	files, err := zipFiles(f, st.Size(), shellLimits)
	if err != nil {
		return z, err
	}
	old, seen := map[string]bool{}, map[string]bool{} // in the shell upper and lower case are the same
	for _, f := range there {
		old[strings.ToLower(f.Name)] = true
	}
	var clash, twice []string
	for _, f := range files {
		from := strings.ReplaceAll(f.Name, "\\", "/")
		name := strings.ReplaceAll(path.Base(from), " ", "_")
		if !validFile.MatchString(name) || len(name) > 100 || f.UncompressedSize64 == 0 {
			z.Left = append(z.Left, strings.ToValidUTF8(from, "?"))
			continue
		}
		lower := strings.ToLower(name)
		if seen[lower] {
			twice = append(twice, name)
		} else if old[lower] {
			clash = append(clash, name)
		}
		seen[lower] = true
		z.Files = append(z.Files, shellZIPFile{name, from, int64(f.UncompressedSize64), f})
	}
	switch {
	case len(twice) > 0:
		return z, errors.New("It has files with the same name in different folders, and the shell gets no folders: " + someNames(twice))
	case len(clash) > 0:
		return z, errors.New("Already there, delete first: " + someNames(clash))
	case len(z.Files) == 0:
		return z, errors.New("It has no file that the shell can take")
	}
	return z, nil
}

func someNames(names []string) string {
	if n := len(names) - 5; n > 0 {
		return strings.Join(names[:5], ", ") + fmt.Sprintf(" and %d more", n)
	}
	return strings.Join(names, ", ")
}

// unpack puts the files into dir, all of them or none.
func (z shellZIP) unpack(dir string) (err error) {
	var made []string
	defer func() {
		if err != nil {
			for _, name := range made {
				os.Remove(name)
			}
		}
	}()
	need := &space{}
	defer need.release()
	part := func(name string) string { return filepath.Join(dir, "."+name+partSuffix) }
	names, files := map[*zip.File]string{}, []*zip.File{}
	for _, f := range z.Files {
		names[f.file], files = f.Name, append(files, f.file)
		need.left += f.Size
	}
	if err := need.reserve(dir, 0); err != nil {
		return errors.New(strings.Replace(err.Error(), "the download", "It", 1))
	}
	if err := unzip(files, shellLimits, func(e *zip.File, r io.Reader) error {
		f, err := os.OpenFile(part(names[e]), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return err // there already: somebody uploads it right now
		}
		made = append(made, f.Name())
		_, err = io.Copy(f, r)
		return errors.Join(err, f.Close())
	}); err != nil {
		return err
	}
	if err := syncFS(dir); err != nil {
		return err
	}
	for _, f := range z.Files {
		if err := os.Rename(part(f.Name), filepath.Join(dir, f.Name)); err != nil {
			return err
		}
		made = append(made, filepath.Join(dir, f.Name))
	}
	return nil
}

// handleShellUnpack tells what comes out of a ZIP (GET), and unpacks it (POST). The ZIP stays.
func (app *webApp) handleShellUnpack(w http.ResponseWriter, r *http.Request) {
	app.shellMu.Lock()
	defer app.shellMu.Unlock()
	files, err := app.shellFiles()
	if err != nil {
		internal(w, err)
		return
	}
	name := r.PathValue("file")
	if !slices.ContainsFunc(files, func(f shellFile) bool { return f.Name == name && f.Problem == "" }) {
		problem(w, http.StatusNotFound, "no file "+name)
		return
	}
	f, err := os.Open(filepath.Join(app.shellDir(), name))
	if err != nil {
		internal(w, err)
		return
	}
	defer f.Close()
	z, err := readShellZIP(f, files)
	if err == nil && r.Method == http.MethodPost {
		err = z.unpack(app.shellDir())
	}
	if err != nil {
		problem(w, http.StatusBadRequest, err.Error())
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, z)
		return
	}
	app.upd.ev.send("images", nil)
	w.WriteHeader(http.StatusNoContent)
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
