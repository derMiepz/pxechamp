package server

import (
	"bytes"
	"image"
	"image/color/palette"
	"image/png"
	"math/rand/v2"
	"testing"
)

// TestEncodePNG: a picture with a single repeat in it has a single distance, which iPXE refuses. This one at every level.
func TestEncodePNG(t *testing.T) {
	img := image.NewPaletted(image.Rect(0, 0, 1000, 1), palette.Plan9)
	random := rand.New(rand.NewPCG(1, 1))
	for x := range img.Pix {
		img.Pix[x] = uint8(random.IntN(60))
	}
	copy(img.Pix[500:], img.Pix[:100])
	var b bytes.Buffer
	png.Encode(&b, img)
	if ipxeReads(b.Bytes()) {
		t.Fatal("this picture was meant to be one that iPXE refuses")
	}
	got, err := encodePNG(img)
	if err != nil || !ipxeReads(got) {
		t.Fatalf("iPXE refuses the packed picture, too (%v)", err)
	}
	if same, err := png.Decode(bytes.NewReader(got)); err != nil || !bytes.Equal(same.(*image.Paletted).Pix, img.Pix) {
		t.Errorf("another picture after packing: %v", err)
	}
	for _, name := range builtinSplash {
		if !ipxeReads(builtinPic(name)) {
			t.Errorf("iPXE refuses %s", name)
		}
	}
}
