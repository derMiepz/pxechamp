package server

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/wubbl0rz/pxechamp/internal/cab"
)

// The page for DATA/drivers (windrivers.go) in the web UI: what somebody drops there becomes a folder. An archive stays
// packed until they say yes.

type driverPack struct {
	Name    string       `json:"name"`    // the folder or the archive, "" = files that are in no folder
	Size    int64        `json:"size"`    // of all files
	Loads   int64        `json:"loads"`   // what of it a machine loads before the setup, with the Windows that takes the most
	Own     bool         `json:"own"`     // PXEChamp downloads it
	Archive bool         `json:"archive"` // not unpacked yet
	Found   int          `json:"found"`   // drivers in the archive
	Problem string       `json:"problem"` // of the archive
	Drivers []driverJSON `json:"drivers"`
}

type driverJSON struct {
	File     string `json:"file"` // its .inf
	Name     string `json:"name"` // of the first device
	Devices  int    `json:"devices"`
	Class    string `json:"class"`
	Provider string `json:"provider"`
	Version  string `json:"version"`
	Date     string `json:"date"`
	Windows  string `json:"windows"` // the oldest one, "" = each
	Problem  string `json:"problem"` // why Windows can not use it
}

const noINF = "It has no .inf file. An installer (.exe) does not work"

var (
	driversMu    sync.Mutex // one at a time gets unpacked: a cabinet is in memory
	driverLimits = archiveLimits{files: 10000, size: 1 << 30}
)

func (app *webApp) registerDrivers(api *http.ServeMux) {
	removeParts(app.driversDir())
	api.HandleFunc("GET /api/drivers", app.auth.protect(app.handleDrivers))
	api.HandleFunc("POST /api/drivers/{name}", app.auth.protect(app.handleDriverUpload))
	api.HandleFunc("POST /api/drivers/{name}/unpack", app.auth.protect(app.handleDriverUnpack))
	api.HandleFunc("DELETE /api/drivers/{name}", app.auth.protect(app.handleDriverDelete))
}

func (app *webApp) driversDir() string { return filepath.Join(app.about.Data, driversDir) }

// archiveName returns the name of the folder for an archive, ok = it is one.
func archiveName(name string) (folder string, ok bool) {
	ext := filepath.Ext(name)
	return strings.TrimSuffix(name, ext), strings.EqualFold(ext, ".cab") || strings.EqualFold(ext, ".zip")
}

// windowsName tells whether Windows takes s as the name of a file. None is hidden, and none leads out of its folder.
func windowsName(s string) bool {
	return s != "" && len(s) <= 200 && s == strings.ToValidUTF8(s, "") && !strings.HasPrefix(s, ".") && strings.TrimRight(s, ". ") == s &&
		!strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r == 0x7f || strings.ContainsRune(`<>:"/\|?*`, r) })
}

// driverPacks lists the folder, without what is hidden.
func (app *webApp) driverPacks() ([]driverPack, error) {
	dir := app.driversDir()
	list, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	packs, loose := []driverPack{}, false
	for _, d := range list {
		p := filepath.Join(dir, d.Name())
		_, archive := archiveName(d.Name())
		switch {
		case strings.HasPrefix(d.Name(), "."):
		case p == catalogDir(app.about.Data):
			own, _ := os.ReadDir(p)
			for _, o := range own {
				pack := readPack(filepath.Join(p, o.Name()))
				pack.Own = true
				packs = append(packs, pack)
			}
		case d.IsDir():
			packs = append(packs, readPack(p))
		case archive && d.Type().IsRegular():
			pack := driverPack{Name: d.Name(), Archive: true, Drivers: []driverJSON{}}
			if f, err := os.Open(p); err == nil {
				if st, err := f.Stat(); err == nil {
					pack.Size = st.Size()
				}
				if pack.Found, err = driversIn(f, pack.Size); err != nil {
					pack.Problem = err.Error()
				}
				f.Close()
			}
			packs = append(packs, pack)
		case isINF(d.Name()):
			loose = true
		}
	}
	if loose {
		pack := driverPack{Drivers: []driverJSON{}}
		files := folderFiles(dir)
		for _, d := range list {
			if isINF(d.Name()) {
				pack.Drivers = append(pack.Drivers, readDriver(dir, d.Name(), files))
			}
		}
		packs = append(packs, pack)
	}
	app.setLoads(packs)
	return packs, nil
}

