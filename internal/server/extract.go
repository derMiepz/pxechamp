package server

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/bzip2"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/klauspost/compress/zstd"
	"github.com/ulikunitz/xz"

	"github.com/wubbl0rz/pxechamp/internal/isofs"
)

// extract copies the files of archive src that match one of patterns into dir and
// returns how many it copied; rename maps patterns to new names, which patterns then see.
// The archive type comes from the file name.
func extract(src, dir string, patterns []string, rename map[string]string) (int, error) {
	var n int
	to := func(name string) string { return extractTo(name, dir, patterns, rename) }
	put := func(name string, r io.Reader, size int64) error {
		dst := to(name)
		if dst == "" {
			return nil
		}
		n++
		return writeFile(dst, r, size)
	}
	f, err := os.Open(src)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	switch lower := strings.ToLower(src); {
	case strings.HasSuffix(lower, ".iso"):
		err = extractISO(f, put, func(name string) bool { return to(name) != "" })
	case strings.HasSuffix(lower, ".zip"):
		err = extractZip(f, put)
	case strings.HasSuffix(lower, ".tar"):
		err = extractTar(f, put)
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		var z *gzip.Reader
		if z, err = gzip.NewReader(f); err == nil {
			err = extractTar(z, put)
		}
	case strings.HasSuffix(lower, ".tar.xz"):
		var z *xz.Reader
		if z, err = xz.NewReader(bufio.NewReaderSize(f, 1<<20)); err == nil {
			err = extractTar(z, put)
		}
	case strings.HasSuffix(lower, ".nar.zst"):
		var z *zstd.Decoder
		if z, err = zstd.NewReader(f); err == nil {
			err = extractNAR(z, put)
			z.Close()
		}
	default:
		err = errors.New("not an archive this can extract (iso, zip, tar, tar.gz, tar.xz, nar.zst)")
	}
	if err != nil {
		return n, fmt.Errorf("extract %s: %w", filepath.Base(src), err)
	}
	return n, nil
}

// extractTo returns where extract writes the file name of an archive, "" when no pattern wants it.
func extractTo(name, dir string, patterns []string, rename map[string]string) string {
	name = strings.TrimPrefix(path.Clean("/"+name), "/")
	for from, to := range rename {
		if ok, _ := path.Match(from, name); ok {
			name = path.Clean("/" + to)[1:]
			break
		}
	}
	if !matchAny(patterns, name) {
		return ""
	}
	return filepath.Join(dir, filepath.FromSlash(name))
}

// bunzip unpacks the file name, NAME.bz2, to NAME and deletes it.
func bunzip(name string) error {
	in, err := os.Open(name)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(strings.TrimSuffix(name, ".bz2"))
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, bzip2.NewReader(bufio.NewReaderSize(in, 1<<20))); err != nil {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Remove(name)
}

// fromDeb replaces the Debian package name by the file in it that matches pattern.
func fromDeb(name, pattern string) error {
	found := errors.New("found")
	err := readDeb(name, func(p string, r io.Reader, size int64) error {
		if ok, _ := path.Match(pattern, path.Clean(p)); !ok {
			return nil
		}
		if err := writeFile(name+".member", r, size); err != nil {
			return err
		}
		return found
	})
	switch err {
	case found:
		return os.Rename(name+".member", name)
	case nil:
		return fmt.Errorf("the package has no %s", pattern)
	}
	return err
}

// readDeb gives put the files of the Debian package name, an ar archive with a data.tar.xz.
func readDeb(name string, put putFunc) error {
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	r, h := bufio.NewReader(f), make([]byte, 60)
	for r.Discard(8); ; { // "!<arch>\n"
		if _, err := io.ReadFull(r, h); err != nil {
			return fmt.Errorf("no data.tar.xz in the package: %w", err)
		}
		size, err := strconv.ParseInt(strings.TrimSpace(string(h[48:58])), 10, 64)
		if err != nil {
			return fmt.Errorf("no Debian package: %w", err)
		}
		if strings.HasPrefix(string(h), "data.tar.xz") {
			break
		}
		if _, err := io.CopyN(io.Discard, r, size+size&1); err != nil {
			return err
		}
	}
	z, err := xz.NewReader(r)
	if err != nil {
		return err
	}
	return extractTar(z, put)
}

