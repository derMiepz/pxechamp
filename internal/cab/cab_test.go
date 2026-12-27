package cab

import (
	"bytes"
	"compress/flate"
	"os"
	"slices"
	"strings"
	"testing"
)

const callSize = 12000000 // what the packer of Microsoft writes, too

// packer packs with codes of a fixed length: 9 bits for the first 512 symbols of the main code,
// 8 for the length of matches, 3 for aligned offsets, 5 for code lengths.
type packer struct {
	*lzx
	out  []byte
	word uint16
	used int
	kind int
}

func (p *packer) put(v, n int) {
	for i := n - 1; i >= 0; i-- {
		p.word = p.word<<1 | uint16(v>>i&1)
		if p.used++; p.used == 16 {
			p.out, p.used = le.AppendUint16(p.out, p.word), 0
		}
	}
}

func (p *packer) block(kind, size int) {
	p.kind = kind
	p.put(kind, 3)
	p.put(size, 24)
	if kind == 2 {
		for range 8 {
			p.put(3, 3)
		}
	}
	main := make([]uint8, len(p.main))
	copy(main, bytes.Repeat([]byte{9}, 512))
	p.putLengths(p.main[:256], main[:256])
	p.putLengths(p.main[256:], main[256:])
	p.putLengths(p.length, bytes.Repeat([]byte{8}, lengthSyms))
}

func (p *packer) putLengths(old, new []uint8) {
	for range 20 {
		p.put(5, 4)
	}
	for i := 0; i < len(new); {
		run := 1
		for i+run < len(new) && new[i+run] == new[i] && run < 51 {
			run++
		}
		diff := (int(old[i]) - int(new[i]) + 17) % 17
		switch {
		case new[i] == 0 && run >= 20:
			p.put(18, 5)
			p.put(run-20, 5)
		case new[i] == 0 && run >= 4:
			run = min(run, 19)
			p.put(17, 5)
			p.put(run-4, 4)
		case run >= 4:
			run = min(run, 5)
			p.put(19, 5)
			p.put(run-4, 1)
			p.put(diff, 5)
		default:
			run = 1
			p.put(diff, 5)
		}
		i += run
	}
	copy(old, new)
}

func (p *packer) match(offset, n int) {
	slot := slices.Index(p.r[:], offset)
	if slot >= 0 {
		p.r[0], p.r[slot] = p.r[slot], p.r[0]
	} else {
		p.r = [3]int{offset, p.r[0], p.r[1]}
		for slot = 3; slot+1 < len(p.base) && p.base[slot+1] <= offset+2; slot++ {
		}
	}
	n -= minMatch
	p.put(256+slot*8+min(n, 7), 9)
	if n >= 7 {
		p.put(n-7, 8)
	}
	if slot >= 3 { // aligned or not, its lowest 3 bits look the same with this code
		p.put(offset+2-p.base[slot], p.extra[slot])
	}
}

// pack makes a cabinet with one file, in blocks of 50,000 bytes that go on over the frames.
func pack(text string) []byte {
	data := []byte(text)
	for at := 0; at < len(data); at += frame {
		doCalls(data[at:min(at+frame, len(data))], at)
	}
	b := append([]byte("MSCF"), make([]byte, 40)...)
	le.PutUint32(b[16:], 44) // where the file is listed
	b[24], b[25], b[26], b[28] = 3, 1, 1, 1
	b = le.AppendUint32(b, uint32(len(data)))
	b = append(b, make([]byte, 12)...)
	b = append(b, "products.xml\x00"...)
	le.PutUint32(b[36:], uint32(len(b)))
	le.PutUint16(b[40:], uint16((len(data)+frame-1)/frame))
	le.PutUint16(b[42:], 3|21<<8)

	p := &packer{lzx: newLZX(nil, 21)}
	p.put(1, 1)
	p.put(callSize, 32)
	seen := map[string]int{}
	left, blocks := 0, 0
	for at := 0; at < len(data); {
		start, end := at, min(at+frame, len(data))
		for at < end {
			if left == 0 {
				left = min(50000, len(data)-at)
				p.block(1+blocks%2, left)
				blocks++
			}
			n := 0
			if at+4 <= end {
				key := string(data[at : at+4])
				from, ok := seen[key]
				seen[key] = at
				for ok && at-from < 60000 && n < min(end-at, left, 257) && data[from+n] == data[at+n] {
					n++
				}
				if n >= 4 {
					p.match(at-from, n)
				}
			}
			if n < 4 {
				p.put(int(data[at]), 9)
				n = 1
			}
			at += n
			left -= n
		}
		if p.used > 0 {
			p.put(0, 16-p.used)
		}
		b = append(b, 0, 0, 0, 0) // no checksum
		b = le.AppendUint16(b, uint16(len(p.out)))
		b = le.AppendUint16(b, uint16(end-start))
		b, p.out = append(b, p.out...), nil
	}
	return b
}

