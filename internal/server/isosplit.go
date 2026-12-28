package server

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// isoSplit writes the files of an ISO while it loads, so that nothing is written twice: of the ISO itself only the
// start gets to the disk, with the list of its files. They count only when the checksum of the ISO is right, see place.
type isoSplit struct {
	dir   string                   // gets the files, named 0, 1, 2 ...
	to    func(name string) string // where a file of the ISO goes, "" = nobody wants it
	on    bool                     // the list is there: Write takes the ISO
	next  int64                    // how much of the ISO has to be there for the next look at the list
	at    int64                    // of the ISO, for Write
	files []*splitFile             // in the order of the list
	later []*splitFile             // those that come behind at, by their start
	open  []*splitFile             // those that at is in
}

type splitFile struct {
	*os.File
	tmp, dst    string
	start, size int64
}

// The list is at the start of an ISO, mostly in the first MB. Where it is not, the ISO is written as a whole.
var isoListFrom, isoListTo int64 = 1 << 20, 32 << 20

// splits tells whether nothing needs the ISO f of e as a whole.
func splits(e *Entry, f File) bool {
	return strings.HasSuffix(strings.ToLower(f.Name), ".iso") && len(e.Extract) > 0 && e.KeepDownload == "" && !e.FreeBSD && !e.Windows &&
		f.Member == "" && f.NarSHA256 == "" && (f.SigURL == "" || f.SumsURL != "")
}

// look looks for the list in iso, the first n bytes of an ISO of total bytes.
func (s *isoSplit) look(iso *os.File, n, total int64) error {
	if s.on || n < max(s.next, isoListFrom) || n > isoListTo || total <= 0 {
		return nil
	}
	s.next = 2 * n
	list, err := (&isoHead{File: iso, n: n}).files(total, func(name string) bool { return s.to(name) != "" })
	if err != nil {
		return nil // it goes on behind n
	}
	var sum int64
	for _, i := range list {
		if i.size == 0 {
			i.start = 0 // it can be anything
		}
		if sum += i.size; i.start+i.size > total || sum > total {
			s.files, s.next = nil, total+1 // odd: extract looks at it when the checksum is right
			return nil
		}
		s.files = append(s.files, &splitFile{tmp: filepath.Join(s.dir, strconv.Itoa(len(s.files))), dst: s.to(i.name), start: i.start, size: i.size})
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	s.later = slices.SortedStableFunc(slices.Values(s.files), func(a, b *splitFile) int { return cmp.Compare(a.start, b.start) })
	s.on, s.at = true, 0
	_, err = io.Copy(s, io.NewSectionReader(iso, 0, n))
	return err
}

// Write takes the next bytes of the ISO.
func (s *isoSplit) Write(b []byte) (int, error) {
	end := s.at + int64(len(b))
	// take writes what b has of f, and closes f after its last byte.
	take := func(f *splitFile) (done bool, err error) {
		if from, to := max(f.start, s.at), min(f.start+f.size, end); from < to {
			if _, err := f.Write(b[from-s.at : to-s.at]); err != nil {
				return false, err
			}
		}
		if f.start+f.size > end {
			return false, nil
		}
		return true, f.Close()
	}
	var still []*splitFile
	for _, f := range s.open {
		if done, err := take(f); err != nil {
			return 0, err
		} else if !done {
			still = append(still, f)
		}
	}
	s.open = still
	for len(s.later) > 0 && s.later[0].start < end {
		f := s.later[0]
		var err error
		if f.File, err = os.Create(f.tmp); err != nil {
			return 0, err
		}
		s.open, s.later = append(s.open, f), s.later[1:]
		if done, err := take(f); err != nil {
			return 0, err
		} else if done {
			s.open = s.open[:len(s.open)-1]
		}
	}
	s.at = end
	return len(b), nil
}

// close ends the writing.
func (s *isoSplit) close() {
	for _, f := range s.open {
		f.Close()
	}
	s.open = nil
}

// reset deletes what is there: the ISO loads again from its start.
func (s *isoSplit) reset() error {
	s.close()
	s.on, s.next, s.files, s.later = false, 0, nil, nil
	return os.RemoveAll(s.dir)
}

// place moves the files to where they belong. Of two for the same place the last one stays, as with extract.
func (s *isoSplit) place() error {
	if len(s.open)+len(s.later) > 0 {
		return errors.New("the ISO ends before its files")
	}
	for _, f := range s.files {
		if err := errors.Join(os.MkdirAll(filepath.Dir(f.dst), 0o755), os.Rename(f.tmp, f.dst)); err != nil {
			return err
		}
	}
	return nil
}

// isoHead is the first n bytes of an ISO whose checksum nobody has looked at yet: its list may be not whole, or made to
// do harm. So nothing behind n counts as read, and there is a limit.
type isoHead struct {
	*os.File
	n     int64
	read  int64
	short bool
}

const isoListRead = 64 << 20 // what files may read: a directory is read once for each file in it

func (s *isoHead) ReadAt(b []byte, at int64) (int, error) {
	if s.read += int64(len(b)); at < 0 || at+int64(len(b)) > s.n || s.read > isoListRead {
		s.short = true
		return 0, io.ErrUnexpectedEOF
	}
	return s.File.ReadAt(b, at)
}

// Read and Seek would go around ReadAt.
func (s *isoHead) Read([]byte) (int, error)       { s.short = true; return 0, fs.ErrInvalid }
func (s *isoHead) Seek(int64, int) (int64, error) { s.short = true; return 0, fs.ErrInvalid }

// files is isoFiles for the ISO, which has size bytes when it is whole.
func (s *isoHead) files(size int64, want func(name string) bool) (list []isoExtent, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("a broken list: %v", r)
		}
	}()
	list, err = isoFiles(s, size, want)
	if err == nil && s.short { // iso9660 goes on without the part for Windows (Joliet), for example
		err = io.ErrUnexpectedEOF
	}
	return list, err
}