func (app *webApp) setLoads(packs []driverPack) {
	builds := map[int]bool{}
	for _, e := range app.upd.list() {
		if e.Windows && (e.iso != nil || installed(app.about.Data, e.ID) != "") {
			builds[app.windowsBuild(e)] = true
		}
	}
	if len(builds) == 0 {
		builds[0] = true // there is none yet: the newest
	}
	var most int64
	var loads map[string]int64
	for _, build := range slices.Sorted(maps.Keys(builds)) {
		var sum int64
		by := map[string]int64{} // by the folder of the pack
		dirs, files := loadedDrivers(app.about.Data, build)
		for _, dir := range dirs {
			rel, _ := filepath.Rel(app.driversDir(), dir)
			parts := strings.Split(filepath.ToSlash(rel), "/")
			pack := parts[0]
			if pack == filepath.Base(catalogDir(app.about.Data)) && len(parts) > 1 {
				pack = "microsoft/" + parts[1]
			}
			for _, f := range files[dir] {
				if st, err := os.Stat(filepath.Join(dir, f)); err == nil {
					by[pack] += st.Size()
					sum += st.Size()
				}
			}
		}
		if loads == nil || sum > most {
			most, loads = sum, by
		}
	}
	for i := range packs {
		p := &packs[i]
		p.Loads = loads[map[bool]string{true: "microsoft/"}[p.Own]+cmp.Or(p.Name, ".")]
	}
}

func isINF(name string) bool { return strings.EqualFold(filepath.Ext(name), ".inf") }

// readPack reads the drivers in the folder dir, the usable ones first.
func readPack(dir string) driverPack {
	pack := driverPack{Name: filepath.Base(dir), Drivers: []driverJSON{}}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		if st, err := d.Info(); err == nil {
			pack.Size += st.Size()
		}
		if isINF(p) {
			rel, _ := filepath.Rel(dir, p)
			pack.Drivers = append(pack.Drivers, readDriver(dir, rel, folderFiles(filepath.Dir(p))))
		}
		return nil
	})
	slices.SortStableFunc(pack.Drivers, func(a, b driverJSON) int { return cmp.Compare(min(len(a.Problem), 1), min(len(b.Problem), 1)) })
	return pack
}

func readDriver(dir, file string, files map[string]bool) driverJSON {
	i := readINF(filepath.Dir(dir), filepath.Join(filepath.Base(dir), file)) // the folder itself can name a Windows
	d := driverJSON{File: filepath.ToSlash(file), Name: file, Devices: len(i.devices), Class: i.class, Provider: i.provider, Version: i.version, Date: i.date,
		Windows: i.windows(), Problem: i.problem(files)}
	if len(i.devices) > 0 {
		d.Name = i.devices[0]
	}
	return d
}

// folderFiles returns the names of the files in dir and below, in lower case.
func folderFiles(dir string) map[string]bool {
	files := map[string]bool{}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			files[strings.ToLower(filepath.Base(p))] = true
		}
		return nil
	})
	return files
}

// driversIn counts the drivers in an archive of the given size.
func driversIn(f *os.File, size int64) (n int, err error) {
	start := make([]byte, min(size, 4<<20)) // the list of a cabinet is there
	if _, err := f.ReadAt(start, 0); err != nil && err != io.EOF {
		return 0, err
	}
	var names []string
	switch {
	case bytes.HasPrefix(start, []byte("MSCF")):
		if size > cab.MaxSize {
			return 0, errors.New("It is a .cab larger than 256 MB: unpack it yourself and drop the folder")
		}
		if names, err = cab.Names(start); err != nil {
			return 0, errors.New("It is damaged")
		}
	case bytes.HasPrefix(start, []byte("PK")):
		if err := eachFile(readZIP(f, size), driverLimits, func(e archived) error { names = append(names, e.name); return nil }); err != nil {
			return 0, err
		}
	default:
		return 0, errors.New("It is neither a .cab nor a .zip")
	}
	for _, name := range names {
		if isINF(name) && !ofMac(name) {
			n++
		}
	}
	if n == 0 {
		return 0, errors.New(noINF)
	}
	return n, nil
}

// driverDir is a new folder with drivers, not in its place yet.
type driverDir struct {
	dir   string
	files int
}

