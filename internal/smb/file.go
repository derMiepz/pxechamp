// Taken from github.com/softwarity/smbserver 0.1.2 (Apache-2.0, see LICENSE) and changed for PXEChamp:
// opens and reads files of an fs.FS, whatever the case of their names.

package smb

import (
	"cmp"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"io/fs"
	"math"
	"path"
	"strings"
	"time"
)

const (
	accessRead   = 0x001200A9 // and run
	accessChange = 0x500D0156 // write, append, attributes, delete, owner, generic all and write

	optDirectory     = 0x01
	optNonDirectory  = 0x40
	optDeleteOnClose = 0x1000

	attrReadOnly  = 0x01
	attrDirectory = 0x10
	attrArchive   = 0x20
)

// open is a file or a folder that a client has open.
type open struct {
	id   uint64
	sess *session
	tree *tree
	path string
	info fileInfo
	f    fs.File // nil for a folder
	r    io.ReaderAt

	listing bool     // began
	left    []listed // to give
}

// fileInfo is a file as the protocol describes it.
type fileInfo struct {
	size, alloc, id uint64
	mtime           time.Time
	dir             bool
	attrs           uint32
}

func newInfo(share, p string, fi fs.FileInfo) fileInfo {
	h := fnv.New64a()
	io.WriteString(h, share+"/"+p)
	in := fileInfo{mtime: fi.ModTime(), id: h.Sum64(), dir: fi.IsDir(), attrs: attrDirectory}
	if !in.dir {
		in.size, in.attrs = uint64(fi.Size()), attrReadOnly|attrArchive
		in.alloc = (in.size + 4095) &^ 4095
	}
	return in
}

// putTimes writes the four times: created, read, written, changed.
func (in *fileInfo) putTimes(b []byte) {
	for i := range 4 {
		le.PutUint64(b[8*i:], filetime(in.mtime))
	}
}

// find returns the path of a name as a client writes it. Windows does not mind the case.
func find(fsys fs.FS, name string) (string, fs.FileInfo, ntStatus) {
	if name == "" {
		name = "."
	}
	p := strings.ReplaceAll(name, "\\", "/")
	if strings.ContainsAny(name, "/:\x00") || !fs.ValidPath(p) {
		return "", nil, statusObjectNameInvalid
	}
	fi, err := fs.Stat(fsys, p)
	if err == nil {
		return p, fi, statusSuccess
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", nil, errStatus(err)
	}
	at, parts := ".", strings.Split(p, "/")
next:
	for i, part := range parts {
		list, _ := fs.ReadDir(fsys, at)
		for _, e := range list {
			if strings.EqualFold(e.Name(), part) {
				at = path.Join(at, e.Name())
				continue next
			}
		}
		if i < len(parts)-1 {
			return "", nil, statusObjectPathNotFound
		}
		return "", nil, statusObjectNameNotFound
	}
	if fi, err = fs.Stat(fsys, at); err != nil {
		return "", nil, errStatus(err)
	}
	return at, fi, statusSuccess
}

func (c *conn) create(r *request) (ntStatus, []byte) {
	p := r.body
	if len(p) < 56 || le.Uint16(p) != 57 {
		return statusInvalidParameter, nil
	}
	desired, disposition, opts := le.Uint32(p[24:]), le.Uint32(p[36:]), le.Uint32(p[40:])
	raw, ok := sub(r.msg, uint32(le.Uint16(p[44:])), uint32(le.Uint16(p[46:])))
	if !ok {
		return statusInvalidParameter, nil
	}
	name := decodeUTF16(raw)
	if trace {
		r.note = fmt.Sprintf("%q access %#x disposition %d options %#x oplock %d", name, desired, disposition, opts, p[3])
	}
	if r.tree.share == nil {
		return statusObjectNameNotFound, nil // no pipes
	}
	if desired&accessChange != 0 || opts&optDeleteOnClose != 0 || disposition != 1 && disposition != 3 { // open, open or create
		return statusAccessDenied, nil
	}
	share := r.tree.share
	at, fi, st := find(share.fs, name)
	switch {
	case st != statusSuccess:
		return st, nil
	case fi.IsDir() && opts&optNonDirectory != 0:
		return statusFileIsADirectory, nil
	case !fi.IsDir() && opts&optDirectory != 0:
		return statusNotADirectory, nil
	case !fi.IsDir() && !fi.Mode().IsRegular():
		return statusAccessDenied, nil
	case len(c.opens) >= maxOpens:
		return statusTooManyOpenedFiles, nil
	}
	o := &open{id: c.newID(), sess: r.sess, tree: r.tree, path: at, info: newInfo(share.name, at, fi)}
	if !o.info.dir {
		f, err := share.fs.Open(at)
		if err != nil {
			return errStatus(err), nil
		}
		ra, ok := f.(io.ReaderAt)
		if !ok {
			f.Close()
			return statusAccessDenied, nil
		}
		o.f, o.r = f, ra
	}
	if c.srv.opens.Add(1) > maxAllOpens {
		c.release(o)
		return statusTooManyOpenedFiles, nil
	}
	c.opens[o.id] = o
	r.chain.file = o

	out := newMsg(89)
	p2 := out[headerSize:]
	le.PutUint16(p2, 89)
	// No oplock at p2[2]: with one, Windows reads ahead in pieces of 1 MB, and was slower in a VM.
	le.PutUint32(p2[4:], 1) // opened
	o.info.putTimes(p2[8:])
	le.PutUint64(p2[40:], o.info.alloc)
	le.PutUint64(p2[48:], o.info.size)
	le.PutUint32(p2[56:], o.info.attrs)
	le.PutUint64(p2[64:], o.id)
	le.PutUint64(p2[72:], o.id)
	return statusSuccess, out
}

