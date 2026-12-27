package server

import (
	"math/rand/v2"
	"testing"

	"github.com/wubbl0rz/pxechamp/internal/pack"
)

// TestPack: the tiles of Windows Setup (internal/pack) are as those of watcher/picture.c.
func TestPack(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		w, h, stride := 1+rnd.IntN(tile), 1+rnd.IntN(tile), tile+rnd.IntN(9)
		pix := make([]uint32, stride*h)
		scribble(rnd, pix, stride, h)
		b := pack.Tile(nil, pix, w, h, stride)
		got, err := unpack(b, w, h)
		if err != nil || !fills(b, w, w*h) {
			t.Fatalf("%dx%d: %v", w, h, err)
		}
		for i := range w * h {
			p := pix[i/w*stride+i%w]
			if [3]byte(got[4*i:]) != [3]byte{byte(p >> 16), byte(p >> 8), byte(p)} {
				t.Fatalf("%dx%d: pixel %d is %x, not %06x", w, h, i, got[4*i:][:4], p)
			}
		}
	}
}
