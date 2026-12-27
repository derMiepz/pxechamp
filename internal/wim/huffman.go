package wim

import "slices"

const (
	maxCode  = 15  // bits of the longest Huffman code, in LZMS and in XPRESS
	maxSyms  = 799 // the offsets of LZMS
	fastBits = 10  // codes up to this length are found with one look
)

// codeLengths sets the length of the Huffman code for each symbol, 0 for a symbol with
// frequency 0. Ties are part of the format (LZMS): the lower symbol first, and a symbol
// before a pair. It runs very often, so it allocates nothing.
func codeLengths(lengths []uint8, freqs []uint32) {
	var orderBuf, pairsBuf [maxSyms]uint64
	order, pairs := orderBuf[:0], pairsBuf[:0]
	for sym, f := range freqs {
		lengths[sym] = 0
		if f > 0 {
			order = append(order, uint64(f)<<16|uint64(sym)) // sorts by frequency, then symbol
		}
	}
	n := len(order)
	if n < 2 {
		for _, o := range order {
			lengths[uint16(o)] = 1
		}
		return
	}
	slices.Sort(order)
	// Join the two rarest again and again. The frequencies of the pairs come out in order, too.
	var parent [2 * maxSyms]int16 // symbols are 0 to n-1, pairs follow
	leaf, pair := 0, 0
	for len(pairs) < n-1 {
		var sum uint64
		for range 2 {
			if leaf < n && (pair == len(pairs) || order[leaf]>>16 <= pairs[pair]) {
				sum += order[leaf] >> 16
				parent[leaf] = int16(n + len(pairs))
				leaf++
			} else {
				sum += pairs[pair]
				parent[n+pair] = int16(n + len(pairs))
				pair++
			}
		}
		pairs = append(pairs, sum)
	}
	var depth [2 * maxSyms]uint8
	for i := 2*n - 3; i >= 0; i-- {
		depth[i] = depth[parent[i]] + 1
		if i < n {
			lengths[uint16(order[i])] = depth[i]
		}
	}
}

// canonical puts the symbols in the order of their codes and returns the number of codes of
// each length. ok is false when a code is too long.
func canonical(syms *[maxSyms]uint16, lengths []uint8) (count [maxCode + 1]int, ok bool) {
	for _, l := range lengths {
		if l > maxCode {
			return count, false
		}
		count[l]++
	}
	count[0] = 0
	var next [maxCode + 2]int
	for l := 1; l <= maxCode; l++ {
		next[l+1] = next[l] + count[l]
	}
	for sym, l := range lengths {
		if l > 0 {
			syms[next[l]] = uint16(sym)
			next[l]++
		}
	}
	return count, true
}

// huffman decodes a canonical code.
type huffman struct {
	fast  [1 << fastBits]uint16 // symbol<<4 | length, 0 for a longer code
	syms  [maxSyms]uint16
	limit [maxCode + 1]uint32 // first value behind the codes of a length, on maxCode bits
	index [maxCode + 1]int32  // code of a length + index = place in syms
}

func (h *huffman) build(lengths []uint8) bool {
	count, ok := canonical(&h.syms, lengths)
	if !ok {
		return false
	}
	clear(h.fast[:])
	code, place := uint32(0), 0
	for l := 1; l <= maxCode; l++ {
		h.index[l] = int32(place) - int32(code)
		for range count[l] {
			if l <= fastBits {
				entry := h.syms[place]<<4 | uint16(l)
				from := code << (fastBits - l)
				for i := range uint32(1) << (fastBits - l) {
					h.fast[from+i] = entry
				}
			}
			code++
			place++
		}
		h.limit[l] = code << (maxCode - l)
		code <<= 1
	}
	return true
}

// lookup returns the symbol at the top of the next maxCode bits, and the length of its code.
func (h *huffman) lookup(next uint32) (int, uint) {
	if e := h.fast[next>>(maxCode-fastBits)]; e != 0 {
		return int(e >> 4), uint(e & 15)
	}
	for l := fastBits + 1; l <= maxCode; l++ {
		if next < h.limit[l] {
			return int(h.syms[int32(next>>(maxCode-l))+h.index[l]]), uint(l)
		}
	}
	return 0, 1 // only without a full code
}
