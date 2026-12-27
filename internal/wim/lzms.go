package wim

import (
	"encoding/binary"
	"errors"
	"math/bits"
)

// LZMS, the compression of ESD files. Microsoft does not document it; what is known:
//
//   - A block is a row of 16-bit little-endian words with two streams: a range coder reads
//     from the front, Huffman codes and plain bits are read from the back.
//   - The range coder decides what comes next: a literal, an LZ match or a delta match, and
//     whether a match takes a new offset or one of the last three.
//   - All codes adapt: the range coder to the last 64 decisions in the same context, the
//     Huffman codes to the symbols so far.
//   - Afterwards a filter turns the absolute addresses in x86 code back into relative ones.
//
// The format was first described in the source of wimlib, Copyright 2013-2016 Eric Biggers,
// LGPL version 2.1 or later (see THIRD-PARTY.md).

var errLZMS = errors.New("damaged LZMS data")

// Offsets and lengths are a slot (Huffman code) plus extra bits. The bases of the slots
// grow in steps of 1, 2, 4, ...; the lists say how many slots there are per step.
var (
	offsetSlots = makeSlots(9, 0, 9, 7, 10, 15, 15, 20, 20, 30, 33, 40, 42, 45, 60, 73, 80, 85, 95, 105, 6)
	lengthSlots = makeSlots(27, 4, 6, 4, 5, 2, 1, 1, 1, 1, 1, 0, 0, 0, 0, 0, 1)
)

type slot struct {
	base  uint32
	extra uint
}

func makeSlots(runs ...int) []slot {
	var slots []slot
	base := uint32(0)
	for i, n := range runs {
		for range n {
			base += 1 << i
			if len(slots) > 0 {
				slots[len(slots)-1].extra = uint(i)
			}
			slots = append(slots, slot{base: base})
		}
	}
	slots[len(slots)-1].extra = 30
	return slots
}

// prob is the chance of a 0 bit in one context: the zeros among its last 64 bits.
type prob struct {
	zeros  uint32
	recent uint64
}

// context holds the probabilities of one kind of decision, chosen by its last results.
type context struct {
	state uint32
	probs []prob
}

func newContext(size int) context {
	c := context{probs: make([]prob, size)}
	for i := range c.probs {
		c.probs[i] = prob{48, 0x55555555}
	}
	return c
}

// adaptive is a Huffman code that is rebuilt after every interval symbols.
type adaptive struct {
	huffman
	freqs          []uint32
	lengths        []uint8
	left, interval int
}

func newAdaptive(symbols, interval int) *adaptive {
	a := &adaptive{freqs: make([]uint32, symbols), lengths: make([]uint8, symbols), interval: interval}
	for i := range a.freqs {
		a.freqs[i] = 1
	}
	return a
}

type lzmsDecoder struct {
	src        []byte
	front      int // next word of the range coder
	rng, code  uint32
	back       int    // end of the words not yet in bitbuf
	bitbuf     uint64 // the next bits, from the top
	bitcount   uint
	overrun    bool
	badHuffman bool
}

func (d *lzmsDecoder) word() uint32 {
	if d.front+2 > len(d.src) {
		d.overrun = true
		return 0
	}
	w := binary.LittleEndian.Uint16(d.src[d.front:])
	d.front += 2
	return uint32(w)
}

// decide reads one decision from the range coder.
func (d *lzmsDecoder) decide(c *context) bool {
	p := &c.probs[c.state]
	if d.rng < 1<<16 {
		d.rng <<= 16
		d.code = d.code<<16 | d.word()
	}
	bound := d.rng >> 6 * min(max(p.zeros, 1), 63)
	bit := uint32(0)
	if d.code < bound {
		d.rng = bound
	} else {
		d.rng -= bound
		d.code -= bound
		bit = 1
	}
	p.zeros += uint32(p.recent>>63) - bit
	p.recent = p.recent<<1 | uint64(bit)
	c.state = (c.state<<1 | bit) & uint32(len(c.probs)-1)
	return bit == 1
}

// fill makes sure that bitbuf holds at least 48 bits; behind the end they are 0.
func (d *lzmsDecoder) fill() {
	for d.bitcount <= 48 {
		if d.back >= 2 {
			d.back -= 2
			d.bitbuf |= uint64(binary.LittleEndian.Uint16(d.src[d.back:])) << (48 - d.bitcount)
		} else if d.back -= 2; d.back < -8 {
			d.overrun = true
		}
		d.bitcount += 16
	}
}

func (d *lzmsDecoder) symbol(a *adaptive) int {
	if a.left == 0 {
		codeLengths(a.lengths, a.freqs)
		if !a.build(a.lengths) {
			d.badHuffman = true
		}
		for i, f := range a.freqs {
			a.freqs[i] = f>>1 + 1
		}
		a.left = a.interval
	}
	a.left--
	if d.bitcount < maxCode {
		d.fill()
	}
	sym, n := a.lookup(uint32(d.bitbuf >> (64 - maxCode)))
	d.bitbuf <<= n
	d.bitcount -= n
	a.freqs[sym]++
	return sym
}

func (d *lzmsDecoder) value(a *adaptive, slots []slot) int {
	s := slots[d.symbol(a)]
	if s.extra == 0 {
		return int(s.base)
	}
	if d.bitcount < s.extra {
		d.fill()
	}
	v := uint32(d.bitbuf >> (64 - s.extra))
	d.bitbuf <<= s.extra
	d.bitcount -= s.extra
	return int(s.base + v)
}

// source is where a match copies from; power is only used by delta matches.
type source struct{ offset, power int }