// release closes a file that c.opens does not have, or not for long.
func (c *conn) release(o *open) {
	c.srv.opens.Add(-1)
	if o.f != nil {
		o.f.Close()
	}
}

func (c *conn) closeOpens(which func(*open) bool) {
	for id, o := range c.opens {
		if which(o) {
			delete(c.opens, id)
			c.release(o)
		}
	}
}

// lookup returns the file of a request. In a related one, an ID of all ones is the file before.
func (c *conn) lookup(r *request, id []byte) (*open, ntStatus) {
	if r.hdr.flags&flagRelated != 0 && le.Uint64(id) == math.MaxUint64 && le.Uint64(id[8:]) == math.MaxUint64 {
		if o := r.chain.file; o != nil && o.tree == r.tree {
			return o, statusSuccess
		}
		return nil, cmp.Or(r.chain.status, statusFileClosed)
	}
	o := c.opens[le.Uint64(id[8:])]
	if o == nil || o.tree != r.tree {
		return nil, statusFileClosed
	}
	r.chain.file = o
	return o, statusSuccess
}

func (c *conn) closeFile(r *request) (ntStatus, []byte) {
	p := r.body
	if len(p) < 24 || le.Uint16(p) != 24 {
		return statusInvalidParameter, nil
	}
	o, st := c.lookup(r, p[8:24])
	if st != statusSuccess {
		return st, nil
	}
	delete(c.opens, o.id)
	c.release(o)
	r.chain.file = nil
	out := newMsg(60)
	q := out[headerSize:]
	le.PutUint16(q, 60)
	if p[2]&1 != 0 { // with its attributes
		q[2] = 1
		o.info.putTimes(q[8:])
		le.PutUint64(q[40:], o.info.alloc)
		le.PutUint64(q[48:], o.info.size)
		le.PutUint32(q[56:], o.info.attrs)
	}
	return statusSuccess, out
}

// fits tells whether an answer with n more bytes is not too large, and paid with credits.
func (r *request) fits(n uint32) bool {
	return n <= maxIO && r.chain.size+int(n) <= maxIO+maxRequest && int(n) <= max(int(r.hdr.creditCharge), 1)<<16
}

func (c *conn) read(r *request) (ntStatus, []byte) {
	p := r.body
	if len(p) < 48 || le.Uint16(p) != 49 {
		return statusInvalidParameter, nil
	}
	length, offset, minimum := le.Uint32(p[4:]), le.Uint64(p[8:]), le.Uint32(p[32:])
	o, st := c.lookup(r, p[16:32])
	switch {
	case st != statusSuccess:
		return st, nil
	case !r.fits(length):
		return statusInvalidParameter, nil
	case o.r == nil:
		return statusInvalidDeviceRequest, nil
	case length > 0 && offset >= o.info.size:
		return statusEndOfFile, nil
	}
	if trace {
		r.note = fmt.Sprintf("%s %d at %d", o.path, length, offset)
	}
	const fields = 16
	if length > 0 {
		length = uint32(min(uint64(length), o.info.size-offset))
	}
	answer := func() (ntStatus, []byte) {
		out := newMsg(fields + max(int(length), 1))
		n, err := o.r.ReadAt(out[headerSize+fields:][:length], int64(offset))
		if err != nil && err != io.EOF {
			return statusUnexpectedIOError, nil
		}
		if length > 0 && n == 0 || uint32(n) < minimum {
			return statusEndOfFile, nil
		}
		q := out[headerSize:]
		le.PutUint16(q, 17)
		q[2] = headerSize + fields
		le.PutUint32(q[4:], uint32(n))
		return statusSuccess, out[:headerSize+fields+max(n, 1)]
	}
	if r.alone {
		r.later = answer
		return statusSuccess, nil
	}
	return answer()
}
