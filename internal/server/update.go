package server

import (
	"bufio"
	"cmp"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/wubbl0rz/pxechamp/internal/ui"
	"golang.org/x/sys/unix"
)

// Result is the outcome of updating one entry.
type Result struct {
	Old, New string // installed version before and after
	Size     int64  // of the new version on disk
	Took     time.Duration
	Log      []string // lines from log() in resolve.js
}

// progress reports a phase of an update; done and total count bytes where known. Of an entry with
// systems each file has its own, with its name behind the phase: "downloading debian-13.qcow2".
type progress func(phase string, done, total int64)

// lockUpdates keeps serve and pxechamp update off the same data directory. Whoever has the lock
// is alone, so what is in DATA/tmp is of a crashed update: it goes.
func lockUpdates(data string) (func(), error) {
	if err := os.MkdirAll(data, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(data, "update.lock"), os.O_RDONLY|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, errors.New("another update of " + data + " is running")
	}
	os.RemoveAll(filepath.Join(data, "tmp"))
	return func() { f.Close() }, nil
}

// updateEntry brings e to the newest version: resolve, download, verify, extract,
// switch DATA/entries/ID/current, delete the old version. On any error the installed
// version stays as it was.
func updateEntry(ctx context.Context, data string, e *Entry, prog progress) (res Result, err error) {
	start := time.Now()
	defer func() { res.Took, err = time.Since(start), withoutLogin(err) }()
	res.Old = installed(data, e.ID)
	res.New = res.Old
	if e.Resolve == "" {
		return res, nil
	}
	dir := filepath.Join(data, "entries", e.ID)
	prog("resolving", 0, 0)
	if e.Windows {
		updateDrivers(ctx, data, func(s string) { res.Log = append(res.Log, s) })
	}
	have := *e
	have.installed = res.Old
	whole := e.whole(data) && (!e.plugin || complete(e, filepath.Join(dir, "current")) == nil) // who writes a plugin changes extract
	if !whole {                                                                                // it loads the same version again
		have.installed = ""
	}
	r, err := resolve(ctx, &have, func(s string) { res.Log = append(res.Log, s) })
	if err != nil {
		return res, err
	}
	if r.Version == res.Old && whole {
		removeVersions(dir, res.Old)
		return res, nil
	}
	tmp := filepath.Join(data, "tmp", e.ID)
	defer os.RemoveAll(tmp)
	out := filepath.Join(tmp, "out")
	if err := os.MkdirAll(out, 0o755); err != nil {
		return res, err
	}
	total := totalSize(ctx, r.Files)
	need := &space{left: total}
	defer need.release()
	var before, got int64 // bytes of the files before this one, bytes of all so far
	for i, f := range r.Files {
		dst := filepath.Join(tmp, f.Name)
		before = got
		if len(e.Extract) == 0 {
			if n := reuse(ctx, f, filepath.Join(dir, res.Old, f.Name), filepath.Join(out, f.Name)); n > 0 {
				got += n
				need.got(int(n))
				continue
			}
		}
		to := out
		if e.Variants != "" {
			to = filepath.Join(out, f.Variant)
		}
		if splits(e, f) {
			f.split = &isoSplit{dir: dst + ".files", to: func(name string) string { return extractTo(name, to, e.Extract, e.Rename) }}
		}
		if err := download(ctx, f, dst, need, func(phase string, done, size int64) {
			got = before + done
			if e.systems() {
				prog(phase+" "+f.Name, done, size)
				return
			}
			if len(r.Files) > 1 {
				size = total
			}
			prog(phase, got, size)
		}); err != nil {
			return res, err
		}
		if f.Member != "" {
			if err := fromDeb(dst, f.Member); err != nil {
				return res, fmt.Errorf("%s: %w", f.Name, err)
			}
		}
		if e.Windows && f.Name == esdName {
			if err := unpackAlone(ctx, prog, func() error { return unpackESD(ctx, dst, out, prog) }); err != nil {
				return res, err
			}
			continue
		}
		if packed := strings.HasSuffix(f.Name, ".bz2"); packed || e.FreeBSD {
			if err := unpackAlone(ctx, prog, func() error {
				prog("extracting", 0, 0)
				if packed {
					if err := bunzip(dst); err != nil {
						return err
					}
					f.Name, dst = strings.TrimSuffix(f.Name, ".bz2"), strings.TrimSuffix(dst, ".bz2")
				}
				if e.FreeBSD {
					return loadISOToRAM(dst, dst)
				}
				return nil
			}); err != nil {
				return res, fmt.Errorf("%s: %w", f.Name, err)
			}
		}
		if len(e.Extract) == 0 {
			if err := os.Rename(dst, filepath.Join(out, f.Name)); err != nil {
				return res, err
			}
			continue
		}
		if f.split != nil && f.split.on {
			if err := f.split.place(); err != nil {
				return res, fmt.Errorf("extract %s: %w", f.Name, err)
			}
		} else if err := unpackAlone(ctx, prog, func() error {
			if i == len(r.Files)-1 { // before that the download goes on
				prog("extracting", 0, 0)
			}
			_, err := extract(dst, to, e.Extract, e.Rename)
			return err
		}); err != nil {
			return res, err
		}
		if e.Variants != "" {
			if err := complete(e, to); err != nil {
				return res, fmt.Errorf("%s: %w", f.Name, err)
			}
		}
		if i == 0 && e.KeepDownload != "" {
			if e.Cut != "" {
				n, err := cutISO(dst, e.Cut)
				if err != nil {
					return res, fmt.Errorf("%s: %w", f.Name, err)
				}
				res.Log = append(res.Log, fmt.Sprintf("%s without %s: %s less", f.Name, e.Cut, ui.Bytes(n)))
			}
			if err := os.Rename(dst, filepath.Join(out, e.KeepDownload)); err != nil {
				return res, err
			}
			continue
		}
		os.Remove(dst)
	}
	if e.Modules != "" {
		if err := unpackAlone(ctx, prog, func() error {
			prog("extracting", 0, 0)
			return packModules(out, filepath.Join(out, e.Modules))
		}); err != nil {
			return res, err
		}
	}
	if e.TinkerOS {
		if err := unpackAlone(ctx, prog, func() error {
			prog("extracting", 0, 0)
			return tinkerDoom(out, filepath.Join(tmp, "doom"))
		}); err != nil {
			return res, err
		}
	}
	if e.Variants == "" {
		if err := complete(e, out); err != nil {
			return res, err
		}
	}
	if r.Cmdline != "" {
		if err := os.WriteFile(filepath.Join(out, cmdlineFile), []byte(r.Cmdline), 0o644); err != nil {
			return res, err
		}
	}
	if err := ctx.Err(); err != nil { // stopped after the last byte
		return res, err
	}
	if err := syncTree(out); err != nil {
		return res, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return res, err
	}
	os.RemoveAll(filepath.Join(dir, r.Version)) // a leftover, or the installed one that was not whole
	if err := os.Rename(out, filepath.Join(dir, r.Version)); err != nil {
		return res, err
	}
	link := filepath.Join(dir, "current.new")
	os.Remove(link)
	if err := os.Symlink(r.Version, link); err != nil {
		return res, err
	}
	if err := os.Rename(link, filepath.Join(dir, "current")); err != nil {
		return res, err
	}
	if err := errors.Join(syncDir(dir), syncDir(filepath.Dir(dir))); err != nil { // before the old version goes
		return res, err
	}
	res.New = r.Version
	removeVersions(dir, r.Version)
	res.Size, _ = dirSize(filepath.Join(dir, r.Version))
	return res, nil
}

