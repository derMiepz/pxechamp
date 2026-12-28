package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wubbl0rz/pxechamp/internal/isofs"
)

// isos keeps the entries of the ISOs in DATA/custom/isos in step with the files there: copied in by hand or
// uploaded in the web UI (isoupload.go), or loaded by a link (isolink.go).
type isos struct {
	dir string
	db  *sql.DB
	upd *updater

	scanning sync.Mutex // one scan at a time
	unread   bool       // the last scan could not read the folder
	mu       sync.Mutex // guards files, whole and loads
	files    map[string]*isoFile
	whole    map[string]bool // uploads: complete, there is nothing to wait for
	loads    map[string]*isoLoad
	wake     chan struct{} // look now, not in a second
}

// isoFile is an ISO in the folder. It is replaced and not changed when its file changes.
type isoFile struct {
	Name  string // of the file
	ID    string // of its entry
	size  int64
	mtime int64
	total int64     // its size when it is complete, 0 = it does not say
	since time.Time // that it has this size and time
	info  *isoInfo  // nil: it is copied, or nobody has looked into it yet
	open  func() (fs.FS, error)
}

// An ISO is looked into when it has its full size and has not changed for isoQuiet. One that does not say
// its size gets isoQuietUnknown: its start may not be there yet.
var (
	isoQuiet        = 3 * time.Second
	isoQuietUnknown = 10 * time.Second
)

func newISOs(db *sql.DB, data string, upd *updater) *isos {
	s := &isos{dir: filepath.Join(data, "custom", "isos"), db: db, upd: upd, files: map[string]*isoFile{}, whole: map[string]bool{}, loads: map[string]*isoLoad{}, wake: make(chan struct{}, 1)}
	if err := os.MkdirAll(s.dir, 0o755); err != nil { // there to copy into
		slog.Error("iso", "err", err)
	}
	removeParts(s.dir)
	s.scan(false)
	return s
}

// run reads the folder every second. The kernel has it and the facts of its files in memory, and only a
// file that has changed is opened: the disk of a Raspberry Pi can sleep.
func (s *isos) run() {
	for tick := time.Tick(time.Second); ; {
		s.scan(true)
		select {
		case <-tick:
		case <-s.wake:
		}
	}
}

// unsure tells that the ISO with this ID may be there: nobody has looked into it yet, or the folder can not be read.
func (s *isos) unsure(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range s.files {
		if f.ID == id && f.info == nil {
			return true
		}
	}
	return s.unread
}

