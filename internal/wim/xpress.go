package wim

import (
	"encoding/binary"
	"slices"
)

// xpressEncoder holds the memory for packing one chunk, to use it again for the next.
type xpressEncoder struct {
	head  [1 << 13]int32 // last place of a hash, plus 1
	prev  []int32        // the place before with the same hash, plus 1
	items []uint32       // literals, and matches as offset<<16 | length
	out   []byte
}

// encode packs up to 64 KiB with XPRESS Huffman ([MS-XCA] 2.1), the compression that
// boot loaders read. It returns nil when that does not make src smaller, or wimboot could not read it: then
// it is stored as it is. The result is valid until the next call.
func (e *xpressEncoder) encode(src []byte) []byte {
	if len(src) <= 256+4 { // the size of the code lengths and the first two words
		return nil
	}
	const minMatch, chain = 3, 16
	clear(e.head[:])
	head, prev := &e.head, slices.Grow(e.prev[:0], len(src))[:len(src)]
	e.prev = prev
	hash := func(i int) uint32 {
		return (uint32(src[i]) | uint32(src[i+1])<<8 | uint32(src[i+2])<<16) * 0x9e3779b1 >> 19
	}
	add := func(i int) {
		if i+minMatch <= len(src) {
			h := hash(i)
			prev[i] = head[h]
			head[h] = int32(i + 1)
		}
	}
	find := func(i int) (offset, length int) {
		if i+minMatch > len(src) {
			return 0, 0
		}
		length = minMatch - 1
		for at, tries := int(head[hash(i)])-1, chain; at >= 0 && tries > 0; at, tries = int(prev[at])-1, tries-1 {
			if i+length < len(src) && src[at+length] != src[i+length] {
				continue
			}
			n := 0
			for i+n < len(src) && src[at+n] == src[i+n] {
				n++
			}
			if n > length {
				offset, length = i-at, n
			}
		}
		return offset, length
	}
	items := e.items[:0]
	var freqs [512]uint32
	freqs[256] = 1 // the end
	offset, length := find(0)
	for i := 0; i < len(src); {
		add(i)
		nextOffset, nextLength := find(i + 1)
		if offset == 0 || nextOffset > 0 && nextLength > length {
			items = append(items, uint32(src[i]))
			freqs[src[i]]++
			i++
			offset, length = nextOffset, nextLength
			continue
		}
		items = append(items, uint32(offset)<<16|uint32(length))
		freqs[xpressSymbol(offset, length)]++
		for end := i + length; i+1 < end; {
			i++
			add(i)
		}
		i++
		offset, length = find(i)
	}

	e.items = items

	var lengths [512]uint8
	var syms [maxSyms]uint16
	codeLengths(lengths[:], freqs[:])
	count, ok := canonical(&syms, lengths[:])
	for !ok { // a code is too long: flatten the frequencies
		for i, f := range freqs {
			freqs[i] = (f + 1) / 2
		}
		codeLengths(lengths[:], freqs[:])
		count, ok = canonical(&syms, lengths[:])
	}
	var codes [512]uint32
	code, place := uint32(0), 0
	for l := 1; l <= maxCode; l++ {
		for range count[l] {
			codes[syms[place]] = code
			code++
			place++
		}
		code <<= 1
	}

	out := append(e.out[:0], make([]byte, 256+4)...)
	defer func() { e.out = out }()
	for sym, l := range lengths {
		out[sym/2] |= l << (sym % 2 * 4)
	}
	// Bits go into 16-bit words. The reader is always two words ahead, so the place of a
	// word is fixed two words before it is full; the bytes of long lengths go in between.
	var word uint32
	free, at, atNext := 16, 256, 258
	put := func(v uint32, n int) {
		if n <= free {
			word = word<<n | v
			free -= n
			return
		}
		word = word<<free | v>>(n-free)
		binary.LittleEndian.PutUint16(out[at:], uint16(word))
		at, atNext = atNext, len(out)
		out = append(out, 0, 0)
		free += 16 - n
		word = v & (1<<(16-free) - 1)
	}
	before := 0 // what the reader has fetched when it comes to the last item: as much as is written then
	for _, item := range items {
		before = len(out)
		offset, length := int(item>>16), int(item&0xffff)
		if offset == 0 {
			put(codes[length], int(lengths[length]))
			continue
		}
		sym := xpressSymbol(offset, length)
		put(codes[sym], int(lengths[sym]))
		if n := length - minMatch; n >= 15+255 {
			out = append(out, 255, byte(n), byte(n>>8))
		} else if n >= 15 {
			out = append(out, byte(n-15))
		}
		if b := log2(offset); b > 0 {
			put(uint32(offset)-1<<b, b)
		}
		if len(out) >= len(src) {
			return nil
		}
	}
	put(codes[256], int(lengths[256]))
	binary.LittleEndian.PutUint16(out[at:], uint16(word<<free))
	// wimboot ends as soon as it has fetched everything, and loses an item that is still in its bits then
	if len(out) >= len(src) || len(out) == before {
		return nil
	}
	return out
}

func xpressSymbol(offset, length int) int {
	return 256 + log2(offset)<<4 + min(length-3, 15)
}
