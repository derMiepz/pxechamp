package server

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"slices"
)

// The picture of a graphical screen as watcher/picture.c and jpeg.c pack it: PXEChamp keeps the newest runs of
// tiles without unpacking them, web/src/lib/tiles.js does that. A run that a newer one covers in part stays until
// nothing of it shows; browsers draw them in the order in which they came.

// run is some tiles side by side.
type run struct {
	w, h, x, y, tiles int    // w, h: of the whole picture
	data              []byte // as the browser gets it: the number of the first tile, how many, pack(); or 0, the size, jpeg()
	seq, shown        int    // shown: how many of its tiles no newer one covers
}

// tiles is the newest state of a picture. seq goes up with each run, also when the size changes.
type tiles struct {
	w, h, seq, size int
	at              []*run // which one shows each tile
}

const runHead = 3

// readRun reads what follows the header of a frame with n tiles, and checks it. kind: P as pack() writes them, J one as JPEG.
func readRun(r io.Reader, kind byte, n, w, h, x, y int) (*run, error) {
	if w < 1 || h < 1 || w*h > maxPixels {
		return nil, fmt.Errorf("a picture of %dx%d", w, h)
	}
	area := image.Rect(x*tile, y*tile, (x+n)*tile, (y+1)*tile).Intersect(image.Rect(0, 0, w, h))
	var size uint32
	if err := binary.Read(r, binary.LittleEndian, &size); err != nil {
		return nil, err
	}
	if n < 1 || n > 255 || area.Empty() || (x+n-1)*tile >= w || kind == 'J' && n != 1 || int64(size) > int64(4*area.Dx()*area.Dy()) {
		return nil, errors.New("not a tile")
	}
	b := make([]byte, runHead+size)
	binary.LittleEndian.PutUint16(b, uint16(y*across(w)+x))
	b[2] = byte(n)
	if _, err := io.ReadFull(r, b[runHead:]); err != nil {
		return nil, err
	}
	if kind == 'J' {
		b = slices.Insert(b, runHead, byte(size), byte(size>>8))
		b[2] = 0
	}
	if kind == 'J' && !isScan(b[runHead+2:]) || kind != 'J' && !fills(b[runHead:], area.Dx(), area.Dx()*area.Dy()) {
		return nil, errors.New("a broken tile")
	}
	return &run{w: w, h: h, x: x, y: y, tiles: n, data: b}, nil
}

func across(w int) int { return (w + tile - 1) / tile }

// isScan says whether b can stand between the head and the end that the browser puts around it: no marker is in it,
// so nothing in it can say another size or begin another picture. Wrong pixels are all that is left.
func isScan(b []byte) bool {
	for i, c := range b {
		if c == 0xff && (i+1 == len(b) || b[i+1] != 0) {
			return false
		}
	}
	return len(b) > 0
}

// codeSize is how long a code of pack() is that stands for one pixel, 0: it stands for many.
var codeSize = func() (size [256]uint8) {
	for c := range size {
		switch {
		case c == 0xea:
			size[c] = 4
		case c >= 0x80:
			size[c] = 1
		case c >= 0x20 && c < 0x40:
			size[c] = 2
		}
	}
	return
}()

// fills says whether b, as pack() in watcher/picture.c writes it, is exactly all pixels in lines of w.
func fills(b []byte, w, all int) bool {
	i, n := 0, 0
	for i < len(b) && n < all {
		c := b[i]
		if size := codeSize[c]; size > 0 {
			i, n = i+int(size), n+1
			continue
		}
		most := 31
		if c >= 0x40 {
			most = 63
		}
		k := int(c)&most + 1
		if i++; k > most {
			if i+2 > len(b) {
				return false
			}
			k = int(binary.LittleEndian.Uint16(b[i:]))
			i += 2
		}
		if k == 0 || c < 0x20 && n < w {
			return false
		}
		n += k
	}
	return i == len(b) && n == all
}

// put takes r in. An error: the machine sends more than any picture needs.
func (t *tiles) put(r *run) error {
	if t.w != r.w || t.h != r.h {
		*t = tiles{w: r.w, h: r.h, seq: t.seq, at: make([]*run, across(r.w)*across(r.h))}
	}
	t.seq++
	r.seq, r.shown = t.seq, r.tiles
	t.size += len(r.data)
	for i := range r.tiles {
		at := &t.at[r.y*across(t.w)+r.x+i]
		if old := *at; old != nil {
			if old.shown--; old.shown == 0 {
				t.size -= len(old.data)
			}
		}
		*at = r
	}
	if t.size > 4*t.w*t.h+(runHead+2)*len(t.at) {
		return errors.New("too many tiles")
	}
	return nil
}

// since returns the message for a browser that has all up to seq (0: nothing), and what it has then.
// nil: there is nothing new.
func (t *tiles) since(seq int) ([]byte, int) {
	var runs []*run
	for _, r := range t.at {
		if r != nil && r.seq > seq {
			runs = append(runs, r)
		}
	}
	if runs == nil {
		return nil, seq
	}
	slices.SortFunc(runs, func(a, b *run) int { return a.seq - b.seq })
	size := 4
	runs = slices.Compact(runs)
	for _, r := range runs {
		size += len(r.data)
	}
	b := make([]byte, 0, size)
	b = binary.LittleEndian.AppendUint16(b, uint16(t.w))
	b = binary.LittleEndian.AppendUint16(b, uint16(t.h))
	for _, r := range runs {
		b = append(b, r.data...)
	}
	return b, t.seq
}
