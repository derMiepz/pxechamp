package wim

import (
	"fmt"
	"io"
	"slices"
	"unicode/utf16"
)

// Drop takes the first n images out of the list of the file f, which w has open. Their contents stay in it: only the
// tables are written again, behind everything else, and the header at last. w is not valid afterwards.
func (w *WIM) Drop(n int, f io.WriterAt) error {
	if n < 1 || n >= len(w.Images) {
		return fmt.Errorf("can't take %d of %d images out", n, len(w.Images))
	}
	h, err := w.bytes(0, headerSize)
	if err != nil {
		return err
	}
	old, err := w.bytes(le.Uint64(h[56:]), le.Uint64(h[48:])&(1<<56-1))
	if err != nil {
		return err
	}
	var table []byte
	left := n // of the metadata, which is in the order of the images
	for e := range slices.Chunk(old[:len(old)/blobSize*blobSize], blobSize) {
		if e[7]&flagSolid == 0 && e[7]&flagMetadata != 0 && left > 0 {
			left--
			continue
		}
		table = append(table, e...)
	}
	text := "<WIM>"
	for i, m := range w.Images[n:] {
		text += fmt.Sprintf(`<IMAGE INDEX="%d">%s</IMAGE>`, i+1, m.inner)
	}
	xml := []byte{0xff, 0xfe}
	for _, u := range utf16.Encode([]rune(text + "</WIM>")) {
		xml = le.AppendUint16(xml, u)
	}
	if _, err := f.WriteAt(slices.Concat(table, xml), w.size); err != nil {
		return err
	}
	le.PutUint32(h[44:], uint32(len(w.Images)-n))
	copy(h[48:], resourceHeader(w.size, int64(len(table)), int64(len(table)), flagMetadata))
	copy(h[72:], resourceHeader(w.size+int64(len(table)), int64(len(xml)), int64(len(xml)), flagMetadata))
	clear(h[96:148]) // what to boot, and the checksums of the whole file, which are optional
	_, err = f.WriteAt(h, 0)
	return err
}
