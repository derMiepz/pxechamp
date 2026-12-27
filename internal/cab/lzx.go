package cab

const (
	minMatch   = 2
	lengthSyms = 249
	maxCode    = 16 // bits
)

// lzx unpacks LZX. It panics on damaged data; First recovers.
type lzx struct {
	in   []byte // 16-bit words, the highest bit first
	bits uint64 // the next n bits, at the low end
	n    uint

	base, extra  []int // of each slot of match offsets
	main, length []uint8
	r            [3]int // the last offsets
}

func newLZX(in []byte, window uint) *lzx {
	z := &lzx{in: in, length: make([]uint8, lengthSyms), r: [3]int{1, 1, 1}}
	for base, slot := 0, 0; base < 1<<window; slot++ {
		extra := min(max(slot/2-1, 0), 17)
		z.base, z.extra = append(z.base, base), append(z.extra, extra)
		base += 1 << extra
	}
	z.main = make([]uint8, 256+8*len(z.base))
	return z
}

func (z *lzx) need(n uint) {
	for z.n < n {
		var w uint16
		if len(z.in) >= 2 { // zeros behind the end: what they unpack to has a limit
			w, z.in = le.Uint16(z.in), z.in[2:]
		}
		z.bits, z.n = z.bits<<16|uint64(w), z.n+16
	}
}

func (z *lzx) get(n int) int {
	z.need(uint(n))
	z.n -= uint(n)
	return int(z.bits >> z.n & (1<<n - 1))
}

// code is a canonical Huffman code: the symbols in the order of their codes.
type code struct {
	count [maxCode + 1]int
	syms  []int
}

func newCode(lengths []uint8) *code {
	c := &code{}
	for l := 1; l <= maxCode; l++ {
		for sym, have := range lengths {
			if int(have) == l {
				c.count[l]++
				c.syms = append(c.syms, sym)
			}
		}
	}
	return c
}

func (z *lzx) sym(c *code) int {
	code, first, place := 0, 0, 0
	for l := 1; l <= maxCode; l++ {
		code = code<<1 | z.get(1)
		first <<= 1
		if code-first < c.count[l] {
			return c.syms[place+code-first]
		}
		place += c.count[l]
		first += c.count[l]
	}
	panic(errDamaged)
}

// lengths reads code lengths, given as the difference to those of the block before.
func (z *lzx) lengths(l []uint8) {
	pre := make([]uint8, 20)
	for i := range pre {
		pre[i] = uint8(z.get(4))
	}
	c := newCode(pre)
	for i := 0; i < len(l); {
		run, s := 1, z.sym(c)
		set := func(s int) uint8 { return uint8((int(l[i]) - s + 17) % 17) }
		var v uint8
		switch s {
		case 17:
			run = 4 + z.get(4)
		case 18:
			run = 20 + z.get(5)
		case 19:
			run = 4 + z.get(1)
			v = set(z.sym(c))
		default:
			v = set(s)
		}
		for range run {
			l[i] = v
			i++
		}
	}
}

func (z *lzx) unpack(size int) []byte {
	out := make([]byte, 0, size)
	calls := 0 // the size of the "program" whose x86 calls were changed
	if z.get(1) == 1 {
		calls = z.get(16)<<16 | z.get(16)
	}
	kind, left := 0, 0
	var mainCode, lengthCode, aligned *code
	for len(out) < size {
		end := min(len(out)+frame, size)
		for len(out) < end {
			if left == 0 {
				kind, left = z.get(3), z.get(24)
				switch kind {
				case 1, 2:
					if kind == 2 {
						l := make([]uint8, 8)
						for i := range l {
							l[i] = uint8(z.get(3))
						}
						aligned = newCode(l)
					}
					z.lengths(z.main[:256])
					z.lengths(z.main[256:])
					z.lengths(z.length)
					mainCode, lengthCode = newCode(z.main), newCode(z.length)
				default: // 3 is not packed: a cabinet of text has none
					panic(errDamaged)
				}
			}
			s := z.sym(mainCode)
			if s < 256 {
				out = append(out, byte(s))
				left--
				continue
			}
			n, slot := (s-256)&7, (s-256)>>3
			if n == 7 {
				n += z.sym(lengthCode)
			}
			n += minMatch
			if slot < 3 {
				z.r[0], z.r[slot] = z.r[slot], z.r[0]
			} else {
				offset, extra := z.base[slot]-2, z.extra[slot]
				if kind == 2 && extra >= 3 {
					offset += z.get(extra-3) << 3
					offset += z.sym(aligned)
				} else {
					offset += z.get(extra)
				}
				z.r = [3]int{offset, z.r[0], z.r[1]}
			}
			for range n {
				out = append(out, out[len(out)-z.r[0]])
			}
			left -= n
		}
		if len(out) > end || left < 0 {
			panic(errDamaged)
		}
		z.n -= z.n % 16 // the next frame starts with a new word
	}
	if calls > 0 {
		for at := 0; at < size; at += frame {
			undoCalls(out[at:min(at+frame, size)], at, calls)
		}
	}
	return out
}

// undoCalls turns the absolute targets behind bytes 0xE8 back into relative ones. The packer
// changes them in every file, programs or not.
func undoCalls(b []byte, at, size int) {
	for i := 0; i < len(b)-10; i++ {
		if b[i] != 0xe8 {
			continue
		}
		pos, to := at+i, int(int32(le.Uint32(b[i+1:])))
		if to >= -pos && to < size {
			if to >= 0 {
				to -= pos
			} else {
				to += size
			}
			le.PutUint32(b[i+1:], uint32(to))
		}
		i += 4
	}
}
