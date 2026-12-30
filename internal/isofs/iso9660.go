// Package isofs reads the files in an ISO image, from ISO9660 or UDF. The image can be anybody's, so each read has its limit.
package isofs

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"
)

var errISO = errors.New("not an ISO image this reader knows")

// iso9660 reads the tree of an ISO9660 image, like openUDF does it for UDF: once, the contents of the
// files stay in the image. The names come from Rock Ridge where the image has it, else from Joliet, else
// they are the short ones, in lower case. The image can be anybody's: each read has its limit.
type iso9660 struct {
	tree
	label  string
	joliet bool
	rock   bool
	short  func(string) string // the case of the short names
	dirs   map[uint32]bool
}

// Open opens an ISO file, with the names that say most.
func Open(r io.ReaderAt) (fs.FS, error) {
	i, err := openISO9660(r)
	if err == nil && i.rock {
		return i, nil
	}
	if u, err := openUDF(r); err == nil { // Windows: its ISO9660 has a single file that says so
		return u, nil
	}
	if err != nil {
		return nil, err
	}
	return i, nil
}

// Label returns the label of an ISO9660 image that Open opened, "" for another.
func Label(img fs.FS) string {
	if i, ok := img.(*iso9660); ok {
		return i.label
	}
	return ""
}

// Extent is a file of an ISO9660 image: Size bytes from Start. They can be behind the end of the image.
type Extent struct {
	Name        string
	Start, Size int64
}

// Extents returns where the files of an ISO9660 image are, in the order of their names, without its links. As in Open the
// names are those of Rock Ridge or Joliet, but the short ones stay as they are, in upper case.
func Extents(r io.ReaderAt) ([]Extent, error) {
	i := newISO9660(r)
	i.short = func(name string) string { return name }
	if err := i.open(); err != nil {
		return nil, err
	}
	var list []Extent
	for name, f := range i.nodes {
		if f.dir || f.link != "" {
			continue
		}
		for n, e := range f.extents[1:] { // the parts of a file over 4 GiB
			if before := f.extents[n]; e.off != before.off+before.len {
				return nil, fmt.Errorf("%s: its parts are not one after the other", name)
			}
		}
		list = append(list, Extent{name, f.extents[0].off, f.size})
	}
	slices.SortFunc(list, func(a, b Extent) int { return strings.Compare(a.Name, b.Name) })
	return list, nil
}

func newISO9660(r io.ReaderAt) *iso9660 {
	return &iso9660{tree: tree{r: r, left: maxRead}, short: strings.ToLower}
}

func openISO9660(r io.ReaderAt) (*iso9660, error) {
	i := newISO9660(r)
	return i, i.open()
}

func (i *iso9660) open() error {
	var primary, joliet []byte
	for n := int64(16); n < 48; n++ {
		b := make([]byte, blockSize)
		if _, err := i.r.ReadAt(b, n*blockSize); err != nil || string(b[1:6]) != "CD001" || b[0] == 255 {
			break
		}
		switch esc := string(b[88:91]); {
		case b[0] == 1 && primary == nil:
			primary = b
		case b[0] == 2 && (esc == "%/@" || esc == "%/C" || esc == "%/E"):
			joliet = b
		}
	}
	if primary == nil || le.Uint16(primary[128:]) != blockSize {
		return errISO
	}
	i.label = strings.TrimRight(string(primary[40:72]), " \x00")
	if err := i.read(primary); err != nil || i.rock || joliet == nil {
		return err
	}
	i.joliet = true
	return i.read(joliet)
}

// Size returns the size that an ISO file has when it is complete, as the image says itself: 0 when its
// start is not there yet, or it is no ISO.
func Size(r io.ReaderAt) (size int64) {
	b := make([]byte, blockSize)
	if _, err := r.ReadAt(b, 16*blockSize); err == nil && string(b[:6]) == "\x01CD001" {
		size = int64(le.Uint32(b[80:])) * blockSize
	}
	if _, err := r.ReadAt(b, 256*blockSize); err != nil || le.Uint16(b) != 2 {
		return size
	}
	at := int64(le.Uint32(b[20:]))
	for i := range int64(16) { // of UDF: where its partition ends
		if _, err := r.ReadAt(b, (at+i)*blockSize); err == nil && le.Uint16(b) == 5 {
			size = max(size, (int64(le.Uint32(b[188:]))+int64(le.Uint32(b[192:])))*blockSize)
		}
	}
	return size
}

// read reads the tree that a volume descriptor names.
func (i *iso9660) read(volume []byte) error {
	i.nodes, i.dirs = map[string]*node{}, map[uint32]bool{}
	root := &node{name: ".", dir: true}
	i.nodes["."] = root
	return i.walk(".", root, le.Uint32(volume[158:]), le.Uint32(volume[166:]))
}