// reuse links old, a file of the installed version, to dst when it is what f would download, and
// returns its size: of several images mostly one is new.
func reuse(ctx context.Context, f File, old, dst string) int64 {
	in, err := os.Open(old)
	if err != nil {
		return 0
	}
	defer in.Close()
	if f.SigURL != "" && f.SumsURL == "" { // its checksum may not be from the maker
		return 0
	}
	want, h, err := expectedSum(ctx, f)
	if err != nil || h == nil {
		return 0
	}
	n, err := io.Copy(h, in)
	if err != nil || hex.EncodeToString(h.Sum(nil)) != want || os.Link(old, dst) != nil {
		return 0
	}
	return n
}

var unpacking = make(chan struct{}, 1)

// unpackAlone runs f, which unpacks a download, when no other update unpacks: Windows needs
// about 700 MiB of memory for it, and a Raspberry Pi has not much more.
func unpackAlone(ctx context.Context, prog progress, f func() error) error {
	select {
	case unpacking <- struct{}{}:
	default:
		prog("extract-waiting", 0, 0)
		select {
		case unpacking <- struct{}{}:
			prog("extracting", 0, 0)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	defer func() { <-unpacking }()
	return f()
}

// syncTree writes the files and folders in dir to the disk: after a power cut, current must not point
// to files that are empty, since nothing would download them again. Not syncfs: that waits for all other downloads, too.
func syncTree(dir string) error {
	var files, dirs []string
	if err := filepath.WalkDir(dir, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			dirs = append(dirs, name)
		} else if d.Type().IsRegular() {
			files = append(files, name)
		}
		return nil
	}); err != nil {
		return err
	}
	// All start to write before the first wait: many small files are faster that way.
	for _, step := range []func(*os.File) error{
		func(f *os.File) error {
			unix.SyncFileRange(int(f.Fd()), 0, 0, unix.SYNC_FILE_RANGE_WRITE)
			return nil
		},
		(*os.File).Sync,
	} {
		for _, name := range files {
			f, err := os.Open(name)
			if err != nil {
				return err
			}
			if err := errors.Join(step(f), f.Close()); err != nil {
				return err
			}
		}
	}
	for _, name := range dirs {
		if err := syncDir(name); err != nil {
			return err
		}
	}
	return nil
}

