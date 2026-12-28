package server

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// toolBox is a folder in DATA/custom with files that a tool gets when it starts, and its page in the web UI: those of the
// UEFI Shell (customFiles in custom.go) and of FreeDOS (freedos.go).
type toolBox struct {
	app    *webApp
	id     string // the folder, and the path in the API
	who    string // as a sentence starts with it
	limits archiveLimits
	dos    bool
	mu     sync.Mutex // guards boots, and one archive gets unpacked at a time
	boots  []*dosBoot
}

type shellFile struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Problem string `json:"problem"` // why the shell does not get it, "" = it does
	Folder  bool   `json:"folder"`
	DOS     string `json:"dos,omitempty"` // its name there, when it is another one
}

const shellFileNames = "The name can only have letters, digits and ._+-, and no spaces"

func (app *webApp) registerToolFiles(api *http.ServeMux) {
	// every machine that starts the shell loads all of it into its RAM
	app.shell = &toolBox{app: app, id: "uefi-shell", who: "The shell", limits: archiveLimits{files: 200, size: 512 << 20}}
	app.dos = &toolBox{app: app, id: "freedos", who: "DOS", limits: archiveLimits{files: 200, size: dosLimit}, dos: true}
	removeParts(app.shell.dir())
	removeParts(app.dos.dir())
	api.HandleFunc("GET /api/uefi-shell", app.auth.protect(app.shell.handleList))
	api.HandleFunc("DELETE /api/uefi-shell", app.auth.protect(app.shell.handleDeleteAll))
	api.HandleFunc("POST /api/uefi-shell/{file}", app.auth.protect(app.shell.handleUpload))
	api.HandleFunc("DELETE /api/uefi-shell/{file}", app.auth.protect(app.shell.handleDelete))
	api.HandleFunc("GET /api/uefi-shell/{file}/unpack", app.auth.protect(app.shell.handleUnpack))
	api.HandleFunc("POST /api/uefi-shell/{file}/unpack", app.auth.protect(app.shell.handleUnpack))
	api.HandleFunc("GET /api/freedos", app.auth.protect(app.dos.handleList))
	api.HandleFunc("DELETE /api/freedos", app.auth.protect(app.dos.handleDeleteAll))
	api.HandleFunc("POST /api/freedos/{file}", app.auth.protect(app.dos.handleUpload))
	api.HandleFunc("DELETE /api/freedos/{file}", app.auth.protect(app.dos.handleDelete))
	api.HandleFunc("GET /api/freedos/{file}/unpack", app.auth.protect(app.dos.handleUnpack))
	api.HandleFunc("POST /api/freedos/{file}/unpack", app.auth.protect(app.dos.handleUnpack))
}

func (b *toolBox) dir() string { return filepath.Join(b.app.about.Data, "custom", b.id) }

// inside is who within a sentence.
func (b *toolBox) inside() string { return strings.Replace(b.who, "The", "the", 1) }

// files lists the folder, without what is hidden.
func (b *toolBox) files() ([]shellFile, error) {
	list, err := os.ReadDir(b.dir())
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
			f.Problem = b.who + " does not get folders"
		case !d.Type().IsRegular():
			f.Problem = b.who + " gets only plain files, no links"
		case !validFile.MatchString(f.Name):
			f.Problem = shellFileNames
		}
		if st, err := d.Info(); err == nil && !f.Folder {
			f.Size = st.Size()
		}
		files = append(files, f)
	}
	if b.dos {
		dosFiles(files)
	}
	return files, nil
}

func (b *toolBox) handleList(w http.ResponseWriter, r *http.Request) {
	files, err := b.files()
	if err != nil {
		internal(w, err)
		return
	}
	writeJSON(w, files)
}

func (b *toolBox) handleUpload(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if !validFile.MatchString(name) || len(name) > 100 {
		problem(w, http.StatusBadRequest, shellFileNames)
		return
	}
	files, err := b.files()
	if err != nil {
		internal(w, err)
		return
	}
	for _, f := range files { // there upper and lower case are the same
		if strings.EqualFold(f.Name, name) {
			problem(w, http.StatusConflict, f.Name+" is there already: delete it first")
			return
		}
	}
	if left := b.left(name, files); r.ContentLength > left {
		problem(w, http.StatusRequestEntityTooLarge, b.tooMuch(r.ContentLength, left))
		return
	}
	if receive(w, r, b.dir(), name, "The file", func(*os.File, int64) error { return nil }) {
		b.app.upd.ev.send("images", nil)
		w.WriteHeader(http.StatusNoContent)
	}
}