// walk adds what is in the directory name, which lies at sector.
func (i *iso9660) walk(name string, dir *node, sector, size uint32) error {
	if err := i.take(int64(size)); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if size > maxDirSize || i.dirs[sector] || strings.Count(name, "/") > 64 {
		return fmt.Errorf("%s: directory too large, too deep or in a loop", name)
	}
	i.dirs[sector] = true
	if size == 0 {
		return nil
	}
	b, err := readAll(i.r, int64(sector)*blockSize, int64(size))
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	type sub struct {
		name         string
		n            *node
		sector, size uint32
	}
	var subs []sub
	var part *node // a file over 4 GiB has several records, one for each part
	for at := 0; at+34 <= len(b); {
		n := int(b[at])
		if n == 0 { // no more records in this sector
			at = (at/blockSize + 1) * blockSize
			continue
		}
		if n < 34 || at+n > len(b) || 33+int(b[at+32]) > n {
			return fmt.Errorf("%s: %w", name, errISO)
		}
		rec := b[at : at+n]
		at += n
		start, bytes, flags := le.Uint32(rec[2:]), le.Uint32(rec[10:]), rec[25]
		id := rec[33 : 33+rec[32]]
		use := rec[min(33+len(id)+1-len(id)&1, n):] // what Rock Ridge adds
		if len(id) == 1 && id[0] <= 1 {             // itself and its parent
			if name == "." && id[0] == 0 && !i.joliet {
				i.rock = i.hasRock(use)
			}
			continue
		}
		ext := extent{(int64(start) + int64(rec[1])) * blockSize, int64(bytes)}
		if part != nil {
			part.extents, part.size = append(part.extents, ext), part.size+ext.len
			if flags&0x80 == 0 {
				part = nil
			}
			continue
		}
		f := &node{dir: flags&2 != 0, mtime: isoTime(rec[18:25])}
		f.name = i.plainName(id)
		if i.rock {
			var child uint32
			var moved bool
			if f.name, child, moved = i.rockRidge(use, f); moved {
				continue // it is listed where it belongs, too
			}
			if child != 0 { // a directory that lies elsewhere, as ISO9660 has only 8 levels
				f.dir, start = true, child
				var err error
				if bytes, err = i.dirSize(child); err != nil {
					return fmt.Errorf("%s: %w", name, err)
				}
			}
		}
		p := path.Join(name, f.name)
		if flags&4 != 0 || f.name == "" || strings.Contains(f.name, "/") || !fs.ValidPath(p) || path.Dir(p) != name || i.nodes[p] != nil {
			continue
		}
		if len(i.nodes) >= maxNodes {
			return fmt.Errorf("%s: too many files", name)
		}
		if err := i.take(int64(len(p) + len(f.link))); err != nil { // and what fields has read for it
			return fmt.Errorf("%s: %w", name, err)
		}
		i.nodes[p] = f
		dir.entries = append(dir.entries, fs.FileInfoToDirEntry(info{f}))
		switch {
		case f.dir:
			subs = append(subs, sub{p, f, start, bytes})
		case f.link == "":
			f.extents, f.size = []extent{ext}, ext.len
			if flags&0x80 != 0 {
				part = f
			}
		}
	}
	slices.SortFunc(dir.entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	for _, s := range subs {
		if err := i.walk(s.name, s.n, s.sector, s.size); err != nil {
			return err
		}
	}
	return nil
}

// dirSize reads the size of a directory from its first record, which is itself.
func (i *iso9660) dirSize(sector uint32) (uint32, error) {
	b := make([]byte, 34)
	_, err := i.r.ReadAt(b, int64(sector)*blockSize)
	return le.Uint32(b[10:]), err
}

func (i *iso9660) plainName(id []byte) string {
	name := string(id)
	if i.joliet {
		name = decodeName(append([]byte{16}, id...))
	}
	name, _, _ = strings.Cut(name, ";")
	if !i.joliet {
		name = i.short(strings.TrimSuffix(name, "."))
	}
	return name
}

// fields calls f with each field of a system use area and those it goes on with elsewhere (CE).
func (i *iso9660) fields(use []byte, f func(sig string, data []byte)) {
	for range 32 {
		var next []byte
		for len(use) >= 4 && use[2] >= 4 && int(use[2]) <= len(use) {
			sig, data := string(use[:2]), use[4:use[2]]
			use = use[use[2]:]
			if sig == "CE" && len(data) >= 24 {
				size := le.Uint32(data[16:])
				if size > 64<<10 || i.take(int64(size)) != nil {
					return
				}
				next = make([]byte, size)
				if _, err := i.r.ReadAt(next, int64(le.Uint32(data))*blockSize+int64(le.Uint32(data[8:]))); err != nil {
					return
				}
				continue
			}
			f(sig, data)
		}
		if next == nil {
			return
		}
		use = next
	}
}

func (i *iso9660) hasRock(use []byte) (rock bool) {
	i.fields(use, func(sig string, data []byte) {
		rock = rock || sig == "RR" || sig == "PX" || sig == "ER" && (bytes.Contains(data, []byte("RRIP")) || bytes.Contains(data, []byte("IEEE_P1282")))
	})
	return rock
}

// rockRidge reads the name of a file and sets where it leads when it is a link. child is the sector of a
// directory that was moved, moved says that this is where it was moved to.
func (i *iso9660) rockRidge(use []byte, f *node) (name string, child uint32, moved bool) {
	var link strings.Builder
	slash := false // before the next part of the link
	i.fields(use, func(sig string, data []byte) {
		switch {
		case sig == "NM" && len(data) > 0 && data[0]&6 == 0 && len(name) < 1024:
			name += string(data[1:])
		case sig == "CL" && len(data) >= 4:
			child = le.Uint32(data)
		case sig == "RE":
			moved = true
		case sig == "SL" && len(data) > 0 && link.Len() < 4096:
			for data = data[1:]; len(data) >= 2 && len(data) >= 2+int(data[1]); data = data[2+data[1]:] {
				if slash {
					link.WriteByte('/')
				}
				switch flags := data[0]; {
				case flags&8 != 0: // the root
					link.WriteByte('/')
				case flags&4 != 0:
					link.WriteString("..")
				case flags&2 != 0:
					link.WriteString(".")
				default:
					link.Write(data[2 : 2+data[1]])
				}
				slash = data[0]&(1|8) == 0
			}
		}
	})
	f.link = link.String()
	return cmp.Or(name, f.name), child, moved
}

func isoTime(b []byte) time.Time {
	return time.Date(1900+int(b[0]), time.Month(b[1]), int(b[2]), int(b[3]), int(b[4]), int(b[5]), 0, time.FixedZone("", int(int8(b[6]))*900))
}