func (d *driverDir) put(name string, r io.Reader) error {
	parts := strings.Split(strings.ReplaceAll(name, `\`, "/"), "/")
	if ofMac(name) {
		return nil
	}
	for _, p := range parts {
		if !windowsName(p) {
			return fmt.Errorf("It has a file with a name that does not work: %q", name)
		}
	}
	if d.files++; d.files > driverLimits.files {
		return fmt.Errorf("It has more than %d files", driverLimits.files)
	}
	p := filepath.Join(d.dir, filepath.Join(parts...))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("It has two files with the name %q", name)
	}
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	return errors.Join(err, f.Close())
}

// unpack puts the files of an archive into the folder.
func (d *driverDir) unpack(archive string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if _, err := driversIn(f, st.Size()); err != nil { // it can be one that nobody uploaded
		return err
	}
	start := make([]byte, 2)
	if _, err := f.ReadAt(start, 0); err != nil {
		return err
	}
	if string(start) == "PK" {
		return unpackFiles(readZIP(f, st.Size()), driverLimits, d.put)
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	files, err := cab.Files(b)
	if err != nil {
		return fmt.Errorf("It can not be unpacked: %w", err)
	}
	for _, e := range files {
		if err := d.put(e.Name, bytes.NewReader(e.Data)); err != nil {
			return err
		}
	}
	return nil
}

// addDrivers makes the folder name of what fill puts in there, all of it or nothing.
func (app *webApp) addDrivers(name string, need int64, fill func(*driverDir) error) error {
	driversMu.Lock()
	defer driversMu.Unlock()
	dst := filepath.Join(app.driversDir(), name)
	if _, err := os.Lstat(dst); err == nil {
		return errors.New(name + " is there already: delete it first")
	}
	d := &driverDir{dir: filepath.Join(app.about.Data, "tmp", "."+driversDir)}
	os.RemoveAll(d.dir)
	defer os.RemoveAll(d.dir)
	if err := errors.Join(os.MkdirAll(d.dir, 0o755), os.MkdirAll(app.driversDir(), 0o755)); err != nil {
		return err
	}
	room := &space{left: need}
	defer room.release()
	if err := room.reserve(d.dir, need); err != nil {
		return errors.New(strings.Replace(err.Error(), "the download", "It", 1))
	}
	if err := fill(d); err != nil {
		return err
	}
	if !hasINF(d.dir) {
		return errors.New(noINF)
	}
	return moveTree(d.dir, dst)
}

func (app *webApp) handleDrivers(w http.ResponseWriter, r *http.Request) {
	packs, err := app.driverPacks()
	if err != nil {
		internal(w, err)
		return
	}
	writeJSON(w, packs)
}

// handleDriverUpload takes a .cab or .zip as the body, or the files of a folder as a multipart form: the name of a field is
// the path of the file in the folder, escaped as in a URL.
func (app *webApp) handleDriverUpload(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	folder, archive := archiveName(name)
	form := strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data")
	if form {
		folder = name
	}
	if !windowsName(folder) || strings.EqualFold(folder, filepath.Base(catalogDir(""))) {
		problem(w, http.StatusBadRequest, "The name does not work, give it another one")
		return
	}
	if !form && !archive {
		problem(w, http.StatusBadRequest, "Only .cab, .zip or a folder with an .inf file. An installer (.exe) does not work")
		return
	}
	list, err := os.ReadDir(app.driversDir())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		internal(w, err)
		return
	}
	for _, d := range list { // for Windows upper and lower case are the same
		there := d.Name()
		if f, ok := archiveName(there); ok && !d.IsDir() {
			there = f
		}
		if strings.EqualFold(there, folder) {
			problem(w, http.StatusConflict, d.Name()+" is there already: delete it first")
			return
		}
	}
	if form {
		if r.ContentLength < 0 || r.ContentLength > driverLimits.size {
			problem(w, http.StatusBadRequest, driverLimits.tooLarge().Error())
			return
		}
		err := app.addDrivers(folder, r.ContentLength, func(d *driverDir) error {
			r.Body = io.NopCloser(&uploadReader{r: r.Body, rc: http.NewResponseController(w), need: &space{}})
			parts, err := r.MultipartReader()
			if err != nil {
				return err
			}
			for {
				part, err := parts.NextPart()
				if err == io.EOF {
					return nil
				}
				if err != nil {
					return fmt.Errorf("The upload broke off: %w", err)
				}
				file, err := url.PathUnescape(part.FormName())
				if err != nil {
					return err
				}
				if err := d.put(file, part); err != nil {
					return err
				}
			}
		})
		if err != nil {
			problem(w, http.StatusBadRequest, err.Error())
			return
		}
	} else if !receive(w, r, app.driversDir(), name, "The file", func(f *os.File, n int64) error { _, err := driversIn(f, n); return err }) {
		return
	}
	app.upd.ev.send("images", nil)
	w.WriteHeader(http.StatusNoContent)
}

func (app *webApp) driverOr404(w http.ResponseWriter, r *http.Request) *driverPack {
	packs, err := app.driverPacks()
	if err != nil {
		internal(w, err)
		return nil
	}
	for _, p := range packs {
		if p.Name == r.PathValue("name") && !p.Own {
			return &p
		}
	}
	problem(w, http.StatusNotFound, "no driver "+r.PathValue("name"))
	return nil
}

func (app *webApp) handleDriverUnpack(w http.ResponseWriter, r *http.Request) {
	p := app.driverOr404(w, r)
	if p == nil {
		return
	}
	folder, _ := archiveName(p.Name)
	archive := filepath.Join(app.driversDir(), p.Name)
	if !p.Archive {
		problem(w, http.StatusBadRequest, "It is unpacked already")
		return
	}
	if err := app.addDrivers(folder, p.Size, func(d *driverDir) error { return d.unpack(archive) }); err != nil {
		problem(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := os.Remove(archive); err != nil {
		internal(w, err)
		return
	}
	app.upd.ev.send("images", nil)
	w.WriteHeader(http.StatusNoContent)
}

func (app *webApp) handleDriverDelete(w http.ResponseWriter, r *http.Request) {
	p := app.driverOr404(w, r)
	if p == nil {
		return
	}
	if err := os.RemoveAll(filepath.Join(app.driversDir(), p.Name)); err != nil {
		internal(w, err)
		return
	}
	app.upd.ev.send("images", nil)
	w.WriteHeader(http.StatusNoContent)
}
