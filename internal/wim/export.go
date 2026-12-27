package wim

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"sync"
	"unicode/utf16"
)

const (
	exportChunk = 32 << 10 // the only size that boot loaders read
	exportBatch = 32       // chunks that are packed at the same time
)

// Size returns the bytes that Extract and Export read for an image.
func (w *WIM) Size(image int) (size int64, err error) {
	metadata, err := w.readMetadata(image)
	if err != nil {
		return 0, err
	}
	list, err := entries(metadata)
	if err != nil {
		return 0, err
	}
	blobs, err := w.contents(list)
	for _, b := range blobs {
		size += b.size
	}
	return size, err
}

// Export writes one image as a WIM file of its own that can be booted (boot.wim). It is
// packed with XPRESS, which every boot loader for Windows reads.
func (w *WIM) Export(image int, out io.WriterAt) error {
	metadata, err := w.readMetadata(image)
	if err != nil {
		return err
	}
	list, err := entries(metadata)
	if err != nil {
		return err
	}
	blobs, err := w.contents(list)
	if err != nil {
		return err
	}
	refs := map[hash]uint32{}
	for _, e := range list {
		for _, h := range e.streams {
			refs[h]++
		}
	}

	p := &packer{}
	var table []byte
	pos := int64(headerSize)
	entry := func(offset, packed, size int64, flags byte, refs uint32, h hash) []byte {
		header := resourceHeader(offset, packed, size, flags)
		table = append(table, header...)
		table = le.AppendUint16(table, 1) // part
		table = le.AppendUint32(table, refs)
		table = append(table, h[:]...)
		return header
	}
	add := func(flags byte, h hash, refs uint32, r io.Reader, size int64) ([]byte, error) {
		packed, err := p.writeResource(out, pos, r, size)
		if err != nil {
			return nil, err
		}
		if packed < size {
			flags |= flagCompressed
		}
		header := entry(pos, packed, size, flags, refs, h)
		pos += packed
		return header, nil
	}
	var again []blob // large ones that do not get smaller: stored as they are
	err = w.read(blobs, func(b blob, r io.Reader) error {
		_, err := add(0, b.hash, refs[b.hash], r, b.size)
		if err == errNotSmaller {
			again = append(again, b)
			return nil
		}
		return err
	})
	if err != nil {
		return err
	}
	err = w.read(again, func(b blob, r io.Reader) error {
		if _, err := io.Copy(io.NewOffsetWriter(out, pos), r); err != nil {
			return err
		}
		entry(pos, b.size, b.size, 0, refs[b.hash], b.hash)
		pos += b.size
		return nil
	})
	if err != nil {
		return err
	}
	m := w.Images[image-1]
	boot, err := add(flagMetadata, m.metadata.hash, 1, bytes.NewReader(metadata), int64(len(metadata)))
	if err != nil {
		return err
	}

	info := fmt.Sprintf(`<WIM><TOTALBYTES>%d</TOTALBYTES><IMAGE INDEX="1">%s</IMAGE></WIM>`, pos+int64(len(table)), m.inner)
	xml := []byte{0xff, 0xfe}
	for _, u := range utf16.Encode([]rune(info)) {
		xml = le.AppendUint16(xml, u)
	}
	h := append([]byte(magic), make([]byte, 16)...)
	le.PutUint32(h[8:], headerSize)
	le.PutUint32(h[12:], 0x10d00)          // version
	le.PutUint32(h[16:], 0x2|0x80|0x20000) // packed, links made relative, XPRESS
	le.PutUint32(h[20:], exportChunk)
	guid := make([]byte, 16)
	rand.Read(guid)
	h = append(h, guid...)
	h = append(h, 1, 0, 1, 0, 1, 0, 0, 0) // part 1 of 1, one image
	h = append(h, resourceHeader(pos, int64(len(table)), int64(len(table)), flagMetadata)...)
	h = append(h, resourceHeader(pos+int64(len(table)), int64(len(xml)), int64(len(xml)), flagMetadata)...)
	h = append(h, boot...)
	h = le.AppendUint32(h, 1) // the image to boot
	h = append(h, make([]byte, headerSize-len(h))...)
	if _, err := out.WriteAt(append(table, xml...), pos); err != nil {
		return err
	}
	_, err = out.WriteAt(h, 0)
	return err
}

func resourceHeader(offset, packed, size int64, flags byte) []byte {
	b := le.AppendUint64(nil, uint64(packed)|uint64(flags)<<56)
	b = le.AppendUint64(b, uint64(offset))
	return le.AppendUint64(b, uint64(size))
}

// packer holds the memory for packing a batch.
type packer struct {
	encoders [exportBatch]xpressEncoder
	in, out  []byte
}

var errNotSmaller = errors.New("packing does not make it smaller")

// writeResource packs r in chunks and returns the size in the file; when that is size, the
// data is stored as it is. That only works for data that fits into one batch: for more it
// returns errNotSmaller.
func (p *packer) writeResource(out io.WriterAt, start int64, r io.Reader, size int64) (int64, error) {
	if size == 0 {
		return 0, nil
	}
	chunks := (size + exportChunk - 1) / exportChunk
	width := int64(4)
	if size >= 1<<32 {
		width = 8
	}
	offsets := make([]byte, 0, (chunks-1)*width)
	data := start + (chunks-1)*width
	pos := data
	buf := resize(&p.in, min(size, exportBatch*exportChunk))
	for done := int64(0); done < size; {
		n := min(size-done, int64(len(buf)))
		if _, err := io.ReadFull(r, buf[:n]); err != nil {
			return 0, err
		}
		var packed [exportBatch][]byte
		var wg sync.WaitGroup
		for i := range (n + exportChunk - 1) / exportChunk {
			wg.Go(func() {
				chunk := buf[i*exportChunk : min((i+1)*exportChunk, n)]
				if packed[i] = p.encoders[i].encode(chunk); packed[i] == nil {
					packed[i] = chunk
				}
			})
		}
		wg.Wait()
		batch := p.out[:0]
		for i := range (n + exportChunk - 1) / exportChunk {
			if done > 0 || i > 0 {
				at := uint64(pos - data + int64(len(batch)))
				if width == 4 {
					offsets = le.AppendUint32(offsets, uint32(at))
				} else {
					offsets = le.AppendUint64(offsets, at)
				}
			}
			batch = append(batch, packed[i]...)
		}
		p.out = batch
		if _, err := out.WriteAt(batch, pos); err != nil {
			return 0, err
		}
		pos += int64(len(batch))
		done += n
	}
	if pos-start >= size {
		if size > int64(len(buf)) {
			return 0, errNotSmaller
		}
		_, err := out.WriteAt(buf, start)
		return size, err
	}
	_, err := out.WriteAt(offsets, start)
	return pos - start, err
}
