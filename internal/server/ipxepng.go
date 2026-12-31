package server

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"slices"
)

// encodePNG makes a PNG of img that iPXE can read. Without compression it always can.
func encodePNG(img image.Image) ([]byte, error) {
	var b bytes.Buffer
	for _, level := range []png.CompressionLevel{png.DefaultCompression, png.BestCompression, png.BestSpeed, png.NoCompression} {
		b.Reset()
		if err := (&png.Encoder{CompressionLevel: level}).Encode(&b, img); err != nil || ipxeReads(b.Bytes()) {
			return b.Bytes(), err
		}
	}
	return b.Bytes(), nil
}

// ipxeReads tells whether iPXE can unpack pic, a whole PNG. It refuses a Huffman code that does not use all its bits;
// the standard allows that where a block has only one distance, and image/png writes such blocks (RFC 1951, 3.2.7).
func ipxeReads(pic []byte) bool {
	var data []byte
	for p := 8; p < len(pic); {
		n := int(binary.BigEndian.Uint32(pic[p:]))
		if string(pic[p+4:p+8]) == "IDAT" {
			data = append(data, pic[p+8:p+8+n]...)
		}
		p += 12 + n
	}
	pos := 16 // after the header of zlib
	take := func(n int) (v int) {
		for i := range n {
			v |= int(data[pos/8]>>(pos%8)&1) << i
			pos++
		}
		return v
	}
	for last := 0; last == 0; {
		last = take(1)
		var lit, dist huffman
		switch take(2) {
		case 0:
			pos = (pos + 7) / 8 * 8
			pos += 16 + 8*take(16)
			continue
		case 1:
			l := slices.Concat(slices.Repeat([]int{8}, 144), slices.Repeat([]int{9}, 112), slices.Repeat([]int{7}, 24), slices.Repeat([]int{8}, 8))
			lit, _ = newHuffman(l)
			dist, _ = newHuffman(slices.Repeat([]int{5}, 32))
		case 2:
			lits, dists, n := take(5)+257, take(5)+1, take(4)+4
			l := make([]int, 19)
			for _, i := range []int{16, 17, 18, 0, 8, 7, 9, 6, 10, 5, 11, 4, 12, 3, 13, 2, 14, 1, 15}[:n] {
				l[i] = take(3)
			}
			lengths, ok := newHuffman(l)
			if !ok {
				return false
			}
			for l = l[:0]; len(l) < lits+dists; {
				switch s := lengths.next(take); s {
				case 16:
					l = append(l, slices.Repeat(l[len(l)-1:], 3+take(2))...)
				case 17:
					l = append(l, make([]int, 3+take(3))...)
				case 18:
					l = append(l, make([]int, 11+take(7))...)
				default:
					l = append(l, s)
				}
			}
			var ok2 bool
			lit, ok = newHuffman(l[:lits])
			dist, ok2 = newHuffman(l[lits:])
			if !ok || !ok2 && dists > 1 { // iPXE knows the case of only the first distance
				return false
			}
		}
		for s := lit.next(take); s != 256; s = lit.next(take) {
			if s > 264 && s < 285 {
				pos += (s - 261) / 4
			}
			if s > 256 {
				pos += max(0, dist.next(take)/2-1)
			}
		}
	}
	return true
}

// huffman has the symbols in the order of their codes, and how many codes there are of each length.
type huffman struct {
	count   [16]int
	symbols []int
}

// newHuffman also tells whether the code uses all its bits.
func newHuffman(lengths []int) (h huffman, complete bool) {
	used := 0
	for n := 1; n < 16; n++ {
		for s, l := range lengths {
			if l == n {
				h.count[n]++
				h.symbols = append(h.symbols, s)
				used += 1 << (15 - n)
			}
		}
	}
	return h, used == 1<<15
}

func (h *huffman) next(take func(int) int) int {
	code, first, index := 0, 0, 0
	for n := 1; n < 16; n++ {
		code |= take(1)
		if code-first < h.count[n] {
			return h.symbols[index+code-first]
		}
		index += h.count[n]
		first = (first + h.count[n]) << 1
		code <<= 1
	}
	return 256
}
