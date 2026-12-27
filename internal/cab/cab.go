// Package cab reads Windows cabinets that are packed with LZX, like the catalogue of the Media
// Creation Tool and the drivers of the Update Catalog, and writes some that are not packed.
// Formats: [MS-CAB] and [MS-PATCH] of Microsoft.
package cab

import (
	"bytes"
	"encoding/binary"
	"errors"
)

const (
	frame   = 32 << 10 // unpacked size of a data block, but the last
	maxSize = 64 << 20
)

var (
	le         = binary.LittleEndian
	errDamaged = errors.New("damaged cabinet")
)

// File is a file in a cabinet; folders in its name end with a backslash.
type File struct {
	Name string
	Data []byte
}

// Pack makes a cabinet of files, not packed.
func Pack(files []File) []byte {
	var list, data, blocks []byte
	for _, f := range files {
		list = le.AppendUint32(list, uint32(len(f.Data)))
		list = le.AppendUint32(list, uint32(len(data)))
		list = append(list, 0, 0, 0x21, 0, 0, 0, 0x80, 0) // folder 0, 1980-01-01, the name is UTF-8
		list = append(append(list, f.Name...), 0)
		data = append(data, f.Data...)
	}
	n := 0
	for ; len(data) > 0; n++ {
		size := min(frame, len(data))
		blocks = append(blocks, 0, 0, 0, 0) // no checksum
		blocks = le.AppendUint16(blocks, uint16(size))
		blocks = le.AppendUint16(blocks, uint16(size))
		blocks = append(blocks, data[:size]...)
		data = data[size:]
	}
	const header = 36 + 8 // with one folder
	b := append([]byte("MSCF"), make([]byte, header-4)...)
	le.PutUint32(b[8:], uint32(header+len(list)+len(blocks)))
	le.PutUint32(b[16:], header)
	b[24], b[25], b[26] = 3, 1, 1
	le.PutUint16(b[28:], uint16(len(files)))
	le.PutUint32(b[36:], uint32(header+len(list)))
	le.PutUint16(b[40:], uint16(n))
	return append(append(b, list...), blocks...)
}

// First returns the content of the first file in the cabinet b.
func First(b []byte) ([]byte, error) {
	files, err := Files(b)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, errDamaged
	}
	return files[0].Data, nil
}

// Files returns the files in the cabinet b, which has one folder.
func Files(b []byte) (out []File, err error) {
	defer func() {
		if recover() != nil { // an offset or a code that points outside
			out, err = nil, errDamaged
		}
	}()
	if string(b[:4]) != "MSCF" {
		return nil, errors.New("not a cabinet")
	}
	folder, dataReserve := 36, 0
	switch flags := le.Uint16(b[30:]); {
	case flags&3 != 0:
		return nil, errors.New("a cabinet in several parts is not supported")
	case flags&4 != 0:
		folder, dataReserve = 40+int(le.Uint16(b[36:])), int(b[39])
	}
	at, blocks, method := int(le.Uint32(b[folder:])), int(le.Uint16(b[folder+4:])), le.Uint16(b[folder+6:])
	window := uint(method >> 8 & 31)
	if method != 0 && (method&15 != 3 || window < 15 || window > 21) || le.Uint16(b[26:]) != 1 {
		return nil, errors.New("only cabinets with one folder, packed with LZX or not at all, are supported")
	}
	var packed []byte
	total := 0
	for range blocks {
		n := int(le.Uint16(b[at+4:]))
		total += int(le.Uint16(b[at+6:]))
		at += 8 + dataReserve
		packed = append(packed, b[at:at+n]...)
		at += n
	}
	if total > maxSize {
		return nil, errDamaged
	}
	data := packed
	if method != 0 {
		data = newLZX(packed, window).unpack(total)
	}
	file := b[le.Uint32(b[16:]):]
	for range le.Uint16(b[28:]) {
		size, start := int(le.Uint32(file)), int(le.Uint32(file[4:]))
		name, rest, ok := bytes.Cut(file[16:], []byte{0})
		if !ok || start+size > len(data) {
			return nil, errDamaged
		}
		out = append(out, File{string(name), data[start : start+size : start+size]})
		file = rest
	}
	return out, nil
}