// syncDir writes the names in dir to the disk.
func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.Sync(); !errors.Is(err, unix.EINVAL) { // some network file systems cannot do it
		return err
	}
	return nil
}

// moveTree renames the folder from to to, once all of it is on the disk.
func moveTree(from, to string) error {
	if err := syncTree(from); err != nil {
		return err
	}
	if err := os.Rename(from, to); err != nil {
		return err
	}
	return syncDir(filepath.Dir(to))
}

// removeVersions deletes every version in dir but keep: the old one and what crashes left.
func removeVersions(dir, keep string) {
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		if f.IsDir() && f.Name() != keep {
			os.RemoveAll(filepath.Join(dir, f.Name()))
		}
	}
}

// complete checks that every extract pattern found something and the boot files are there.
func complete(e *Entry, out string) error {
	if e.Windows {
		return checkMedium(out)
	}
	for _, p := range e.Extract {
		found := false
		filepath.WalkDir(out, func(path string, d fs.DirEntry, err error) error {
			rel, _ := filepath.Rel(out, path)
			if err == nil && !d.IsDir() && matchAny([]string{p}, filepath.ToSlash(rel)) {
				found = true
				return fs.SkipAll
			}
			return nil
		})
		if !found {
			return fmt.Errorf("the download has no %s", p)
		}
	}
	if e.Boot != nil {
		files := []string{e.Boot.Kernel}
		if e.Shim != "" {
			files = append(files, e.Shim)
		}
		for _, i := range e.Boot.Initrd {
			files = append(files, i.File)
		}
		for _, f := range files {
			if _, err := os.Stat(filepath.Join(out, filepath.FromSlash(f))); err != nil && e.ownFile(f) == nil {
				return fmt.Errorf("the download has no %s", f)
			}
		}
	}
	return nil
}

// stallTimeout ends a download that gets no data: it would keep its place for ever.
var stallTimeout = time.Minute

// reportEvery is the time between two reports of the progress.
var reportEvery = 200 * time.Millisecond

// diskSpace returns the free and total bytes of the file system of dir, 0 when unknown.
func diskSpace(dir string) (free, total uint64) {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil {
		return 0, 0
	}
	return st.Bavail * uint64(st.Bsize), st.Blocks * uint64(st.Bsize)
}

// space is what an update still has to download. The updates that run count each other's, so
// that they do not fill the disk together.
type space struct{ left int64 }

var (
	spaceMu sync.Mutex // guards left, too
	spaces  = map[*space]bool{}
)

