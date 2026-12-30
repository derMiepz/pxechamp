package isofs

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
)

// udf is the file tree of a UDF image (ECMA-167) as Windows ISOs use it: UDF 1.02, one
// partition, 2048-byte blocks. The tree is read once; file contents stay in the image.
type udf struct {
	tree
	part int64          // first block of the partition
	dirs map[int64]bool // blocks of the directories, against loops
}

// tree is the files of an image, read by openUDF or openISO9660.
type tree struct {
	r     io.ReaderAt
	nodes map[string]*node
	left  int64 // bytes of directories and names that may still be read, see take
}

// take counts n bytes that the image makes us keep or read. Its own sizes can say anything, and a small image can name
// the same bytes again and again, so the limit is for all of them together.
func (t *tree) take(n int64) error {
	if t.left -= n; t.left < 0 {
		return errors.New("its directories are too large")
	}
	return nil
}

// readAll reads size bytes, and takes no memory for them when the image ends before.
func readAll(r io.ReaderAt, off, size int64) ([]byte, error) {
	if _, err := r.ReadAt(make([]byte, 1), off+size-1); err != nil {
		return nil, err
	}
	b := make([]byte, size)
	_, err := r.ReadAt(b, off)
	return b, err
}

type node struct {
	name    string
	dir     bool
	link    string // where a symbolic link leads
	size    int64
	mtime   time.Time
	extents []extent
	entries []fs.DirEntry
}

type extent struct{ off, len int64 } // bytes in the image

const (
	blockSize  = 2048
	maxNodes   = 100_000
	maxDirSize = 16 << 20
	maxRead    = 64 << 20
)

var (
	le     = binary.LittleEndian
	errUDF = errors.New("not a UDF image this reader knows")
)

// OpenUDF opens an ISO of Windows.
func OpenUDF(r io.ReaderAt) (fs.FS, error) {
	u, err := openUDF(r)
	if err != nil {
		return nil, err
	}
	return u, nil
}

func openUDF(r io.ReaderAt) (*udf, error) {
	u := &udf{tree: tree{r, map[string]*node{}, maxRead}, dirs: map[int64]bool{}}
	anchor, err := u.block(256)
	if err != nil || le.Uint16(anchor) != 2 {
		return nil, errUDF
	}
	fileSet := int64(-1)
	for i := range min(int64(le.Uint32(anchor[16:]))/blockSize, 64) {
		d, err := u.block(int64(le.Uint32(anchor[20:])) + i)
		if err != nil {
			return nil, err
		}
		switch le.Uint16(d) {
		case 5: // partition
			u.part = int64(le.Uint32(d[188:]))
		case 6: // logical volume: block size, one partition map of type 1
			if le.Uint32(d[212:]) != blockSize || le.Uint32(d[268:]) != 1 || d[440] != 1 {
				return nil, errUDF
			}
			fileSet = int64(le.Uint32(d[252:]))
		}
	}
	if fileSet < 0 || u.part == 0 {
		return nil, errUDF
	}
	d, err := u.block(u.part + fileSet)
	if err != nil || le.Uint16(d) != 256 {
		return nil, errUDF
	}
	return u, u.walk(".", int64(le.Uint32(d[404:])))
}

func (u *udf) block(n int64) ([]byte, error) {
	b := make([]byte, blockSize)
	_, err := u.r.ReadAt(b, n*blockSize)
	return b, err
}