// matchAny matches name against patterns like "live/vmlinuz", "boot/*.img" or "sysresccd/**".
func matchAny(patterns []string, name string) bool {
	for _, p := range patterns {
		if prefix, ok := strings.CutSuffix(p, "/**"); ok && strings.HasPrefix(name, prefix+"/") {
			return true
		}
		if ok, _ := path.Match(p, name); ok {
			return true
		}
	}
	return false
}

func writeFile(dst string, r io.Reader, size int64) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, r)
	if err == nil && n != size {
		err = fmt.Errorf("%s: %d of %d bytes", filepath.Base(dst), n, size)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

type putFunc func(name string, r io.Reader, size int64) error

func extractTar(r io.Reader, put putFunc) error {
	t := tar.NewReader(r)
	for {
		h, err := t.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag == tar.TypeReg {
			if err := put(h.Name, t, h.Size); err != nil {
				return err
			}
		}
	}
}

// extractNAR reads an archive of Nix: strings, each with its length before it and zeros up to a
// multiple of 8 after it. A folder is "directory" "entry" "(" "name" NAME "node" "(" ... ")" ")".
func extractNAR(r io.Reader, put putFunc) error {
	size := func() (n int64, err error) { return n, binary.Read(r, binary.LittleEndian, &n) }
	pad := func(n int64) error { _, err := io.CopyN(io.Discard, r, -n&7); return err }
	next := func() (string, error) {
		n, err := size()
		if err != nil {
			return "", err
		}
		if n < 0 || n > 4096 {
			return "", fmt.Errorf("a string of %d bytes", n)
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(r, b); err != nil {
			return "", err
		}
		return string(b), pad(n)
	}
	if s, err := next(); err != nil || s != "nix-archive-1" {
		return fmt.Errorf("no archive of Nix: %q %w", s, err)
	}
	var names []string // the path of the node that is read, of folders and file
	for depth := 0; ; {
		s, err := next()
		switch {
		case err != nil:
			return err
		case s == "(":
			depth++
		case s == ")":
			if depth--; depth == 0 {
				return nil
			}
			// an entry has two brackets, its own and that of its node
			names = names[:min(len(names), depth/2)]
		case s == "name":
			if s, err = next(); err != nil {
				return err
			}
			names = append(names, s)
		case s == "target": // of a link: skipped
			if _, err := next(); err != nil {
				return err
			}
		case s == "contents":
			n, err := size()
			if err != nil {
				return err
			}
			body := &io.LimitedReader{R: r, N: n}
			if err := put(strings.Join(names, "/"), body, n); err != nil {
				return err
			}
			if _, err := io.Copy(io.Discard, body); err != nil {
				return err
			}
			if err := pad(n); err != nil {
				return err
			}
		}
	}
}

func extractZip(f *os.File, put putFunc) error {
	st, err := f.Stat()
	if err != nil {
		return err
	}
	z, err := zip.NewReader(f, st.Size())
	if err != nil {
		return err
	}
	for _, zf := range z.File {
		if !zf.Mode().IsRegular() {
			continue
		}
		r, err := zf.Open()
		if err != nil {
			return err
		}
		err = put(zf.Name, r, int64(zf.UncompressedSize64))
		r.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// extractISO gives put the files of an ISO that want names.
func extractISO(f *os.File, put putFunc, want func(name string) bool) error {
	files, err := isoFiles(f, want)
	if err != nil {
		return err
	}
	for _, i := range files {
		if err := put(i.Name, io.NewSectionReader(f, i.Start, i.Size), i.Size); err != nil {
			return err
		}
	}
	return nil
}

// isoFiles returns the files in an ISO9660 image that want names. The image can be anybody's.
func isoFiles(f io.ReaderAt, want func(name string) bool) (list []isofs.Extent, err error) {
	defer func() {
		if p := recover(); p != nil {
			list, err = nil, fmt.Errorf("a broken list of files: %v", p)
		}
	}()
	list, err = isofs.Extents(f)
	return slices.DeleteFunc(list, func(i isofs.Extent) bool { return !want(i.Name) }), err
}
