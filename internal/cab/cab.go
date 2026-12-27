// Package cab reads Windows cabinets, like the catalogue of the Media Creation Tool and the drivers
// of the Update Catalog, and writes some that are not packed.
// Formats: [MS-CAB] and [MS-PATCH] of Microsoft.
package cab

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"io"
	"slices"
)

const (
	frame = 32 << 10 // unpacked size of a data block, but the last
	// MaxSize is how much a cabinet can unpack to: all of it is in memory.
	MaxSize = 256 << 20
)

var (
	le         = binary.LittleEndian
	errDamaged = errors.New("damaged cabinet")
	errLarge   = errors.New("a cabinet that unpacks to more than 256 MB is not supported")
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

// entry is a file in the list of a cabinet.
type entry struct {
	name                string
	size, start, folder int
}

func list(b []byte) (out []entry, err error) {
	defer damaged(&err)
	if string(b[:4]) != "MSCF" {
		return nil, errors.New("not a cabinet")
	}
	file := b[le.Uint32(b[16:]):]
	for range le.Uint16(b[28:]) {
		name, rest, ok := bytes.Cut(file[16:], []byte{0})
		if !ok {
			return nil, errDamaged
		}
		out = append(out, entry{string(name), int(le.Uint32(file)), int(le.Uint32(file[4:])), int(le.Uint16(file[8:]))})
		file = rest
	}
	return out, nil
}

// damaged turns a panic into an error: an offset or a code that points outside.
func damaged(err *error) {
	if recover() != nil {
		*err = errDamaged
	}
}

// Names returns the names of the files in a cabinet, of which b needs to be only the beginning.
func Names(b []byte) (names []string, err error) {
	files, err := list(b)
	for _, f := range files {
		names = append(names, f.name)
	}
	return names, err
}

// Files returns the files in the cabinet b.
func Files(b []byte) (out []File, err error) {
	defer damaged(&err)
	b = slices.Clip(b) // nothing behind its end
	files, err := list(b)
	if err != nil {
		return nil, err
	}
	at, folderReserve, dataReserve := 36, 0, 0
	switch flags := le.Uint16(b[30:]); {
	case flags&3 != 0:
		return nil, errors.New("a cabinet in several parts is not supported")
	case flags&4 != 0:
		at, folderReserve, dataReserve = 40+int(le.Uint16(b[36:])), int(b[38]), int(b[39])
	}
	var folders [][]byte
	left := MaxSize
	for range le.Uint16(b[26:]) {
		data, err := unpack(b, b[at:], dataReserve, left)
		if err != nil {
			return nil, err
		}
		folders = append(folders, data)
		left -= len(data)
		at += 8 + folderReserve
	}
	for _, f := range files {
		out = append(out, File{f.name, folders[f.folder][f.start : f.start+f.size : f.start+f.size]})
	}
	return out, nil
}

// unpack returns the data of a folder of the cabinet b, at most limit bytes.
func unpack(b, folder []byte, reserve, limit int) ([]byte, error) {
	at, blocks, method := int(le.Uint32(folder)), int(le.Uint16(folder[4:])), le.Uint16(folder[6:])
	kind, window := method&15, uint(method>>8&31)
	if kind == 2 || kind > 3 || kind == 3 && (window < 15 || window > 21) {
		return nil, errors.New("only cabinets packed with LZX, MSZIP or not at all are supported")
	}
	var packed, out []byte
	total := 0
	for range blocks {
		n, size := int(le.Uint16(b[at+4:])), int(le.Uint16(b[at+6:]))
		if total += size; total > limit {
			return nil, errLarge
		}
		at += 8 + reserve
		block := b[at : at+n]
		at += n
		if kind != 1 {
			packed = append(packed, block...)
			continue
		}
		if string(block[:2]) != "CK" {
			return nil, errDamaged
		}
		start := len(out)
		out = append(out, make([]byte, size)...)
		if _, err := io.ReadFull(flate.NewReaderDict(bytes.NewReader(block[2:]), out[max(0, start-frame):start]), out[start:]); err != nil {
			return nil, errDamaged
		}
	}
	switch kind {
	case 0:
		return packed, nil
	case 1:
		return out, nil
	}
	return newLZX(packed, window).unpack(total), nil
}
