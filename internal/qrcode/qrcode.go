// Package qrcode draws QR codes, as a picture and as text.
package qrcode

import (
	"image"
	"image/draw"
	"strings"

	"rsc.io/qr"
)

// Draw draws the code of text in black onto the light card, as wide as that is, at its upper end.
func Draw(to draw.Image, card image.Rectangle, text string) error {
	code, err := qr.Encode(text, qr.L)
	if err != nil {
		return err
	}
	width := card.Dx()
	dot := width / (code.Size + 8) // 4 light modules on each side
	at := card.Min.Add(image.Pt(1, 1).Mul((width - code.Size*dot) / 2))
	for y := range code.Size {
		for x := range code.Size {
			if code.Black(x, y) {
				draw.Draw(to, image.Rect(0, 0, dot, dot).Add(at).Add(image.Pt(x, y).Mul(dot)), image.Black, image.Point{}, draw.Src)
			}
		}
	}
	return nil
}

// Text is a QR code for a text console, two modules per character. It is meant for light text on a
// dark ground: the blocks are the light modules, with the quiet zone of 4 around them.
func Text(text string) (string, error) {
	code, err := qr.Encode(text, qr.L)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for y := -4; y < code.Size+4; y += 2 {
		for x := -4; x < code.Size+4; x++ {
			switch top, bottom := code.Black(x, y), code.Black(x, y+1); {
			case top && bottom:
				b.WriteByte(' ')
			case top:
				b.WriteString("▄")
			case bottom:
				b.WriteString("▀")
			default:
				b.WriteString("█")
			}
		}
		b.WriteByte('\n')
	}
	return b.String(), nil
}
