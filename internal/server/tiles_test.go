package server

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
)

func TestFills(t *testing.T) {
	// 3x2: a color, the same, a tiny step; then the row above
	good := []byte{0xea, 1, 2, 3, 0x40, 0xff, 0x02}
	if !fills(good, 3, 6) {
		t.Error("it is not broken")
	}
	for _, b := range [][]byte{{}, {0}, {0x20}, {0xea, 1}, {0x7f, 0}, {0x7f, 0, 0}, {0x7f, 255, 255}, good[:6], append(good, 0x40), {0x44, 0x01}} {
		if fills(b, 3, 6) {
			t.Errorf("%v is broken", b)
		}
	}
}

// flat is a run of one color as the machine sends it.
func flat(tiles, w, h, x, y int, c byte) io.Reader {
	n := (min((x+tiles)*tile, w)-x*tile)*(min((y+1)*tile, h)-y*tile) - 1
	return bytes.NewReader([]byte{7, 0, 0, 0, 0xea, c, 0, 0, 0x7f, byte(n), byte(n >> 8)})
}

func TestIsScan(t *testing.T) {
	for b, want := range map[string]bool{"": false, "\x01": true, "\xff\x00": true, "a\xff": false, "\xff\xd9": false, "\xff\xff\x00": false} {
		if isScan([]byte(b)) != want {
			t.Errorf("%q", b)
		}
	}
}

func TestTiles(t *testing.T) {
	var s tiles
	put := func(tiles, w, h, x, y int, c byte) {
		t.Helper()
		r, err := readRun(flat(tiles, w, h, x, y, c), 'P', tiles, w, h, x, y)
		if err == nil {
			err = s.put(r)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	colors := func(seq int) (got []byte) {
		b, _ := s.since(seq)
		for i := 4; i < len(b); i += runHead + 7 {
			got = append(got, b[i+runHead+1])
		}
		return got
	}
	put(3, 200, 100, 0, 0, 1)
	put(1, 200, 100, 3, 1, 2)
	put(1, 200, 100, 1, 0, 3)
	for seq, want := range [][]byte{{1, 2, 3}, {2, 3}, {3}, nil} {
		if got := colors(seq); !bytes.Equal(got, want) {
			t.Errorf("since %d: %v", seq, got)
		}
	}
	put(1, 200, 100, 0, 0, 4)
	put(1, 200, 100, 2, 0, 5) // nothing of 1 shows any more
	if got := colors(0); !bytes.Equal(got, []byte{2, 3, 4, 5}) || s.size != 4*(runHead+7) {
		t.Error(got, s.size)
	}
	put(1, 64, 64, 0, 0, 6) // another size
	if b, seq := s.since(5); seq != 6 || len(b) != 4+runHead+7 || s.size != runHead+7 {
		t.Error(b, seq, s.size)
	}
}

// FuzzTiles: whatever a machine sends, nobody panics, the store keeps its limit, and what goes on to the
// browsers unpacks to what the header says.
func FuzzTiles(f *testing.F) {
	f.Add([]byte{'J', 1, 64, 0, 64, 0, 0, 0, 0, 0, 3, 0, 0, 0, 1, 0xff, 0})
	f.Add([]byte{'P', 1, 2, 0, 1, 0, 0, 0, 0, 0, 5, 0, 0, 0, 0xea, 255, 0, 0, 0x40})
	f.Add([]byte{'P', 2, 128, 0, 1, 0, 0, 0, 0, 0, 7, 0, 0, 0, 0xea, 1, 2, 3, 0x7f, 127, 0, 'P', 1, 128, 0, 1, 0, 1, 0, 0, 0, 3, 0, 0, 0, 0x80, 0x7e, 0xff})
	f.Fuzz(func(t *testing.T, b []byte) {
		var s tiles
		for in := bytes.NewReader(b); ; {
			var head struct {
				Kind, Tiles uint8
				W, H, X, Y  uint16
			}
			if binary.Read(in, binary.LittleEndian, &head) != nil {
				return
			}
			r, err := readRun(in, head.Kind, int(head.Tiles), int(head.W), int(head.H), int(head.X), int(head.Y))
			if err != nil || s.put(r) != nil {
				return
			}
			w, h := min(r.tiles*tile, r.w-r.x*tile), min(tile, r.h-r.y*tile)
			if r.data[2] == 0 {
				if n := int(binary.LittleEndian.Uint16(r.data[runHead:])); r.tiles != 1 || n != len(r.data)-runHead-2 || !isScan(r.data[runHead+2:]) {
					t.Fatal("not a JPEG")
				}
			} else if _, err := unpack(r.data[runHead:], w, h); err != nil {
				t.Fatal(err)
			}
			size, all := 0, map[*run]bool{}
			for _, r := range s.at {
				if r != nil && !all[r] {
					all[r] = true
					size += len(r.data)
				}
			}
			if m, _ := s.since(0); len(m) != 4+size || s.size != size || s.size > 4*s.w*s.h+5*len(s.at) {
				t.Fatal("the store counts wrong")
			}
		}
	})
}

// packer runs pack() of watcher/picture.c and jpeg() of watcher/jpeg.c themselves.
func packer(t testing.TB) func(kind byte, pix []uint32, w, h int) []byte {
	src, err := os.ReadFile("watcher/picture.c")
	if err != nil {
		t.Fatal(err)
	}
	pack := regexp.MustCompile(`(?s)\nstatic uint8_t \*pack\(.*?\n}\n`).Find(src)
	dir := t.TempDir()
	c := "#include <stdint.h>\n#include <stdio.h>\n#include <stdlib.h>\nuint8_t *jpeg(const uint32_t *, int, int, int, uint8_t *);\n" + string(pack) + `
int main(void) {
	for (int size[3]; fread(size, 4, 3, stdin) == 3;) {
		int all = size[0] * size[1];
		uint32_t *p = malloc(all * 4);
		uint8_t *o = malloc(all * 4 + 32768);
		if (fread(p, 4, all, stdin) != all)
			return 1;
		int n = (size[2] == 'J' ? jpeg(p, size[0], size[1], size[0], o) : pack(p, size[0], size[1], size[0], o, o + all * 4)) - o;
		fwrite(&n, 4, 1, stdout), fwrite(o, 1, n, stdout), fflush(stdout);
		free(p), free(o);
	}
}`
	os.WriteFile(filepath.Join(dir, "pack.c"), []byte(c), 0o600)
	if out, err := exec.Command("cc", "-O2", "-o", filepath.Join(dir, "pack"), filepath.Join(dir, "pack.c"), "watcher/jpeg.c").CombinedOutput(); err != nil {
		t.Skipf("no C compiler: %v %s", err, out)
	}
	in, out := pipe(t, exec.Command(filepath.Join(dir, "pack")))
	return func(kind byte, pix []uint32, w, h int) []byte {
		binary.Write(in, binary.LittleEndian, []uint32{uint32(w), uint32(h), uint32(kind)})
		binary.Write(in, binary.LittleEndian, pix)
		return readSized(t, out)
	}
}

func pipe(t testing.TB, cmd *exec.Cmd) (io.WriteCloser, io.Reader) {
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() {
		in.Close()
		cmd.Wait()
	})
	return in, out
}

func readSized(t testing.TB, r io.Reader) []byte {
	var n uint32
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		t.Fatal(err)
	}
	return b
}

