// Package pack writes tiles as pack() in watcher/picture.c does; what the codes mean is there.
package pack

// Tile appends the pixels p (0xRRGGBB, the top byte does not count), w in a row, rows stride apart, h rows, to o.
func Tile(o []byte, p []uint32, w, h, stride int) []byte {
	var seen [64]uint32
	var last uint32
	at := func(i int) uint32 { return p[i/w*stride+i%w] & 0xffffff }
	for n, all, k := 0, w*h, 0; n < all; n += k {
		v := at(n)
		up, same := 0, 0
		for n >= w && n+up < all && at(n+up) == at(n+up-w) {
			up++
		}
		for n+same < all && at(n+same) == last {
			same++
		}
		if k = max(up, same); k > 0 {
			most, code := 63, byte(0x40)
			if up > same {
				most, code = 31, 0
			}
			if k <= most {
				o = append(o, code|byte(k-1))
			} else {
				o = append(o, code|byte(most), byte(k), byte(k>>8))
			}
			last = at(n + k - 1)
			continue
		}
		k = 1
		hash := v * 0x9e3779b1 >> 26
		r, g, b := int8(v>>16-last>>16), int8(v>>8-last>>8), int8(v-last)
		rg, bg := r-g, b-g
		switch {
		case seen[hash] == v:
			o = append(o, 0x80|byte(hash))
		case r >= -2 && r < 2 && g >= -2 && g < 2 && b >= -2 && b < 2:
			o = append(o, 0xc0|byte(r+2)<<4|byte(g+2)<<2|byte(b+2))
		case g >= -16 && g < 16 && rg >= -8 && rg < 8 && bg >= -8 && bg < 8:
			o = append(o, 0x20|byte(g+16), byte(rg+8)<<4|byte(bg+8))
		default:
			o = append(o, 0xea, byte(v>>16), byte(v>>8), byte(v))
		}
		seen[hash], last = v, v
	}
	return o
}
