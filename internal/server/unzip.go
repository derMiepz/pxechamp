package server

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/wubbl0rz/pxechamp/internal/ui"
)

// zipLimits is how much the ZIP of a user can have, unpacked.
type zipLimits struct {
	files int
	size  int64
}

func (l zipLimits) tooLarge() error { return fmt.Errorf("It is larger than %s", ui.Bytes(l.size)) }

// ofMac tells whether macOS has added the file to an archive or a folder.
func ofMac(name string) bool {
	return strings.HasPrefix(name, "__MACOSX/") || path.Base(name) == ".DS_Store"
}

// zipFiles lists the files in a ZIP of a user, without its folders and what macOS adds. It refuses what unzip would not unpack.
func zipFiles(r io.ReaderAt, size int64, limits zipLimits) ([]*zip.File, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return nil, errors.New("It is no ZIP, or damaged")
	}
	var files []*zip.File
	total := uint64(0)
	for _, f := range z.File {
		switch {
		case f.Mode().IsDir(), ofMac(f.Name):
			continue
		case !f.Mode().IsRegular():
			return nil, errors.New("It has links, only plain files work")
		case f.Flags&1 != 0:
			return nil, errors.New("It has a password")
		case f.Method != zip.Store && f.Method != zip.Deflate:
			return nil, errors.New("It is packed in a way that PXEChamp does not know")
		}
		files = append(files, f)
		if total += min(f.UncompressedSize64, uint64(limits.size)+1); total > uint64(limits.size) {
			return nil, limits.tooLarge()
		}
		if len(files) > limits.files {
			return nil, fmt.Errorf("It has more than %d files", limits.files)
		}
	}
	return files, nil
}

// unzip gives put each of files. It counts what really comes out: the sizes in a ZIP can be wrong. The caller checks the names.
func unzip(files []*zip.File, limits zipLimits, put func(f *zip.File, r io.Reader) error) error {
	left := &zipReader{left: limits.size, limits: limits}
	for _, f := range files {
		r, err := f.Open()
		if err != nil {
			return errors.New("It is damaged")
		}
		left.r = r
		err = put(f, left)
		r.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

type zipReader struct {
	r      io.Reader
	left   int64
	limits zipLimits
}

func (z *zipReader) Read(b []byte) (int, error) {
	n, err := z.r.Read(b)
	if z.left -= int64(n); z.left < 0 {
		return 0, z.limits.tooLarge()
	}
	if err != nil && err != io.EOF {
		err = errors.New("It is damaged")
	}
	return n, err
}