// browsers runs tiles.js in node: number of the browser, size, message in; what paint() returns or {} (it threw) out.
const browsers = `
import { readSync, writeSync } from 'node:fs';
const { paint } = await import(process.argv[1]);
const read = (n) => { const b = Buffer.alloc(n); for (let i = 0; i < n; ) { const k = readSync(0, b, i, n - i); if (!k) process.exit(); i += k; } return b; };
const write = (b) => { for (let i = 0; i < b.length; ) i += writeSync(1, b, i); };
const base64 = (b) => Buffer.from(b.buffer, b.byteOffset, b.byteLength).toString('base64');
for (const pictures = []; ; ) {
	const id = read(4).readUInt32LE(), b = new Uint8Array(read(read(4).readUInt32LE()));
	let out = {};
	try { const p = (pictures[id] = paint(pictures[id], b)); out = { ...p, pix: base64(p.pix), strips: p.strips.map(base64) }; } catch { pictures[id] = null; }
	const n = Buffer.alloc(4); out = Buffer.from(JSON.stringify(out)); n.writeUInt32LE(out.length); write(n); write(out);
}`

type painted struct {
	W, H          int
	Pix           []byte
	Areas, Photos []struct{ X, Y, W, H int }
	Strips        [][]byte
}

func startBrowsers(t *testing.T) func(id int, message []byte) painted {
	js, _ := filepath.Abs("web/src/lib/tiles.js")
	in, out := pipe(t, exec.Command("node", "--input-type=module", "-e", browsers, js))
	return func(id int, message []byte) (p painted) {
		binary.Write(in, binary.LittleEndian, []uint32{uint32(id), uint32(len(message))})
		in.Write(message)
		if err := json.Unmarshal(readSized(t, out), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
}

// draw does what show() in tiles.js does with a canvas.
func (p painted) draw(t *testing.T, canvas *image.RGBA) *image.RGBA {
	all := &image.RGBA{Pix: p.Pix, Stride: 4 * p.W, Rect: image.Rect(0, 0, p.W, p.H)}
	if canvas == nil || canvas.Rect != all.Rect {
		canvas = image.NewRGBA(all.Rect)
	}
	for _, a := range p.Areas {
		draw.Draw(canvas, image.Rect(a.X, a.Y, a.X+a.W, a.Y+a.H), all, image.Pt(a.X, a.Y), draw.Src)
	}
	for n, a := range p.Photos {
		strip, err := jpeg.Decode(bytes.NewReader(p.Strips[n/128]))
		if err != nil {
			t.Fatal(err)
		}
		draw.Draw(canvas, image.Rect(a.X, a.Y, a.X+a.W, a.Y+a.H), strip, image.Pt(0, n%128*tile), draw.Src)
	}
	return canvas
}

func rgba(pix []uint32, w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i, v := range pix {
		copy(img.Pix[4*i:], []byte{byte(v >> 16), byte(v >> 8), byte(v), 255})
	}
	return img
}

// far is the mean square of the difference in an area.
func far(a, b *image.RGBA, r image.Rectangle) float64 {
	sum := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for i := range 4 * r.Dx() {
			d := int(a.Pix[a.PixOffset(r.Min.X, y)+i]) - int(b.Pix[b.PixOffset(r.Min.X, y)+i])
			sum += d * d
		}
	}
	return float64(sum) / float64(3*r.Dx()*r.Dy())
}

// scribble draws something into pix: one color, noise, a slope, or a part from elsewhere.
func scribble(rnd *rand.Rand, pix []uint32, w, h int) {
	x, y := rnd.IntN(w), rnd.IntN(h)
	wide, high := rnd.IntN(w-x)+1, rnd.IntN(h-y)+1
	color, step, kind := rnd.Uint32()&0xffffff, rnd.Uint32N(0x30303), rnd.IntN(4)
	for l := range high {
		for i := range wide {
			p := &pix[(y+l)*w+x+i]
			switch kind {
			case 0:
				*p = color
			case 1:
				*p = rnd.Uint32() & 0xffffff
			case 2:
				*p = (color + uint32(i+l)*step + rnd.Uint32N(3)) & 0xffffff
			case 3:
				*p = pix[l*w+i]
			}
		}
	}
}

// TestTilesInBrowser: random pictures change at random, the machine sends single tiles, runs of them and JPEGs, and
// browsers that look at different times all have the true picture afterwards; a JPEG is as good as one of Go.
func TestTilesInBrowser(t *testing.T) {
	t.Parallel()
	pack, show := packer(t), startBrowsers(t)
	rnd := rand.New(rand.NewPCG(1, 2))
	var s tiles
	var seen [4]int // of the browsers
	var canvas [4]*image.RGBA
	for _, size := range [][2]int{{200, 130}, {64, 64}, {1, 1}, {333, 190}, {1280, 200}} {
		w, h := size[0], size[1]
		pix, shown := make([]uint32, w*h), make([]uint32, w*h) // what the machine has, what it sent
		photos := map[image.Point]bool{}
		for step := range 40 {
			from, to := 0, h
			if step > 0 {
				scribble(rnd, pix, w, h)
				from = rnd.IntN(h)
				to = from + rnd.IntN(h-from) + 1
			}
			single := rnd.IntN(2) == 0
			for y := from / tile; y*tile < to; y++ {
				for x := 0; x < across(w); {
					n := 1
					if !single {
						n += rnd.IntN(across(w) - x)
					}
					if step == 0 || rnd.IntN(3) > 0 {
						wide, high := min(n*tile, w-x*tile), min(tile, h-y*tile)
						part := make([]uint32, 0, wide*high)
						for l := range high {
							part = append(part, pix[(y*tile+l)*w+x*tile:][:wide]...)
						}
						kind := byte('P')
						if n == 1 && rnd.IntN(2) == 0 {
							kind = 'J'
						}
						b := pack(kind, part, wide, high)
						if len(b) > 4*wide*high { // a small one at the edge
							kind, b = 'P', pack('P', part, wide, high)
						}
						for i := range n {
							photos[image.Pt(x+i, y)] = kind == 'J'
						}
						r, err := readRun(bytes.NewReader(append(binary.LittleEndian.AppendUint32(nil, uint32(len(b))), b...)), kind, n, w, h, x, y)
						if err == nil {
							err = s.put(r)
						}
						if err != nil {
							t.Fatal(err)
						}
						for l := range high {
							copy(shown[(y*tile+l)*w+x*tile:][:wide], part[l*wide:])
						}
					}
					x += n
				}
			}
			for id := range seen {
				if id > 0 && step < 39 && rnd.IntN(id+1) > 0 {
					continue // it lags
				}
				var b []byte
				if b, seen[id] = s.since(seen[id]); b == nil {
					continue
				}
				canvas[id] = show(id, b).draw(t, canvas[id])
				want := rgba(shown, w, h)
				for y := range (h + tile - 1) / tile {
					for x := range across(w) {
						r := image.Rect(x*tile, y*tile, (x+1)*tile, (y+1)*tile).Intersect(want.Rect)
						limit := 0.0
						if photos[image.Pt(x, y)] {
							var b bytes.Buffer
							jpeg.Encode(&b, want.SubImage(r), &jpeg.Options{Quality: 80})
							m, _ := jpeg.Decode(&b)
							is := image.NewRGBA(want.Rect)
							draw.Draw(is, r, m, image.Point{}, draw.Src)
							limit = 1.1*far(is, want, r) + 2
						}
						if d := far(canvas[id], want, r); d > limit {
							t.Fatalf("%dx%d, step %d: browser %d shows something else at %v: %.1f, not %.1f", w, h, step, id, r, d, limit)
						}
					}
				}
			}
		}
	}

	// broken ones: an error or some picture, and it goes on
	good, _ := s.since(0)
	for i := range 500 {
		b := slices.Clone(good[:rnd.IntN(len(good))])
		for range i % 4 {
			if len(b) > 0 {
				b[rnd.IntN(len(b))] = byte(rnd.Uint32())
			}
		}
		show(9, b)
	}
	for _, b := range [][]byte{{}, {1, 0, 1}, {0, 0, 1, 0}, {255, 255, 255, 255}, {1, 0, 1, 0, 0, 0}, {1, 0, 1, 0, 0, 0, 0}, {1, 0, 1, 0, 0, 0, 0, 1}, {1, 0, 1, 0, 0, 0, 0, 0, 0}, {1, 0, 1, 0, 0, 0, 0, 2, 0, 1}, {1, 0, 1, 0, 1, 0, 0, 1, 0, 1}, {1, 0, 1, 0, 1, 0, 1, 0x80}, {1, 0, 1, 0, 0, 0, 2, 0x80},
		{1, 0, 1, 0, 0, 0, 1}, {1, 0, 1, 0, 0, 0, 1, 0}, {1, 0, 1, 0, 0, 0, 1, 0x41}, {1, 0, 1, 0, 0, 0, 1, 0x7f, 1}, {1, 0, 1, 0, 0, 0, 1, 0xea, 1, 2}} {
		if show(9, b).W != 0 {
			t.Errorf("%v is broken", b)
		}
	}
	if show(9, good).W != s.w {
		t.Error("nothing after a broken one")
	}
}

// unpack is the other side of pack() in watcher/picture.c.
func unpack(b []byte, w, h int) ([]byte, error) {
	bad := errors.New("a broken tile")
	pix := make([]byte, 0, 4*w*h)
	var seen [64][3]byte
	var last [3]byte
	for len(pix) < cap(pix) {
		if len(b) == 0 {
			return nil, bad
		}
		c := b[0]
		b = b[1:]
		if c < 0x20 || c>>6 == 1 {
			n, most := int(c&0x1f), 31
			if c >= 0x40 {
				n, most = int(c&0x3f), 63
			}
			if n == most {
				if len(b) < 2 {
					return nil, bad
				}
				n = int(binary.LittleEndian.Uint16(b)) - 1
				b = b[2:]
			}
			if n < 0 || len(pix)+4*(n+1) > cap(pix) || c < 0x20 && len(pix) < 4*w {
				return nil, bad
			}
			for range n + 1 {
				if c < 0x20 {
					pix = append(pix, pix[len(pix)-4*w:][:4]...)
				} else {
					pix = append(pix, last[0], last[1], last[2], 255)
				}
			}
			last = [3]byte(pix[len(pix)-4:])
			continue
		}
		switch {
		case c>>6 == 2:
			last = seen[c&63]
		case c == 0xea:
			if len(b) < 3 {
				return nil, bad
			}
			last = [3]byte(b)
			b = b[3:]
		case c>>6 == 3:
			last = [3]byte{last[0] + c>>4&3 - 2, last[1] + c>>2&3 - 2, last[2] + c&3 - 2}
		default:
			if len(b) < 1 {
				return nil, bad
			}
			g := c&31 - 16
			last = [3]byte{last[0] + g + b[0]>>4 - 8, last[1] + g, last[2] + g + b[0]&15 - 8}
			b = b[1:]
		}
		v := uint32(last[0])<<16 | uint32(last[1])<<8 | uint32(last[2])
		seen[v*0x9e3779b1>>26] = last
		pix = append(pix, last[0], last[1], last[2], 255)
	}
	return pix, nil
}