// recent holds the last sources of one kind of match. A source can be repeated from the
// second item after its match on: right after it, the fourth entry moves up.
type recent struct {
	list [4]source
	kind [2]context // "not the first", "not the second"
}

func newRecent() recent {
	r := recent{kind: [2]context{newContext(64), newContext(64)}}
	for i := range r.list {
		r.list[i].offset = i + 1
	}
	return r
}

func (r *recent) push(s source, i int) source {
	copy(r.list[1:i+1], r.list[:i])
	r.list[0] = s
	return s
}

func (d *lzmsDecoder) repeat(r *recent, justUsed bool) source {
	i := 0
	for i < 2 && d.decide(&r.kind[i]) {
		i++
	}
	if justUsed {
		i++
	}
	return r.push(r.list[i], i)
}

// lzmsDecode unpacks one block; dst has exactly its size.
func lzmsDecode(dst, src []byte) error {
	if len(src) < 4 || len(src)%2 != 0 {
		return errLZMS
	}
	d := &lzmsDecoder{src: src, back: len(src), rng: 0xffffffff}
	d.code = d.word()<<16 | d.word()

	offsets := 1 // slots that a block of this size can use
	for offsets < len(offsetSlots) && int(offsetSlots[offsets].base) < len(dst) {
		offsets++
	}
	var (
		isMatch, isDelta        = newContext(16), newContext(32)
		lzRepeats, deltaRepeats = newContext(64), newContext(64)
		lzRecent, deltaRecent   = newRecent(), newRecent()

		literal     = newAdaptive(256, 1024)
		length      = newAdaptive(len(lengthSlots), 512)
		lzOffset    = newAdaptive(offsets, 1024)
		deltaOffset = newAdaptive(offsets, 1024)
		deltaPower  = newAdaptive(8, 512)
	)
	const (
		wasLiteral = iota
		wasLZ
		wasDelta
	)
	last := wasLiteral
	for pos := 0; pos < len(dst); {
		if d.overrun || d.badHuffman {
			return errLZMS
		}
		if !d.decide(&isMatch) {
			dst[pos] = byte(d.symbol(literal))
			pos++
			last = wasLiteral
			continue
		}
		if !d.decide(&isDelta) {
			var s source
			if d.decide(&lzRepeats) {
				s = d.repeat(&lzRecent, last == wasLZ)
			} else {
				s = lzRecent.push(source{offset: d.value(lzOffset, offsetSlots)}, 3)
			}
			n := d.value(length, lengthSlots)
			if s.offset > pos || n > len(dst)-pos {
				return errLZMS
			}
			// The source may overlap the target: copy what is there, which doubles each time.
			for from, end := pos-s.offset, pos+n; pos < end; {
				pos += copy(dst[pos:end], dst[from:pos])
			}
			last = wasLZ
			continue
		}
		// Delta match: like the bytes at offset, plus the change from one span to the next.
		var s source
		if d.decide(&deltaRepeats) {
			s = d.repeat(&deltaRecent, last == wasDelta)
		} else {
			s.power = d.symbol(deltaPower)
			s.offset = d.value(deltaOffset, offsetSlots)
			deltaRecent.push(s, 3)
		}
		n := d.value(length, lengthSlots)
		span := 1 << s.power
		offset := s.offset << s.power
		if offset+span > pos || n > len(dst)-pos {
			return errLZMS
		}
		for end := pos + n; pos < end; pos++ {
			dst[pos] = dst[pos-span] + dst[pos-offset] - dst[pos-offset-span]
		}
		last = wasDelta
	}
	if d.overrun || d.badHuffman {
		return errLZMS
	}
	unfilterX86(dst)
	return nil
}

// unfilterX86 undoes the x86 filter. The packer replaced relative addresses in code by
// absolute ones, where it took the data for code: near an instruction whose target (its low
// 16 bits) another one within 64 KiB had as well.
func unfilterX86(data []byte) {
	const window, reach = 65535, 1023
	if len(data) <= 17 {
		return
	}
	var targets [1 << 16]int32 // where each target was used last
	for i := range targets {
		targets[i] = -window - 1
	}
	code := int32(-reach - 1) // the last place that is surely code
	end := len(data) - 16
	for i := 1; i < end; i++ {
		size, limit := 0, int32(reach)
		switch data[i] {
		case 0x48: // mov rax/rcx, [rip+x]; lea reg, [rip+x]
			if data[i+1] == 0x8b && (data[i+2] == 0x05 || data[i+2] == 0x0d) || data[i+1] == 0x8d && data[i+2]&7 == 5 {
				size = 3
			}
		case 0x4c: // lea r8-r15, [rip+x]
			if data[i+1] == 0x8d && data[i+2]&7 == 5 {
				size = 3
			}
		case 0xe8: // call x
			size, limit = 1, reach/2
		case 0xe9: // jmp x stays as it is
			i += 4
		case 0xf0: // lock add [rip+x], imm
			if data[i+1] == 0x83 && data[i+2] == 0x05 {
				size = 3
			}
		case 0xff: // call [rip+x]
			if data[i+1] == 0x15 {
				size = 2
			}
		}
		if size == 0 {
			continue
		}
		address := data[i+size : i+size+4]
		if int32(i)-code <= limit {
			binary.LittleEndian.PutUint32(address, binary.LittleEndian.Uint32(address)-uint32(i))
		}
		target := &targets[uint16(i)+binary.LittleEndian.Uint16(address)]
		i += size + 3
		if int32(i)-*target <= window {
			code = int32(i)
		}
		*target = int32(i)
	}
}

// log2 of v > 0, rounded down.
func log2(v int) int { return bits.Len(uint(v)) - 1 }
