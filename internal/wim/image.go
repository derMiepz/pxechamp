package wim

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"time"
)

const (
	attrDir  = 0x10
	attrLink = 0x400
)

// entry is a file or directory of an image.
type entry struct {
	path    string
	attrs   uint32
	mtime   time.Time
	hash    hash   // zero for an empty file
	streams []hash // the contents, also of its named streams
}

// entries lists an image: directories before what is in them.
func entries(metadata []byte) ([]entry, error) {
	bad := damaged("list of files")
	if len(metadata) < 8 {
		return nil, bad
	}
	var list []entry
	seen := map[uint64]bool{}
	var walk func(at uint64, dir string) error
	walk = func(at uint64, dir string) error {
		if seen[at] {
			return bad
		}
		seen[at] = true
		for {
			if at > uint64(len(metadata)) || len(metadata)-int(at) < 8 {
				return bad
			}
			b := metadata[at:]
			size := le.Uint64(b)
			if size <= 8 { // the end of the directory
				return nil
			}
			if size < 102 || size > uint64(len(b)) {
				return bad
			}
			short, long := int(le.Uint16(b[98:])), int(le.Uint16(b[100:]))
			if uint64(102+long) > size || short%2 != 0 || long%2 != 0 {
				return bad
			}
			name := utf16le(b[102 : 102+long])
			root := dir == ""
			if !root && (name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00")) {
				return bad
			}
			e := entry{path: path.Join(dir, name), attrs: le.Uint32(b[8:]), hash: hash(b[64:84])}
			if root {
				e.path = "."
			}
			// 100 ns since 1601
			e.mtime = time.Unix(int64(le.Uint64(b[56:])/1e7)-11644473600, int64(le.Uint64(b[56:])%1e7)*100)
			subdir := le.Uint64(b[16:])

			// Named streams follow. With them, the content of the file is in the one without a name.
			at += (size + 7) &^ 7
			if e.hash != (hash{}) {
				e.streams = append(e.streams, e.hash)
			}
			for range le.Uint16(b[96:]) {
				if at > uint64(len(metadata)) || len(metadata)-int(at) < 38 {
					return bad
				}
				s := metadata[at:]
				size := le.Uint64(s)
				if size < 38 || size > uint64(len(s)) {
					return bad
				}
				if h := hash(s[16:36]); h != (hash{}) {
					e.streams = append(e.streams, h)
					if le.Uint16(s[36:]) == 0 && e.attrs&attrLink == 0 {
						e.hash = h
					}
				}
				at += (size + 7) &^ 7
			}
			list = append(list, e)
			if e.attrs&attrDir != 0 && subdir != 0 {
				if err := walk(subdir, e.path); err != nil {
					return err
				}
			}
			if root {
				return nil
			}
		}
	}
	security := uint64(le.Uint32(metadata)) // its size, at least the 8 bytes of its header
	return list, walk((max(security, 8)+7)&^7, "")
}

// contents returns the blobs that the entries need, each once.
func (w *WIM) contents(list []entry) ([]blob, error) {
	var blobs []blob
	seen := map[hash]bool{}
	for _, e := range list {
		for _, h := range e.streams {
			if seen[h] {
				continue
			}
			seen[h] = true
			b, ok := w.blobs[h]
			if !ok {
				return nil, damaged("no content for " + e.path)
			}
			blobs = append(blobs, b)
		}
	}
	return blobs, nil
}

// Extract writes the files of an image to dir, which has to exist and should be empty. Files
// with the same content become hard links; named streams are left out. After an error, dir
// holds only a part.
func (w *WIM) Extract(image int, dir string) error {
	metadata, err := w.readMetadata(image)
	if err != nil {
		return err
	}
	list, err := entries(metadata)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	files := map[hash][]entry{}
	for i, e := range list {
		switch {
		case e.attrs&attrLink != 0:
			return fmt.Errorf("%s is a link: not supported", e.path)
		case i == 0:
		case e.attrs&attrDir != 0:
			err = root.Mkdir(e.path, 0o755)
		case e.hash == hash{}:
			err = create(root, e, strings.NewReader(""))
		default:
			files[e.hash] = append(files[e.hash], e)
			list[i].streams = []hash{e.hash}
			continue
		}
		if err != nil {
			return err
		}
		list[i].streams = nil
	}
	blobs, err := w.contents(list)
	if err != nil {
		return err
	}
	return w.read(blobs, func(b blob, r io.Reader) error {
		same := files[b.hash]
		if err := create(root, same[0], r); err != nil {
			return err
		}
		for _, e := range same[1:] {
			if err := root.Link(same[0].path, e.path); err != nil {
				return err
			}
		}
		return nil
	})
}

func create(root *os.Root, e entry, r io.Reader) error {
	f, err := root.OpenFile(e.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	return errors.Join(err, f.Close(), root.Chtimes(e.path, e.mtime, e.mtime))
}