// reserve checks that the rest of the update, at least size bytes, fits next to the others.
func (s *space) reserve(dir string, size int64) error {
	spaceMu.Lock()
	defer spaceMu.Unlock()
	n, _ := diskSpace(dir)
	free := int64(n)
	for o := range spaces {
		if o != s {
			free -= max(o.left, 0)
		}
	}
	s.left = max(s.left, size)
	if s.left > free {
		return fmt.Errorf("the download needs %s, only %s are free", ui.Bytes(s.left), ui.Bytes(max(free, 0)))
	}
	spaces[s] = true
	return nil
}

func (s *space) got(n int) {
	spaceMu.Lock()
	s.left -= int64(n)
	spaceMu.Unlock()
}

func (s *space) release() {
	spaceMu.Lock()
	delete(spaces, s)
	spaceMu.Unlock()
}

// totalSize asks the servers for the size of several files together, 0 when one does not tell.
// A single file needs no question: its download tells.
func totalSize(ctx context.Context, files []File) (total int64) {
	if len(files) < 2 {
		return 0
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for _, f := range files {
		req, err := http.NewRequestWithContext(ctx, "HEAD", f.URL, nil)
		if err != nil {
			return 0
		}
		req.Header.Set("User-Agent", "pxechamp")
		resp, err := httpClient.Do(req)
		if err != nil {
			return 0
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || resp.ContentLength <= 0 {
			return 0
		}
		total += resp.ContentLength
	}
	return total
}

// download fetches f into dst and checks its checksum and its signature when it has them.
func download(ctx context.Context, f File, dst string, need *space, prog progress) error {
	asking, cancel := context.WithTimeout(ctx, stallTimeout)
	defer cancel()
	want, h, err := expectedSum(asking, f)
	if err != nil {
		return err
	}
	if h != nil {
		s := newSideHash(h)
		defer s.close()
		h = s
	}
	var sig []byte // of the file itself
	if f.SigURL != "" && f.SumsURL == "" {
		if sig, err = (hostAPI{ctx: asking, keys: f.keys}).signature(f.SigURL); err != nil {
			return err
		}
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	if f.split != nil {
		defer f.split.close()
	}
	check := func() error {
		if h != nil {
			if got := hex.EncodeToString(h.Sum(nil)); got != want {
				return fmt.Errorf("checksum mismatch for %s: got %s, want %s", f.Name, got, want)
			}
		}
		if f.NarSHA256 != "" {
			if err := checkNAR(dst, f.NarSHA256); err != nil {
				return err
			}
		}
		if sig != nil {
			if _, err := out.Seek(0, io.SeekStart); err != nil {
				return err
			}
			return checkSignature(f.keys, f.Name, out, sig)
		}
		return nil
	}
	t := &transfer{url: f.URL, shown: hideLogin(f.URL), out: out, split: f.split, h: h, need: need, report: func(done, total int64) { prog("downloading", done, total) }}
	for again := false; ; again = true {
		if err := t.run(ctx); err != nil {
			return err
		}
		err := check()
		if err == nil {
			return out.Close()
		}
		if again || !t.resumed {
			return err
		}
		slog.Info("download put together wrong, once more from the start", "url", t.shown, "err", err)
		if err := t.restart(); err != nil {
			return err
		}
	}
}

// sideHash computes a hash on another core: Write only copies. A Raspberry Pi 4 needs a whole core for the encryption alone.
type sideHash struct {
	hash.Hash
	free, todo chan []byte
}

func newSideHash(h hash.Hash) *sideHash {
	const n = 64
	s := &sideHash{h, make(chan []byte, n), make(chan []byte, n)}
	for range n {
		s.free <- make([]byte, 32<<10) // what io.Copy writes at once
	}
	go func() {
		for b := range s.todo {
			s.Hash.Write(b)
			s.free <- b[:cap(b)]
		}
	}()
	return s
}

func (s *sideHash) Write(p []byte) (int, error) {
	for rest := p; len(rest) > 0; {
		b := <-s.free
		n := copy(b, rest)
		s.todo <- b[:n]
		rest = rest[n:]
	}
	return len(p), nil
}

// wait returns when all that was written is in the hash: then all buffers are free.
func (s *sideHash) wait() {
	var all [][]byte
	for range cap(s.free) {
		all = append(all, <-s.free)
	}
	for _, b := range all {
		s.free <- b
	}
}

func (s *sideHash) Sum(b []byte) []byte { s.wait(); return s.Hash.Sum(b) }
func (s *sideHash) Reset()              { s.wait(); s.Hash.Reset() }
func (s *sideHash) close()              { close(s.todo) }

// A download that breaks off goes on after resumePause, then after twice that and so on. It ends
// after resumeTries in a row that brought nothing new.
var resumePause = 5 * time.Second

const resumeTries = 4

// transfer is a download that goes on where it broke off.
type transfer struct {
	url         string
	shown       string                     // for the log and errors, where url may be a secret
	once        bool                       // no other try before the first byte: somebody waits for the answer
	begin       func(*http.Response) error // looks at each answer that starts at 0, may be nil
	look        func() error               // looks at the first lookSize bytes, may be nil
	out         *os.File
	split       *isoSplit // takes over from out once it can, or nil
	h           hash.Hash // of what has loaded, or nil
	done, total int64     // total is -1 when unknown
	same        string    // tells that the server still has the file out is from, see validator
	resumed     bool      // out is from more than one answer
	need        *space
	report      func(done, total int64)
	last        time.Time   // of the last report
	stall       *time.Timer // starts again with every write
}

const lookSize = 64 << 10

// refused is an error that no other try can change.
type refused struct{ error }

func (r refused) Unwrap() error { return r.error }

// badStatus is the status of an answer without a file.
type badStatus int

func (s badStatus) Error() string { return fmt.Sprintf("%d %s", int(s), http.StatusText(int(s))) }

var errWebPage = errors.New("got a web page instead of the file")

func (t *transfer) run(ctx context.Context) error {
	var most int64
	for idle := 0; ; idle++ {
		again, err := t.get(ctx)
		if err == nil {
			t.report(t.done, t.total)
			return nil
		}
		if t.done > most {
			most, idle = t.done, 0
		}
		if !again || t.once && most == 0 || idle == resumeTries || ctx.Err() != nil {
			return err
		}
		slog.Info("download broke off, trying again", "at", ui.Bytes(t.done), "err", err)
		select {
		case <-time.After(resumePause << idle):
		case <-ctx.Done():
			return err
		}
	}
}

// get asks for what is missing. After an error, again tells that another try may help.
func (t *transfer) get(ctx context.Context) (again bool, err error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	t.stall = time.AfterFunc(stallTimeout, func() { cancel(fmt.Errorf("no data for %s", stallTimeout)) })
	defer t.stall.Stop()
	defer func() {
		if err != nil && ctx.Err() != nil {
			err = fmt.Errorf("GET %s: %w", t.shown, context.Cause(ctx))
		}
	}()
	req, err := http.NewRequestWithContext(ctx, "GET", t.url, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("User-Agent", "pxechamp")
	req.Header.Set("Accept-Encoding", "identity") // AlmaLinux packs its ISOs else, and does not say their size then
	if t.same != "" {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", t.done))
		req.Header.Set("If-Range", t.same)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) { // it has the whole address, and so has a redirect that is broken
			if err = u.Err; strings.Contains(err.Error(), "Location") {
				err = errors.New("it leads to a broken address")
			}
		}
		return true, fmt.Errorf("GET %s: %w", t.shown, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusPartialContent && t.same != "":
		if validator(resp.Header) != t.same || resp.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", t.done, t.total-1, t.total) {
			t.same = "" // the next try is from 0
			return true, fmt.Errorf("GET %s: the file is another one now", t.shown)
		}
		t.resumed = true
	case resp.StatusCode != http.StatusOK:
		return resp.StatusCode >= 500, fmt.Errorf("GET %s: %w", t.shown, badStatus(resp.StatusCode))
	case strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html"): // an error page with status 200
		return false, fmt.Errorf("GET %s: %w", t.shown, errWebPage)
	default:
		if t.begin != nil {
			if err := t.begin(resp); err != nil {
				return false, err
			}
		}
		if err := t.restart(); err != nil {
			return false, err
		}
		if t.total = resp.ContentLength; t.total > 0 {
			t.same = validator(resp.Header)
		}
	}
	if err := t.need.reserve(filepath.Dir(t.out.Name()), resp.ContentLength); err != nil {
		return false, err
	}
	if _, err := io.Copy(t, resp.Body); err != nil {
		var disk *fs.PathError
		return !errors.As(err, &disk) && !errors.As(err, &refused{}), fmt.Errorf("GET %s: %w", t.shown, err)
	}
	return false, nil
}

// validator returns what If-Range takes. The time comes first: mirrors have the same one, but
// often an ETag of their own.
func validator(h http.Header) string {
	if s := h.Get("Last-Modified"); s != "" {
		return s
	}
	if s := h.Get("ETag"); !strings.HasPrefix(s, "W/") {
		return s
	}
	return ""
}

// restart empties out.
func (t *transfer) restart() error {
	t.need.got(-int(t.done))
	t.done, t.same, t.resumed = 0, "", false
	if t.h != nil {
		t.h.Reset()
	}
	if t.split != nil {
		if err := t.split.reset(); err != nil {
			return err
		}
	}
	if _, err := t.out.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return t.out.Truncate(0)
}

func (t *transfer) Write(b []byte) (int, error) {
	var out io.Writer = t.out
	if t.split != nil && t.split.on {
		out = t.split
	}
	n, err := out.Write(b)
	if t.h != nil {
		t.h.Write(b[:n])
	}
	t.done += int64(n)
	t.need.got(n)
	t.stall.Reset(stallTimeout)
	if look := t.look; look != nil && t.done >= lookSize {
		t.look = nil
		if err := look(); err != nil {
			return n, refused{err}
		}
	}
	if t.split != nil && err == nil {
		if err := t.split.look(t.out, t.done, t.total); err != nil {
			return n, err
		}
	}
	if time.Since(t.last) > reportEvery {
		t.last = time.Now()
		t.report(t.done, t.total)
	}
	return n, err
}

// expectedSum returns the checksum f should have and a hash to compute it, or nil
// when the source publishes none.
func expectedSum(ctx context.Context, f File) (string, hash.Hash, error) {
	sum := strings.ToLower(f.SHA512)
	if sum == "" {
		sum = strings.ToLower(cmp.Or(f.SHA256, f.SHA1))
	}
	if sum == "" && f.SumsURL != "" {
		h := hostAPI{ctx: ctx, keys: f.keys}
		var list string
		var err error
		if f.SigURL != "" {
			list, err = h.signed(f.SumsURL, f.SigURL, nil)
		} else {
			list, err = h.get(f.SumsURL, "")
		}
		if err != nil {
			return "", nil, err
		}
		if sum = findSum(list, f.Name); sum == "" {
			return "", nil, fmt.Errorf("%s has no checksum for %s", f.SumsURL, f.Name)
		}
	}
	switch len(sum) {
	case 0:
		return "", nil, nil
	case 40:
		return sum, sha1.New(), nil
	case 64:
		return sum, sha256.New(), nil
	case 128:
		return sum, sha512.New(), nil
	}
	return "", nil, fmt.Errorf("checksum %q for %s is no SHA-256, SHA-512 or SHA-1", sum, f.Name)
}

// findSum finds the checksum of name in lines "HASH  NAME", "HASH *NAME" or "SHA256 (NAME) = HASH". NAME may
// have a path ("./netboot/name") when that leaves only one line for name.
func findSum(list, name string) string {
	var inPath []string
	s := bufio.NewScanner(strings.NewReader(list))
	for s.Scan() {
		f := strings.Fields(s.Text())
		if len(f) == 4 && f[0] == "SHA256" && f[2] == "=" {
			f = []string{f[3], strings.Trim(f[1], "()")}
		}
		if len(f) != 2 {
			continue
		}
		switch n := strings.TrimPrefix(f[1], "*"); {
		case n == name:
			return strings.ToLower(f[0])
		case strings.HasSuffix(n, "/"+name):
			inPath = append(inPath, strings.ToLower(f[0]))
		}
	}
	if len(inPath) == 1 {
		return inPath[0]
	}
	return ""
}

func dirSize(dir string) (int64, error) {
	var n int64
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if info, err := d.Info(); err == nil && info.Mode().IsRegular() {
			n += info.Size()
		}
		return nil
	})
	return n, err
}
