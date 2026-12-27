// Taken from github.com/softwarity/smbserver 0.1.2 (Apache-2.0, see LICENSE) and changed for PXEChamp:
// answers from an fs.FS, only for the classes that a reading client asks for.

package smb

import (
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// sizes are those of an entry without its name, by the class of QUERY_DIRECTORY ([MS-FSCC] 2.4).
var sizes = map[byte]int{classDirectory: 64, classFull: 68, classBoth: 94, classNames: 12, classIDBoth: 104, classIDFull: 80}

const (
	classDirectory = 1
	classFull      = 2
	classBoth      = 3
	classNames     = 12
	classIDBoth    = 37
	classIDFull    = 38
)

// listed is a name that a listing still has to give.
type listed struct {
	name string
	info fileInfo
}

func (c *conn) queryDirectory(r *request) (ntStatus, []byte) {
	p := r.body
	if len(p) < 32 || le.Uint16(p) != 33 {
		return statusInvalidParameter, nil
	}
	class, flags, limit := p[2], p[3], le.Uint32(p[28:])
	raw, ok := sub(r.msg, uint32(le.Uint16(p[24:])), uint32(le.Uint16(p[26:])))
	o, st := c.lookup(r, p[8:24])
	switch {
	case st != statusSuccess:
		return st, nil
	case !ok || len(raw) > 2*maxPattern || !r.fits(limit) || !o.info.dir:
		return statusInvalidParameter, nil
	case sizes[class] == 0:
		return statusInvalidInfoClass, nil
	}
	pattern := decodeUTF16(raw)
	if trace {
		r.note = fmt.Sprintf("%s class %d flags %#x pattern %q", o.path, class, flags, pattern)
	}
	const restart, single, reopen = 0x01, 0x02, 0x10
	none := statusNoMoreFiles
	if !o.listing || flags&(restart|reopen) != 0 {
		o.left = nil
		all, err := list(o, pattern)
		if err != nil {
			return errStatus(err), nil
		}
		names := len(all)
		for _, other := range c.opens {
			names += len(other.left)
		}
		if names > maxNames {
			return statusInsufficientResources, nil
		}
		o.left, o.listing, none = all, true, statusNoSuchFile
	}
	if len(o.left) == 0 {
		return none, nil
	}
	out, last := newMsg(8), 0
	for len(o.left) > 0 {
		e := o.left[0]
		name := encodeUTF16(e.name)
		if (len(out)+7)&^7-headerSize-8+sizes[class]+len(name) > int(limit) {
			if last == 0 {
				return statusInfoLengthMismatch, nil
			}
			break
		}
		if last > 0 {
			out = pad8(out)
			le.PutUint32(out[last:], uint32(len(out)-last))
		}
		last = len(out)
		out = append(out, make([]byte, sizes[class])...)
		b := out[last:]
		if class == classNames {
			le.PutUint32(b[8:], uint32(len(name)))
		} else {
			e.info.putTimes(b[8:])
			le.PutUint64(b[40:], e.info.size)
			le.PutUint64(b[48:], e.info.alloc)
			le.PutUint32(b[56:], e.info.attrs)
			le.PutUint32(b[60:], uint32(len(name)))
		}
		switch class { // the rest is the size of the extended attributes and a short name: none
		case classIDFull:
			le.PutUint64(b[72:], e.info.id)
		case classIDBoth:
			le.PutUint64(b[96:], e.info.id)
		}
		out = append(out, name...)
		if o.left = o.left[1:]; flags&single != 0 {
			break
		}
	}
	if len(o.left) == 0 {
		o.left = nil // frees all of them
	}
	le.PutUint16(out[headerSize:], 9)
	le.PutUint16(out[headerSize+2:], headerSize+8)
	le.PutUint32(out[headerSize+4:], uint32(len(out)-headerSize-8))
	return statusSuccess, out
}

// list returns what is in the folder o and matches pattern, with "." and ".." as in Windows.
func list(o *open, pattern string) (all []listed, err error) {
	share := o.tree.share
	entries, err := fs.ReadDir(share.fs, o.path)
	for _, name := range []string{".", ".."} {
		if match(pattern, name) {
			all = append(all, listed{name, o.info})
		}
	}
	for _, e := range entries {
		if !match(pattern, e.Name()) {
			continue
		}
		p := path.Join(o.path, e.Name())
		fi, err := e.Info()
		if err == nil && fi.Mode()&fs.ModeSymlink != 0 {
			fi, err = fs.Stat(share.fs, p)
		}
		if err == nil {
			all = append(all, listed{e.Name(), newInfo(share.name, p, fi)})
		}
	}
	return all, err
}

// match knows * and ?, and what Windows makes of them for old programs: < > and ".
func match(pattern, name string) bool {
	if pattern == "" || pattern == "*" {
		return true
	}
	p := []rune(strings.ToLower(strings.NewReplacer("<", "*", ">", "?", "\"", ".").Replace(pattern)))
	n := []rune(strings.ToLower(name))
	pi, ni, star, mark := 0, 0, -1, 0
	for ni < len(n) {
		switch {
		case pi < len(p) && p[pi] == '*':
			star, mark = pi, ni
			pi++
		case pi < len(p) && (p[pi] == '?' || p[pi] == n[ni]):
			pi++
			ni++
		case star >= 0: // the last * takes one more
			mark++
			pi, ni = star+1, mark
		default:
			return false
		}
	}
	return strings.Trim(string(p[pi:]), "*") == ""
}

// File and file system classes of QUERY_INFO ([MS-FSCC] 2.4, 2.5).
const (
	fileBasic         = 4
	fileStandard      = 5
	fileInternal      = 6
	fileEA            = 7
	fileAccess        = 8
	filePosition      = 14
	fileFullEA        = 15
	fileMode          = 16
	fileAlignment     = 17
	fileAll           = 18
	fileAlternateName = 21
	fileStream        = 22
	fileNetworkOpen   = 34
	fileAttributeTag  = 35

	fsVolume     = 1
	fsSize       = 3
	fsDevice     = 4
	fsAttribute  = 5
	fsFullSize   = 7
	fsSectorSize = 11
)

func (c *conn) queryInfo(r *request) (ntStatus, []byte) {
	p := r.body
	if len(p) < 40 || le.Uint16(p) != 41 {
		return statusInvalidParameter, nil
	}
	kind, class, limit := p[2], p[3], le.Uint32(p[4:])
	if trace {
		r.note = fmt.Sprintf("type %d class %d", kind, class)
	}
	o, st := c.lookup(r, p[24:40])
	if st != statusSuccess {
		return st, nil
	}
	var data []byte
	switch kind {
	case 1:
		data, st = o.query(class)
	case 2:
		data, st = c.srv.volume(o.tree.share, class)
	case 3:
		data = security(le.Uint32(p[16:]))
		if len(data) > int(limit) { // the only error that says how much it needs
			return statusBufferTooSmall, errorBody(le.AppendUint32(nil, uint32(len(data))))
		}
	default:
		st = statusNotSupported
	}
	if st != statusSuccess {
		return st, nil
	}
	if len(data) > int(limit) {
		data, st = data[:limit], statusBufferOverflow
	}
	out := newMsg(8)
	le.PutUint16(out[headerSize:], 9)
	le.PutUint16(out[headerSize+2:], headerSize+8)
	le.PutUint32(out[headerSize+4:], uint32(len(data)))
	return st, append(out, data...)
}

func (o *open) query(class byte) ([]byte, ntStatus) {
	in := &o.info
	b := make([]byte, 100) // as fileAll, without the name: basic 40, standard 24, ID 8, EA 4, access 4, position 8, mode 4, alignment 4
	in.putTimes(b)
	le.PutUint32(b[32:], in.attrs)
	le.PutUint64(b[40:], in.alloc)
	le.PutUint64(b[48:], in.size)
	le.PutUint32(b[56:], 1) // links
	if in.dir {
		b[61] = 1
	}
	le.PutUint64(b[64:], in.id)
	le.PutUint32(b[76:], accessRead)
	switch class {
	case fileBasic:
		return b[:40], statusSuccess
	case fileStandard:
		return b[40:64], statusSuccess
	case fileInternal:
		return b[64:72], statusSuccess
	case fileEA, fileMode, fileAlignment:
		return make([]byte, 4), statusSuccess
	case fileAccess:
		return b[76:80], statusSuccess
	case filePosition:
		return make([]byte, 8), statusSuccess
	case fileAll:
		name := encodeUTF16(`\` + strings.ReplaceAll(strings.TrimPrefix(o.path, "."), "/", `\`))
		le.PutUint32(b[96:], uint32(len(name)))
		return append(b, name...), statusSuccess
	case fileStream:
		if in.dir {
			return nil, statusSuccess
		}
		name := encodeUTF16("::$DATA")
		b := le.AppendUint32(make([]byte, 4), uint32(len(name)))
		b = le.AppendUint64(le.AppendUint64(b, in.size), in.alloc)
		return append(b, name...), statusSuccess
	case fileNetworkOpen:
		b := append(b[:32:32], b[40:56]...)
		return le.AppendUint64(b, uint64(in.attrs)), statusSuccess
	case fileAttributeTag:
		return le.AppendUint64(nil, uint64(in.attrs)), statusSuccess
	case fileFullEA:
		return nil, statusNoEasOnFile
	case fileAlternateName:
		return nil, statusObjectNameNotFound
	}
	return nil, statusInvalidInfoClass
}

// volume describes the file system: 1 TiB, full, read-only.
func (s *Server) volume(share *share, class byte) (b []byte, st ntStatus) {
	numbers := func(values ...uint32) []byte {
		for _, v := range values {
			b = le.AppendUint32(b, v)
		}
		return b
	}
	const units = 1 << 28 // of 8 sectors of 512 bytes
	switch class {
	case fsVolume:
		label := encodeUTF16(share.name)
		b = le.AppendUint64(nil, filetime(s.start))
		b = numbers(le.Uint32(s.guid[:]), uint32(len(label)))
		return append(append(b, 0, 0), label...), statusSuccess
	case fsSize:
		return numbers(units, 0, 0, 0, 8, 512), statusSuccess
	case fsFullSize:
		return numbers(units, 0, 0, 0, 0, 0, 8, 512), statusSuccess
	case fsDevice:
		return numbers(7, 0x22), statusSuccess // a disk, mounted and read-only
	case fsAttribute:
		name := encodeUTF16("NTFS")
		return append(numbers(0x80006, 255, uint32(len(name))), name...), statusSuccess // keeps the case, Unicode, read-only
	case fsSectorSize:
		return numbers(512, 512, 512, 512, 3, 0, 0), statusSuccess
	}
	return nil, statusInvalidInfoClass
}

// security is what Windows wants to know when it copies: the owner and the group are the
// administrators, everyone may read.
func security(want uint32) []byte {
	admins := []byte{1, 2, 0, 0, 0, 0, 0, 5, 32, 0, 0, 0, 0x20, 2, 0, 0}
	everyone := []byte{1, 1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0}
	b := make([]byte, 20)
	b[0], b[3] = 1, 0x80 // offsets are relative
	part := func(bit uint32, at int, data []byte) {
		if want&bit != 0 {
			le.PutUint32(b[at:], uint32(len(b)))
			b = append(b, data...)
		}
	}
	part(1, 4, admins)
	part(2, 8, admins)
	if want&4 != 0 {
		b[2] = 4
		acl := []byte{2, 0, 28, 0, 1, 0, 0, 0, 0, 0, 20, 0} // one entry that allows
		part(4, 16, append(le.AppendUint32(acl, accessRead), everyone...))
	}
	return b
}