// uploaded makes a new file known at once.
func (s *isos) uploaded(name string) {
	s.mu.Lock()
	s.whole[name] = true
	s.mu.Unlock()
	s.scan(false)
	s.mu.Lock()
	delete(s.loads, name) // not before: the list always has it
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// isISO: a name of an ISO that is not one of a program that is still copying it, like .x.iso.Ab3d of rsync.
func isISO(name string) bool {
	return !strings.HasPrefix(name, ".") && strings.EqualFold(filepath.Ext(name), ".iso")
}

// scan compares the folder with what is known. look: also look into new files, which takes seconds
// for each; else only those are added that were looked at before.
func (s *isos) scan(look bool) {
	s.scanning.Lock()
	defer s.scanning.Unlock()
	list, err := os.ReadDir(s.dir)
	s.unread = err != nil && !errors.Is(err, fs.ErrNotExist)
	if s.unread {
		return // a disk that is gone for now: the entries stay
	}
	there := map[string]bool{}
	for _, d := range list {
		name := d.Name()
		if !isISO(name) {
			continue
		}
		path := filepath.Join(s.dir, name)
		st, err := os.Stat(path) // through a link
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		there[name] = true
		s.mu.Lock()
		old, whole := s.files[name], s.whole[name]
		s.mu.Unlock()
		f, isNew := old, false
		if old == nil || !old.is(st) {
			isNew = true
			f = &isoFile{Name: name, ID: isoID(name), size: st.Size(), mtime: st.ModTime().UnixNano(), since: time.Now()}
			f.open = sync.OnceValues(func() (fs.FS, error) { return f.medium(path) })
			if r, err := os.Open(path); err == nil {
				f.total = isofs.Size(r)
				r.Close()
			}
		}
		if f.info != nil {
			continue
		}
		quiet := time.Since(f.since)
		ready := whole || f.complete() && quiet >= isoQuiet || f.total == 0 && quiet >= isoQuietUnknown
		var info *isoInfo
		if isNew && f.complete() {
			info = s.known(f)
		}
		if info == nil && look && ready {
			if info = s.look(f); info != nil {
				if st, err := os.Stat(path); err != nil || !f.is(st) {
					info = nil // changed while we looked: once more
				}
			}
		}
		if info != nil {
			c := *f
			c.info, f, isNew = info, &c, true
			s.mu.Lock()
			delete(s.whole, name)
			s.mu.Unlock()
		}
		if isNew {
			s.put(f, old)
		}
	}
	s.mu.Lock()
	var gone []*isoFile
	for name, f := range s.files {
		if !there[name] {
			gone = append(gone, f)
			delete(s.files, name)
		}
	}
	s.mu.Unlock()
	for _, f := range gone {
		os.Remove(ramFile(filepath.Join(s.dir, f.Name)))
		slog.Info("iso", "file", f.Name, "is", "gone")
		s.upd.take(f.ID) // its row stays: the settings are back when the file is
	}
}

func (f *isoFile) is(st fs.FileInfo) bool {
	return f.size == st.Size() && f.mtime == st.ModTime().UnixNano()
}

func (f *isoFile) complete() bool { return f.total > 0 && f.size >= f.total }

// stamp is a part of the URL of its files: a machine that has the kernel of an ISO gets nothing more when
// another one takes its place, instead of files that do not belong together.
func (f *isoFile) stamp() string {
	return fmt.Sprintf("%08x", crc32.ChecksumIEEE(fmt.Appendf(nil, "%d %d", f.size, f.mtime)))
}

// known returns what an earlier look by this version of PXEChamp has found.
func (s *isos) known(f *isoFile) *isoInfo {
	var text string
	info := &isoInfo{}
	if s.db.QueryRow(`SELECT info FROM isos WHERE file = ? AND size = ? AND mtime = ? AND build = ?`, f.Name, f.size, f.mtime, isoBuild()).Scan(&text) != nil ||
		json.Unmarshal([]byte(text), info) != nil {
		return nil
	}
	if _, err := os.Stat(ramFile(filepath.Join(s.dir, f.Name))); info.FreeBSD && info.starts() && err != nil {
		return nil // somebody has deleted it
	}
	return info
}

// isoBuild says which rules have looked at an ISO.
func isoBuild() string { return version() + " " + commit }

func (s *isos) look(f *isoFile) *isoInfo {
	r, err := os.Open(filepath.Join(s.dir, f.Name))
	if err != nil {
		slog.Error("iso", "file", f.Name, "err", err)
		return nil
	}
	defer r.Close()
	start := time.Now()
	info := inspectISO(r, f.Name)
	os.Remove(ramFile(r.Name())) // of the ISO that had this name before
	if info.FreeBSD {
		info.toRAM(r.Name(), f.size)
	}
	slog.Info("iso", "file", f.Name, "name", info.Name, "rule", info.Rule, "says", info.verdict(), "took", time.Since(start).Round(time.Millisecond))
	b, _ := json.Marshal(info)
	if _, err := s.db.Exec(`INSERT OR REPLACE INTO isos (file, size, mtime, build, info) VALUES (?, ?, ?, ?, ?)`, f.Name, f.size, f.mtime, isoBuild(), string(b)); err != nil {
		slog.Error("iso", "file", f.Name, "err", err)
	}
	return &info
}

// put makes f known, and its entry when it can start: that first, so that an ISO that is ok is in the menu.
func (s *isos) put(f, old *isoFile) {
	starts := f.info != nil && f.info.starts()
	if starts {
		if err := s.upd.add(s.entry(f)); err != nil {
			slog.Error("iso", "file", f.Name, "err", err)
		}
		if f.info.Windows != nil {
			s.upd.isoDrivers(true)
		}
	}
	s.mu.Lock()
	s.files[f.Name] = f
	s.mu.Unlock()
	if !starts && old != nil && old.info != nil {
		s.upd.take(f.ID)
	}
	s.upd.ev.send("images", nil)
}

// entry is the entry of an ISO that can start.
func (s *isos) entry(f *isoFile) *Entry {
	e := &Entry{ID: f.ID, Name: f.info.Name, Category: "install", Tags: []string{"linux"}, Arch: f.info.Arch, Boot: f.info.Boot, Shim: f.info.Shim,
		Screen: "yes", iso: f, shared: mustSub(embeddedFiles, "entries")}
	if f.info.Hidden {
		e.Screen = "no"
	}
	if f.info.CD != nil {
		e.Category, e.Tags, e.Screen, e.Script = "tools", nil, "no", f.info.CD.script()
	}
	if f.info.FreeBSD { // console: see entries/freebsd
		e.Tags, e.Screen, e.Script = []string{"bsd"}, "no", "console ||\nsanboot {{.URL}}/"+isoImage+" || goto failed\n"
	}
	if f.info.ESXi {
		e.Category, e.Tags, e.Screen, e.Script = "install", []string{"server"}, "no", esxiScript(f.info.CD)
	}
	if f.info.Windows != nil {
		e.Tags, e.Boot, e.Windows, e.SecureBoot, e.Screen = []string{"windows", map[bool]string{true: "server", false: "desktop"}[f.info.Server]}, windowsBoot, true, true, "graphical"
	}
	if same, err := builtInEntry(f.info.Same); err == nil {
		e.Category, e.Tags = same.Category, same.Tags
	}
	if states, err := loadStates(s.db); err == nil && states[f.ID].Name != "" {
		e.Name = states[f.ID].Name
	}
	return e
}

func (s *isos) file(name string) *isoFile {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.files[name]
}

// rename gives the entry of an ISO another name, "" = its own again.
func (s *isos) rename(f *isoFile, name string) error {
	if f.info == nil || !f.info.starts() {
		return errors.New("only an ISO in the boot menu has a name")
	}
	if name != "" && !validOptionName.MatchString(name) || len(name) > 60 {
		return errors.New("a name has letters, digits, spaces and .,()+- and at most 60 characters")
	}
	if _, err := s.db.Exec(`UPDATE entries SET name = NULLIF(?, '') WHERE id = ?`, name, f.ID); err != nil {
		return err
	}
	if err := s.upd.add(s.entry(f)); err != nil {
		return err
	}
	s.upd.ev.send("images", nil)
	return nil
}

// remove deletes the file of an ISO and all that is known of it.
func (s *isos) remove(f *isoFile) error {
	s.scanning.Lock() // else a scan brings it back
	defer s.scanning.Unlock()
	if err := os.Remove(filepath.Join(s.dir, f.Name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	os.Remove(ramFile(filepath.Join(s.dir, f.Name)))
	s.mu.Lock()
	delete(s.files, f.Name)
	s.mu.Unlock()
	if _, err := s.db.Exec(`DELETE FROM isos WHERE file = ?`, f.Name); err != nil {
		return err
	}
	return s.upd.drop(f.ID)
}

// isoJSON is an ISO as the web UI sees it. Those that can start are entries, too.
type isoJSON struct {
	File     string   `json:"file"`
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Size     int64    `json:"size"`
	Total    int64    `json:"total"` // its size when it is complete
	State    string   `json:"state"` // loading, failed, copying, checking, ok or problem
	Text     string   `json:"text"`
	Warnings []string `json:"warnings,omitempty"`
	Editions []string `json:"editions,omitempty"` // of a Windows
	Same     string   `json:"same,omitempty"`     // the entry with the same system
}

func (s *isos) list() []isoJSON {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := []isoJSON{}
	for _, f := range s.files {
		j := isoJSON{File: f.Name, ID: f.ID, Name: isoFileName(f.Name), Size: f.size, Total: f.total, State: "copying"}
		if f.complete() || s.whole[f.Name] {
			j.State = "checking"
		}
		if i := f.info; i != nil {
			j.Name, j.Text, j.Warnings, j.Same, j.State = i.Name, i.verdict(), i.Warnings, i.Same, "ok"
			if !i.starts() {
				j.State = "problem"
			}
			if i.Windows != nil {
				j.Editions = i.Windows.Editions
			}
		}
		list = append(list, j)
	}
	for file, l := range s.loads {
		if s.files[file] != nil {
			continue
		}
		j := isoJSON{File: file, ID: isoID(file), Name: isoFileName(file), Size: l.done, Total: max(l.total, 0), State: "loading", Text: "from " + l.host}
		if l.problem != "" {
			j.State, j.Text = "failed", l.problem
		}
		list = append(list, j)
	}
	slices.SortFunc(list, func(a, b isoJSON) int {
		return strings.Compare(strings.ToLower(a.Name+a.File), strings.ToLower(b.Name+b.File))
	})
	return list
}

// isoID is the ID of the entry of a file: letters, digits and -. The sum keeps two names apart that
// differ in other characters only.
func isoID(file string) string {
	name := strings.TrimSuffix(file, filepath.Ext(file))
	id := strings.Trim(notID.ReplaceAllString(strings.ToLower(name), "-"), "-")
	return fmt.Sprintf("iso-%s-%04x", id[:min(len(id), 40)], crc32.ChecksumIEEE([]byte(file))&0xffff)
}

// steadyFile is an ISO that must stay as it was: when somebody writes into it, reading fails. So a machine
// that loads from it notices. One that was replaced or deleted can be read to the end.
type steadyFile struct {
	*os.File
	iso *isoFile
}

func (f steadyFile) ReadAt(b []byte, at int64) (int, error) {
	n, err := f.File.ReadAt(b, at)
	if st, err := f.Stat(); err != nil || !f.iso.is(st) {
		return 0, errors.New(f.iso.Name + " has changed")
	}
	return n, err
}

// mediumFS is the files in an ISO, the ISO itself as isoMedium, and its boot image as isoImage.
type mediumFS struct {
	fs.FS
	file  steadyFile
	image *io.SectionReader
}

func (m mediumFS) Open(name string) (fs.File, error) {
	if name == isoMedium {
		return isofs.File(name, io.NewSectionReader(m.file, 0, m.file.iso.size)), nil
	}
	if name == isoImage && m.image != nil {
		return isofs.File(name, m.image), nil
	}
	return m.FS.Open(name)
}

// medium opens the ISO for machines. Nobody closes it: that does the garbage collector, once the ISO
// is gone and the last machine has what it reads.
func (f *isoFile) medium(path string) (fs.FS, error) {
	r, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	file := steadyFile{r, f}
	img, err := isofs.Open(file)
	if err != nil {
		r.Close()
		return nil, err
	}
	_, image, _ := readCD(file, f.size)
	if ram, err := os.Open(ramFile(path)); err == nil {
		if st, err := ram.Stat(); err == nil {
			image = io.NewSectionReader(ram, 0, st.Size())
		}
	}
	return mediumFS{img, file, image}, nil
}