// doCalls is the opposite of undoCalls.
func doCalls(b []byte, at int) {
	for i := 0; i < len(b)-10; i++ {
		if b[i] != 0xe8 {
			continue
		}
		pos, to := at+i, int(int32(le.Uint32(b[i+1:])))
		if to >= -pos && to < callSize-pos {
			le.PutUint32(b[i+1:], uint32(to+pos))
		} else if to >= callSize-pos && to < callSize {
			le.PutUint32(b[i+1:], uint32(to-callSize))
		}
		i += 4
	}
}

func TestFirst(t *testing.T) {
	var long strings.Builder
	for i := range 9000 {
		long.WriteString("<File>")
		long.WriteString(strings.Repeat(string(rune('a'+i%26)), i%300/7))
		long.WriteString("\xe8\x10\x00\x00\x00 語 \xe8\xff\xff\xff\xff")
		long.WriteString(string(rune(i)))
	}
	for name, text := range map[string]string{"empty": "", "short": "abc", "long": long.String()} {
		b := pack(text)
		if got, err := First(b); err != nil || string(got) != text {
			t.Errorf("%s: %d of %d bytes, %v", name, len(got), len(text), err)
		}
	}
	// PXECHAMP_CAB=products.cab PXECHAMP_CAB_TEXT=products.xml: a real one
	if name := os.Getenv("PXECHAMP_CAB"); name != "" {
		b, _ := os.ReadFile(name)
		want, _ := os.ReadFile(os.Getenv("PXECHAMP_CAB_TEXT"))
		if got, err := First(b); err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s: %d of %d bytes, %v", name, len(got), len(want), err)
		}
	}
}

func TestPack(t *testing.T) {
	want := []File{{`1\a.inf`, []byte("a")}, {`1\empty`, []byte{}}, {`2\a.inf`, bytes.Repeat([]byte("long"), frame)}}
	for _, files := range [][]File{nil, want} {
		got, err := Files(Pack(files))
		if err != nil || !slices.EqualFunc(got, files, func(a, b File) bool { return a.Name == b.Name && bytes.Equal(a.Data, b.Data) }) {
			t.Errorf("%d files: got %d, %v", len(files), len(got), err)
		}
	}
}

// mszip makes a cabinet with a file in each of two folders, the first one of two blocks.
func mszip(t testing.TB, texts ...string) []byte {
	b := append([]byte("MSCF"), make([]byte, 32)...)
	b[24], b[25], b[26], b[28] = 3, 1, byte(len(texts)), byte(len(texts))
	b = append(b, make([]byte, 8*len(texts))...)
	le.PutUint32(b[16:], uint32(len(b)))
	for i, text := range texts {
		b = le.AppendUint32(b, uint32(len(text)))
		b = append(b, 0, 0, 0, 0, byte(i), 0, 0, 0, 0, 0, 0, 0)
		b = append(b, 'a'+byte(i), 0)
	}
	for i, text := range texts {
		folder := 36 + 8*i
		le.PutUint32(b[folder:], uint32(len(b)))
		le.PutUint16(b[folder+4:], uint16((len(text)+frame-1)/frame))
		b[folder+6] = 1
		for at := 0; at < len(text); at += frame {
			var out bytes.Buffer
			w, err := flate.NewWriterDict(&out, 9, []byte(text[max(0, at-frame):at]))
			if err != nil {
				t.Fatal(err)
			}
			part := text[at:min(at+frame, len(text))]
			w.Write([]byte(part))
			w.Close()
			b = append(b, 0, 0, 0, 0)
			b = le.AppendUint16(b, uint16(out.Len()+2))
			b = le.AppendUint16(b, uint16(len(part)))
			b = append(append(b, "CK"...), out.Bytes()...)
		}
	}
	return b
}

func TestMSZIP(t *testing.T) {
	long := strings.Repeat("a driver of a network card ", 2000)
	b := mszip(t, long, "short")
	files, err := Files(b)
	if err != nil || len(files) != 2 || string(files[0].Data) != long || files[1].Name != "b" || string(files[1].Data) != "short" {
		t.Errorf("%d files, %v", len(files), err)
	}
	if names, err := Names(b[:100]); err != nil || !slices.Equal(names, []string{"a", "b"}) {
		t.Errorf("names %q, %v", names, err)
	}
	if _, err := Files(b[:len(b)-3]); err == nil {
		t.Error("one that is cut off is fine")
	}
}

func FuzzFirst(f *testing.F) {
	f.Add(pack("<File>abcabcabcabc</File>"))
	f.Fuzz(func(t *testing.T, b []byte) { First(b) })
}
