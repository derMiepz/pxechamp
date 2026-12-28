package server

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"math"
	"path"
	"strings"

	"github.com/wubbl0rz/pxechamp/internal/ui"
)

// archiveLimits is how much the archive of a user can have, unpacked.
type archiveLimits struct {
	files int
	size  int64
}

func (l archiveLimits) tooLarge() error {
	return fmt.Errorf("It is larger than %s", ui.Bytes(l.size))
}

// archived is something in an archive, or why the archive can not be read on.
type archived struct {
	name    string
	mode    fs.FileMode
	size    int64
	open    func() (io.ReadCloser, error) // in a TAR only until the next one
	problem error
}

// ofMac tells whether macOS has added the file to an archive or a folder.
func ofMac(name string) bool {
	base := path.Base(name)
	return strings.HasPrefix(name, "__MACOSX/") || base == ".DS_Store" || strings.HasPrefix(base, "._")
}

// readArchive tells by the name what kind of archive it is.
func readArchive(name string, r io.ReaderAt, size int64, limits archiveLimits) (iter.Seq[archived], error) {
	has := func(end string) bool { return strings.HasSuffix(strings.ToLower(name), end) }
	switch {
	case has(".zip"):
		return readZIP(r, size), nil
	case has(".tar"), has(".tar.gz"), has(".tgz"):
		return readTAR(r, size, limits), nil
	}
	return nil, errors.New("Only .zip, .tar, .tar.gz and .tgz can be unpacked")
}

func readZIP(r io.ReaderAt, size int64) iter.Seq[archived] {
	return func(yield func(archived) bool) {
		z, err := zip.NewReader(r, size)
		if err != nil {
			yield(archived{problem: errors.New("It is no ZIP, or damaged")})
			return
		}
		for _, f := range z.File {
			a := archived{name: f.Name, mode: f.Mode(), size: int64(min(f.UncompressedSize64, math.MaxInt64)), open: f.Open}
			if f.Flags&1 != 0 {
				a.problem = errors.New("It has a password")
			} else if f.Method != zip.Store && f.Method != zip.Deflate {
				a.problem = errors.New("It is packed in a way that PXEChamp does not know")
			}
			if !yield(a) {
				return
			}
		}
	}
}

// readTAR reads a TAR, with gzip or without.
func readTAR(r io.ReaderAt, size int64, limits archiveLimits) iter.Seq[archived] {
	return func(yield func(archived) bool) {
		// the limit is for what is not a file: a small gzip can hold headers without end
		in := &limitedReader{r: io.NewSectionReader(r, 0, size), left: limits.size + 16<<20, limits: limits}
		if z, err := gzip.NewReader(io.NewSectionReader(r, 0, size)); err == nil {
			in.r = z
		}
		t := tar.NewReader(in)
		for {
			h, err := t.Next()
			if err == io.EOF {
				if _, err = io.Copy(io.Discard, in); err == nil { // the checksum of gzip is at its end
					return
				}
			}
			if err != nil {
				if err = errors.New("It is no TAR, or damaged"); in.left < 0 {
					err = limits.tooLarge()
				}
				yield(archived{problem: err})
				return
			}
			a := archived{name: h.Name, mode: h.FileInfo().Mode(), size: h.Size, open: func() (io.ReadCloser, error) { return io.NopCloser(t), nil }}
			switch h.Typeflag {
			case tar.TypeXGlobalHeader: // git archive writes one
				continue
			case tar.TypeLink:
				a.mode = fs.ModeSymlink
			}
			if !yield(a) {
				return
			}
		}
	}
}

// eachFile gives visit the files in an archive of a user, without its folders and what macOS adds. It ends with an error at
// what must not be unpacked. The caller checks the names.
func eachFile(archive iter.Seq[archived], limits archiveLimits, visit func(archived) error) error {
	files, total := 0, int64(0)
	for f := range archive {
		switch {
		case f.mode.IsDir(), ofMac(f.name):
			continue
		case !f.mode.IsRegular():
			return errors.New("It has links, only plain files work")
		case f.problem != nil:
			return f.problem
		}
		if total += min(f.size, limits.size+1); total > limits.size {
			return limits.tooLarge()
		}
		if files++; files > limits.files {
			return fmt.Errorf("It has more than %d files", limits.files)
		}
		if err := visit(f); err != nil {
			return err
		}
	}
	return nil
}

// unpackFiles gives put each file. It counts what really comes out: the sizes in a ZIP can be wrong.
func unpackFiles(archive iter.Seq[archived], limits archiveLimits, put func(name string, r io.Reader) error) error {
	in := &limitedReader{left: limits.size, limits: limits}
	return eachFile(archive, limits, func(f archived) error {
		r, err := f.open()
		if err != nil {
			return errors.New("It is damaged")
		}
		defer r.Close()
		in.r = r
		return put(f.name, in)
	})
}

type limitedReader struct {
	r      io.Reader
	left   int64
	limits archiveLimits
}

func (l *limitedReader) Read(b []byte) (int, error) {
	n, err := l.r.Read(b)
	if l.left -= int64(n); l.left < 0 {
		return 0, l.limits.tooLarge()
	}
	if err != nil && err != io.EOF {
		err = errors.New("It is damaged")
	}
	return n, err
}