// walk adds the file entry in partition block n as name, and all below it.
func (u *udf) walk(name string, n int64) error {
	if len(u.nodes) >= maxNodes || strings.Count(name, "/") > 64 {
		return fmt.Errorf("%s: too many files", name)
	}
	f, err := u.entry(n)
	if err == nil {
		err = u.take(int64(len(name)))
	}
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	f.name = path.Base(name)
	u.nodes[name] = f
	if !f.dir {
		return nil
	}
	if f.size > maxDirSize || u.dirs[n] {
		return fmt.Errorf("%s: directory too large or in a loop", name)
	}
	if err := u.take(f.size); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	u.dirs[n] = true
	if f.size == 0 {
		return nil
	}
	b, err := readAll(contents{f, u.r}, 0, f.size)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	for len(b) >= 38 {
		start := 38 + int(le.Uint16(b[36:]))
		end := start + int(b[19])
		if le.Uint16(b) != 257 || end > len(b) {
			return fmt.Errorf("%s: %w", name, errUDF)
		}
		if b[18]&(4|8) == 0 { // not deleted, not the parent
			child := path.Join(name, decodeName(b[start:end]))
			if !fs.ValidPath(child) || path.Dir(child) != name || u.nodes[child] != nil {
				return fmt.Errorf("%s: bad name %q", name, child)
			}
			if err := u.walk(child, int64(le.Uint32(b[24:]))); err != nil {
				return err
			}
			f.entries = append(f.entries, fs.FileInfoToDirEntry(info{u.nodes[child]}))
		}
		b = b[min((end+3)&^3, len(b)):]
	}
	slices.SortFunc(f.entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return nil
}

// entry reads the (extended) file entry in partition block n.
func (u *udf) entry(n int64) (*node, error) {
	b, err := u.block(u.part + n)
	if err != nil {
		return nil, err
	}
	mtime, lens := 84, 168
	switch le.Uint16(b) {
	case 261:
	case 266:
		mtime, lens = 92, 208
	default:
		return nil, errUDF
	}
	f := &node{dir: b[27] == 4, size: int64(le.Uint64(b[56:]))}
	if !f.dir && b[27] != 5 || f.size < 0 {
		return nil, errUDF
	}
	t := b[mtime:]
	f.mtime = time.Date(int(le.Uint16(t[2:])), time.Month(t[4]), int(t[5]), int(t[6]), int(t[7]), int(t[8]), 0, time.UTC)
	start := int64(lens) + 8 + int64(le.Uint32(b[lens:]))
	end := start + int64(le.Uint32(b[lens+4:]))
	if end > blockSize {
		return nil, errUDF
	}
	step := int64(8) // short descriptors: length, block
	switch b[34] & 7 {
	case 0:
	case 1: // long descriptors: length, block, partition, …
		step = 16
	case 3: // the data itself
		f.extents = []extent{{(u.part+n)*blockSize + start, end - start}}
		start = end
	default:
		return nil, errUDF
	}
	for ; start+step <= end; start += step {
		size := le.Uint32(b[start:])
		if size == 0 {
			break
		}
		if size>>30 != 0 { // not recorded, or more descriptors elsewhere
			return nil, errUDF
		}
		f.extents = append(f.extents, extent{(u.part + int64(le.Uint32(b[start+4:]))) * blockSize, int64(size)})
	}
	var sum int64
	for _, e := range f.extents {
		sum += e.len
	}
	if sum < f.size {
		return nil, errUDF
	}
	return f, nil
}

func decodeName(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	var u []uint16
	if b[0] == 16 {
		for b = b[1:]; len(b) >= 2; b = b[2:] {
			u = append(u, binary.BigEndian.Uint16(b))
		}
	} else {
		for _, c := range b[1:] {
			u = append(u, uint16(c))
		}
	}
	return string(utf16.Decode(u))
}

// ReadAt reads the contents of f in image r, as io.ReaderAt does.
func (f *node) ReadAt(r io.ReaderAt, p []byte, off int64) (n int, err error) {
	if off < 0 {
		return 0, fs.ErrInvalid
	}
	want := len(p)
	p = p[:max(0, min(int64(want), f.size-off))]
	for _, e := range f.extents {
		if len(p) == 0 {
			break
		}
		if off >= e.len {
			off -= e.len
			continue
		}
		m, err := r.ReadAt(p[:min(int64(len(p)), e.len-off)], e.off+off)
		n += m
		if err != nil && int64(m) < min(int64(len(p)), e.len-off) {
			return n, err
		}
		p, off = p[m:], 0
	}
	if n < want {
		return n, io.EOF
	}
	return n, nil
}

// find returns the node of name, through symbolic links, or nil. No link leads out of the image.
func (t *tree) find(name string) *node {
	at, left := ".", strings.Split(name, "/")
	for links := 0; len(left) > 0; {
		f := t.nodes[path.Join(at, left[0])]
		if f == nil {
			return nil
		}
		left = left[1:]
		if f.link == "" {
			at = path.Join(at, f.name)
			continue
		}
		if links++; links > 16 {
			return nil
		}
		to := path.Join("/", at, f.link)
		if path.IsAbs(f.link) {
			to = path.Clean(f.link)
		}
		at, left = ".", append(strings.Split(cmp.Or(to[1:], "."), "/"), left...)
	}
	return t.nodes[at]
}

func (u *tree) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	f := u.find(name)
	if f == nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	if f.dir {
		return &openDir{info{f}, f.entries}, nil
	}
	return &openFile{info{f}, io.NewSectionReader(contents{f, u.r}, 0, f.size)}, nil
}

type contents struct {
	f *node
	r io.ReaderAt
}

func (c contents) ReadAt(p []byte, off int64) (int, error) { return c.f.ReadAt(c.r, p, off) }

// File is a file that lies beside those of an image.
func File(name string, r interface {
	io.ReaderAt
	Size() int64
}) fs.File {
	return &openFile{info{&node{name: name, size: r.Size()}}, io.NewSectionReader(r, 0, r.Size())}
}

type openFile struct {
	info
	*io.SectionReader
}

func (f *openFile) Size() int64                { return f.size }
func (f *openFile) Stat() (fs.FileInfo, error) { return f.info, nil }
func (f *openFile) Close() error               { return nil }

type openDir struct {
	info
	left []fs.DirEntry
}

func (d *openDir) Stat() (fs.FileInfo, error) { return d.info, nil }
func (d *openDir) Close() error               { return nil }
func (d *openDir) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: d.name, Err: errors.New("is a directory")}
}

func (d *openDir) ReadDir(n int) ([]fs.DirEntry, error) {
	if n <= 0 {
		n = len(d.left)
	} else if len(d.left) == 0 {
		return nil, io.EOF
	}
	n = min(n, len(d.left))
	out := slices.Clone(d.left[:n])
	d.left = d.left[n:]
	return out, nil
}

type info struct{ *node }

func (i info) Name() string       { return i.name }
func (i info) Size() int64        { return i.size }
func (i info) ModTime() time.Time { return i.mtime }
func (i info) IsDir() bool        { return i.dir }
func (i info) Sys() any           { return nil }
func (i info) Mode() fs.FileMode {
	switch {
	case i.dir:
		return fs.ModeDir | 0o555
	case i.link != "":
		return fs.ModeSymlink | 0o444
	}
	return 0o444
}
