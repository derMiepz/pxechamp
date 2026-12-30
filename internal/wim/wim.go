// Package wim reads the ESD file of the Windows Media Creation Tool (a WIM file packed with
// LZMS) and takes out what a network boot needs: the files of an image, and an image as a
// boot.wim. Every file is checked against its SHA-1 in the WIM.
package wim

import (
	"crypto/sha1"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"unicode/utf16"
)

const (
	headerSize = 208
	blobSize   = 50 // of an entry in the blob table

	flagMetadata   = 0x02
	flagCompressed = 0x04
	flagSolid      = 0x10
	solidMagic     = 1 << 32 // the "size" of a solid resource in the blob table

	maxChunk = 64 << 20 // what Microsoft uses for ESD files
	maxTable = 32 << 20 // 600,000 files
	maxMeta  = 256 << 20
)

var (
	magic   = "MSWIM\x00\x00\x00"
	le      = binary.LittleEndian
	utf16le = func(b []byte) string {
		u := make([]uint16, len(b)/2)
		for i := range u {
			u[i] = le.Uint16(b[2*i:])
		}
		return string(utf16.Decode(u))
	}
)

// decoders by the number of the compression in a solid resource.
var decoders = map[uint32]func(dst, src []byte) error{3: lzmsDecode}

type hash = [sha1.Size]byte

// WIM is an open WIM or ESD file.
type WIM struct {
	Images []Image
	// Progress is called while Extract and Export read, with the bytes of file contents. An
	// error stops them.
	Progress func(done, total int64) error

	r     io.ReaderAt
	size  int64
	blobs map[hash]blob
}

// Image is one of the images in the file; the first has index 1.
type Image struct {
	Index    int    `xml:"INDEX,attr"`
	Name     string `xml:"NAME"`
	Display  string `xml:"DISPLAYNAME"` // what setup shows
	Edition  string `xml:"WINDOWS>EDITIONID"`
	Type     string `xml:"WINDOWS>INSTALLATIONTYPE"` // Client, Server, Server Core or WindowsPE
	Arch     int    `xml:"WINDOWS>ARCH"`             // 0: 32 bit, 9: 64 bit, 12: ARM
	Build    int    `xml:"WINDOWS>VERSION>BUILD"`
	Language string `xml:"WINDOWS>LANGUAGES>DEFAULT"`
	inner    string // its XML
	metadata blob
}

// resource is a packed piece of the file. A solid one holds many blobs.
type resource struct {
	offset, size int64 // in the file
	unpacked     int64
	chunk        int64   // unpacked size of its chunks
	format       uint32  // 0: not packed
	chunks       []int64 // where they start in the file, and the end; read when needed
	solid        bool
}

// blob is the content of a file, or the metadata of an image.
type blob struct {
	hash   hash
	res    *resource
	offset int64 // in the unpacked resource
	size   int64
}

func damaged(what string) error { return errors.New("damaged WIM file: " + what) }

// Open reads the tables of a WIM file.
func Open(r io.ReaderAt, size int64) (*WIM, error) {
	w := &WIM{r: r, size: size, blobs: map[hash]blob{}}
	h, err := w.bytes(0, headerSize)
	if err != nil || string(h[:8]) != magic {
		return nil, errors.New("not a WIM file")
	}
	if le.Uint16(h[42:]) != 1 {
		return nil, errors.New("split WIM files are not supported")
	}
	flags, chunk := le.Uint32(h[16:]), int64(le.Uint32(h[20:]))
	format := uint32(0)
	for i, f := range []uint32{0x20000, 0x40000, 0x80000} { // XPRESS, LZX, LZMS
		if flags&f != 0 {
			format = uint32(i + 1)
		}
	}
	table, err := w.bytes(le.Uint64(h[56:]), le.Uint64(h[48:])&(1<<56-1))
	if err != nil || h[55]&flagCompressed != 0 {
		return nil, damaged("blob table")
	}
	metadata, err := w.readTable(table, chunk, format)
	if err != nil {
		return nil, err
	}

	b, err := w.bytes(le.Uint64(h[80:]), le.Uint64(h[72:])&(1<<56-1))
	if err != nil || len(b) < 2 || h[79]&flagCompressed != 0 {
		return nil, damaged("XML data")
	}
	var info struct {
		Images []struct {
			Image
			Inner string `xml:",innerxml"`
		} `xml:"IMAGE"`
	}
	if err := xml.Unmarshal([]byte(utf16le(b[2:])), &info); err != nil {
		return nil, fmt.Errorf("damaged WIM file: XML data: %w", err)
	}
	if len(info.Images) != len(metadata) {
		return nil, damaged("number of images")
	}
	for i, m := range info.Images {
		if m.Index != i+1 {
			return nil, damaged("order of images")
		}
		m.inner, m.metadata = m.Inner, metadata[i]
		w.Images = append(w.Images, m.Image)
	}
	return w, nil
}