// shellArchive is what unpacking an archive leads to. The tool gets no folders: all files go into one.
type shellArchive struct {
	Files   []shellArchived `json:"files"`
	Left    []string        `json:"left"` // paths in the archive that the tool can not take: the name, or an empty file
	archive iter.Seq[archived]
	limits  archiveLimits
}

type shellArchived struct {
	Name string `json:"name"`
	From string `json:"from"` // its path in the archive
	Size int64  `json:"size"`
	path string // the same as the archive has it
}

// readArchive says what comes out of an archive. A name that is there already, or twice in it, is an error.
func (b *toolBox) readArchive(f *os.File, there []shellFile) (shellArchive, error) {
	z := shellArchive{Files: []shellArchived{}, Left: []string{}, limits: b.limits}
	st, err := f.Stat()
	if err != nil {
		return z, err
	}
	if z.archive, err = readArchive(f.Name(), f, st.Size(), z.limits); err != nil {
		return z, err
	}
	old, seen := map[string]bool{}, map[string]bool{} // there upper and lower case are the same
	for _, f := range there {
		old[strings.ToLower(f.Name)] = true
	}
	var clash, twice []string
	err = eachFile(z.archive, z.limits, func(f archived) error {
		from := strings.TrimPrefix(strings.ReplaceAll(f.name, "\\", "/"), "./")
		name := strings.ReplaceAll(path.Base(from), " ", "_")
		if !validFile.MatchString(name) || len(name) > 100 || f.size == 0 {
			z.Left = append(z.Left, strings.ToValidUTF8(from, "?"))
			return nil
		}
		lower := strings.ToLower(name)
		if seen[lower] {
			twice = append(twice, name)
		} else if old[lower] {
			clash = append(clash, name)
		}
		seen[lower] = true
		z.Files = append(z.Files, shellArchived{name, from, f.size, f.name})
		return nil
	})
	switch {
	case err != nil:
		return z, err
	case len(twice) > 0:
		return z, errors.New("It has files with the same name in different folders, and " + b.inside() + " gets no folders: " + someNames(twice))
	case len(clash) > 0:
		return z, errors.New("Already there, delete first: " + someNames(clash))
	case len(z.Files) == 0:
		return z, errors.New("It has no file that " + b.inside() + " can take")
	}
	size := int64(0)
	for _, f := range z.Files {
		if !b.unpacks(f.Name) {
			size += f.Size
		}
	}
	if left := b.left("", there); size > left {
		return z, errors.New(b.tooMuch(size, left))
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
func (z shellArchive) unpack(dir string) (err error) {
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
	names := map[string]string{}
	for _, f := range z.Files {
		names[f.path] = f.Name
		need.left += f.Size
	}
	if err := need.reserve(dir, 0); err != nil {
		return errors.New(strings.Replace(err.Error(), "the download", "It", 1))
	}
	if err := unpackFiles(z.archive, z.limits, func(path string, r io.Reader) error {
		name := names[path]
		if name == "" {
			return nil // left out
		}
		f, err := os.OpenFile(part(name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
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

// handleUnpack tells what comes out of an archive (GET), and unpacks it (POST). The archive stays.
func (b *toolBox) handleUnpack(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	files, err := b.files()
	if err != nil {
		internal(w, err)
		return
	}
	name := r.PathValue("file")
	if !slices.ContainsFunc(files, func(f shellFile) bool { return f.Name == name && f.Problem == "" }) {
		problem(w, http.StatusNotFound, "no file "+name)
		return
	}
	f, err := os.Open(filepath.Join(b.dir(), name))
	if err != nil {
		internal(w, err)
		return
	}
	defer f.Close()
	z, err := b.readArchive(f, files)
	if err == nil && r.Method == http.MethodPost {
		err = z.unpack(b.dir())
	}
	if err != nil {
		problem(w, http.StatusBadRequest, err.Error())
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, z)
		return
	}
	b.app.upd.ev.send("images", nil)
	w.WriteHeader(http.StatusNoContent)
}

func (b *toolBox) handleDelete(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	files, err := b.files()
	if err != nil {
		internal(w, err)
		return
	}
	for _, f := range files {
		if f.Name == name && !f.Folder {
			if err := os.Remove(filepath.Join(b.dir(), name)); err != nil {
				internal(w, err)
				return
			}
			b.app.upd.ev.send("images", nil)
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	problem(w, http.StatusNotFound, "no file "+name)
}

// handleDeleteAll deletes all but folders and what is uploaded right now.
func (b *toolBox) handleDeleteAll(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	files, err := b.files()
	for _, f := range files {
		if !f.Folder {
			err = errors.Join(err, os.Remove(filepath.Join(b.dir(), f.Name)))
		}
	}
	b.app.upd.ev.send("images", nil)
	if err != nil {
		internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