// readTable fills w.blobs and returns the metadata blobs, one for each image. Neighbouring
// solid resources count as one: the offset of a blob goes on from one to the next.
func (w *WIM) readTable(table []byte, chunk int64, format uint32) (metadata []blob, err error) {
	var solid []*resource
	var solidBlobs []blob
	flush := func() error {
		for _, b := range solidBlobs {
			i := 0
			for i < len(solid) && b.offset >= solid[i].unpacked {
				b.offset -= solid[i].unpacked
				i++
			}
			if i == len(solid) || b.size > solid[i].unpacked-b.offset {
				return damaged("place of a file")
			}
			b.res = solid[i]
			w.blobs[b.hash] = b
		}
		solid, solidBlobs = nil, nil
		return nil
	}
	for ; len(table) >= blobSize; table = table[blobSize:] {
		flags := table[7]
		size := int64(le.Uint64(table) & (1<<56 - 1))
		offset, unpacked := int64(le.Uint64(table[8:])), int64(le.Uint64(table[16:]))
		b := blob{hash: hash(table[30:50])}
		switch {
		case flags&flagSolid == 0:
			if err := flush(); err != nil {
				return nil, err
			}
			b.res = &resource{offset: offset, size: size, unpacked: unpacked, chunk: chunk}
			if flags&flagCompressed != 0 {
				b.res.format = format
			}
			b.size = unpacked
			if err := w.check(b.res); err != nil {
				return nil, err
			}
			if flags&flagMetadata != 0 {
				metadata = append(metadata, b)
			} else {
				w.blobs[b.hash] = b
			}
		case unpacked == solidMagic:
			h, err := w.bytes(uint64(offset), 16)
			if err != nil {
				return nil, err
			}
			res := &resource{offset: offset, size: size, solid: true,
				unpacked: int64(le.Uint64(h)), chunk: int64(le.Uint32(h[8:])), format: le.Uint32(h[12:])}
			if err := w.check(res); err != nil {
				return nil, err
			}
			solid = append(solid, res)
		default:
			if offset < 0 {
				return nil, damaged("place of a file")
			}
			b.offset, b.size = offset, size
			solidBlobs = append(solidBlobs, b)
		}
	}
	return metadata, flush()
}

func (w *WIM) check(r *resource) error {
	switch {
	case r.offset < 0 || r.size > w.size || r.offset > w.size-r.size || r.unpacked < 0:
		return damaged("place of a resource")
	case r.format == 0 && (r.solid || r.size != r.unpacked):
		return damaged("size of a resource")
	case r.format != 0 && (r.chunk < 1 || r.chunk > maxChunk):
		return damaged("chunk size")
	}
	if r.format == 0 {
		r.chunk = 1 << 20
	}
	return nil
}

func (w *WIM) bytes(offset, size uint64) ([]byte, error) {
	if size > maxTable || offset > uint64(w.size) || size > uint64(w.size)-offset {
		return nil, damaged("a table is outside of the file")
	}
	b := make([]byte, size)
	_, err := io.ReadFull(io.NewSectionReader(w.r, int64(offset), int64(size)), b)
	return b, err
}

// readChunks fills r.chunks. A solid resource starts with a header of 16 bytes and the packed
// sizes; any other one with the offsets of the second and later chunks.
func (w *WIM) readChunks(r *resource) error {
	if r.chunks != nil {
		return nil
	}
	n := r.unpacked / r.chunk
	if r.unpacked%r.chunk != 0 {
		n++
	}
	if r.format == 0 {
		for i := range n {
			r.chunks = append(r.chunks, r.offset+i*r.chunk)
		}
		r.chunks = append(r.chunks, r.offset+r.size)
		return nil
	}
	start, count, width := r.offset, n-1, int64(4)
	if r.solid {
		start, count = start+16, n
	} else if r.unpacked >= 1<<32 {
		width = 8
	}
	if n < 1 || count > r.size/width {
		return damaged("chunk table")
	}
	b, err := w.bytes(uint64(start), uint64(count*width))
	if err != nil {
		return err
	}
	pos := start + count*width
	chunks := []int64{pos}
	for i := range count {
		switch {
		case r.solid:
			chunks = append(chunks, chunks[i]+int64(le.Uint32(b[4*i:])))
		case width == 4:
			chunks = append(chunks, pos+int64(le.Uint32(b[4*i:])))
		default:
			chunks = append(chunks, pos+int64(le.Uint64(b[8*i:])))
		}
	}
	end := r.offset + r.size
	if !r.solid {
		chunks = append(chunks, end)
	}
	for i := range n {
		if chunks[i+1] <= chunks[i] || chunks[i+1] > end {
			return damaged("chunk table")
		}
	}
	r.chunks = chunks
	return nil
}

// buffers are used again for the next chunk: they are large.
type buffers struct{ packed, unpacked []byte }

func resize(b *[]byte, size int64) []byte {
	if int64(cap(*b)) < size {
		*b = make([]byte, size, size+size/8)
	}
	return (*b)[:size]
}

// readChunk unpacks chunk i of r. The result is valid until buf is used again.
func (w *WIM) readChunk(r *resource, i int64, buf *buffers) ([]byte, error) {
	dst := resize(&buf.unpacked, min(r.chunk, r.unpacked-i*r.chunk))
	packed := r.chunks[i+1] - r.chunks[i]
	if packed > int64(len(dst)) {
		return nil, damaged("chunk size")
	}
	src := dst
	if packed < int64(len(dst)) {
		src = resize(&buf.packed, packed)
	}
	if _, err := io.ReadFull(io.NewSectionReader(w.r, r.chunks[i], packed), src); err != nil {
		return nil, err
	}
	if packed == int64(len(dst)) { // stored as it is
		return dst, nil
	}
	decode := decoders[r.format]
	if decode == nil {
		return nil, fmt.Errorf("compression %d of WIM files is not supported", r.format)
	}
	return dst, decode(dst, src)
}
