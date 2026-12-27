//go:build windows

package main

import (
	"bytes"
	"encoding/binary"
	"hash/maphash"
	"runtime"
	"unsafe"

	"github.com/wubbl0rz/pxechamp/internal/pack"
	"golang.org/x/sys/windows"
)

var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	gdi32  = windows.NewLazySystemDLL("gdi32.dll")

	getSystemMetrics = user32.NewProc("GetSystemMetrics")
	getDC            = user32.NewProc("GetDC")
	releaseDC        = user32.NewProc("ReleaseDC")
	getCursorInfo    = user32.NewProc("GetCursorInfo")
	getIconInfo      = user32.NewProc("GetIconInfo")
	drawIconEx       = user32.NewProc("DrawIconEx")
	sendInput        = user32.NewProc("SendInput")
	createDC         = gdi32.NewProc("CreateCompatibleDC")
	createDIB        = gdi32.NewProc("CreateDIBSection")
	selectObject     = gdi32.NewProc("SelectObject")
	deleteObject     = gdi32.NewProc("DeleteObject")
	deleteDC         = gdi32.NewProc("DeleteDC")
	bitBlt           = gdi32.NewProc("BitBlt")
)

const (
	tile      = 64
	maxPixels = 3840 * 2160 // PXEChamp takes no more (picture.go)
)

// screen is a copy of the desktop in memory.
type screen struct {
	w, h, still int // still: pictures in a row without a change
	dc, bitmap  uintptr
	pix         []uint32
	known       []uint64 // a hash of each tile as it was sent
	seed        maphash.Seed
}

func newScreen() *screen {
	runtime.LockOSThread() // the DC belongs to the thread
	user32.NewProc("SetProcessDPIAware").Call()
	return &screen{seed: maphash.MakeSeed()}
}

func (s *screen) close() {
	if s.dc != 0 {
		deleteDC.Call(s.dc)
		deleteObject.Call(s.bitmap)
	}
}

// size makes the memory for a desktop of this size.
func (s *screen) size(from uintptr, w, h int) bool {
	s.close()
	s.w, s.h, s.known = w, h, make([]uint64, (w+tile-1)/tile*((h+tile-1)/tile))
	head := struct { // BITMAPINFOHEADER
		size          uint32
		w, h          int32
		planes, bits  uint16
		packed, bytes uint32
		_             [4]uint32
	}{size: 40, w: int32(w), h: int32(-h), planes: 1, bits: 32}
	var at *uint32
	s.dc, _, _ = createDC.Call(from)
	s.bitmap, _, _ = createDIB.Call(from, uintptr(unsafe.Pointer(&head)), 0, uintptr(unsafe.Pointer(&at)), 0, 0)
	if at == nil {
		s.close()
		s.dc, s.w = 0, 0
		return false
	}
	s.pix = unsafe.Slice(at, w*h)
	selectObject.Call(s.dc, s.bitmap)
	return true
}

// grab writes what changed since the last picture, all: everything.
func (s *screen) grab(out *bytes.Buffer, all bool) {
	w, _, _ := getSystemMetrics.Call(0)
	h, _, _ := getSystemMetrics.Call(1)
	from, _, _ := getDC.Call(0)
	defer releaseDC.Call(0, from)
	s.still++
	problem := ""
	if w*h == 0 || w*h > maxPixels {
		problem = "no screen, or a too large one"
	} else if (int(w) != s.w || int(h) != s.h) && !s.size(from, int(w), int(h)) {
		problem = "no memory"
	} else if ok, _, _ := bitBlt.Call(s.dc, 0, 0, w, h, from, 0, 0, 0x40cc0020); ok == 0 { // SRCCOPY, CAPTUREBLT
		problem = "Windows does not give it"
	}
	if problem != "" {
		binary.Write(out, binary.LittleEndian, frame{Type: 'E', Cols: uint16(len(problem))})
		out.WriteString(problem)
		return
	}
	s.cursor()
	across := (s.w + tile - 1) / tile
	var packed []byte
	for i := range s.known {
		x, y := i%across, i/across
		wide, high := min(tile, s.w-x*tile), min(tile, s.h-y*tile)
		p := s.pix[y*tile*s.w+x*tile:]
		var hash maphash.Hash
		hash.SetSeed(s.seed)
		for row := range high {
			hash.Write(unsafe.Slice((*byte)(unsafe.Pointer(&p[row*s.w])), wide*4))
		}
		is := hash.Sum64()
		if !all && is == s.known[i] {
			continue
		}
		s.known[i], s.still = is, 0
		packed = pack.Tile(packed[:0], p, wide, high, s.w)
		binary.Write(out, binary.LittleEndian, frame{Type: 'P', Rows: 1, Cols: uint16(s.w), Lines: uint16(s.h), X: uint16(x), Y: uint16(y)})
		binary.Write(out, binary.LittleEndian, uint32(len(packed)))
		out.Write(packed)
	}
	binary.Write(out, binary.LittleEndian, frame{Type: 'P', Cols: uint16(s.w), Lines: uint16(s.h)})
}

// cursor draws the pointer, which is not in the picture of the desktop.
func (s *screen) cursor() {
	c := struct { // CURSORINFO
		size, flags uint32
		cursor      uintptr
		x, y        int32
	}{size: 24}
	if ok, _, _ := getCursorInfo.Call(uintptr(unsafe.Pointer(&c))); ok == 0 || c.flags != 1 {
		return
	}
	var i struct { // ICONINFO
		_           uint32
		x, y        uint32
		mask, color uintptr
	}
	if ok, _, _ := getIconInfo.Call(c.cursor, uintptr(unsafe.Pointer(&i))); ok == 0 {
		return
	}
	deleteObject.Call(i.mask)
	deleteObject.Call(i.color)
	drawIconEx.Call(s.dc, uintptr(c.x-int32(i.x)), uintptr(c.y-int32(i.y)), c.cursor, 0, 0, 0, 0, 3)
}

type mouseInput struct {
	kind              uint32 // 0
	_                 uint32
	x, y              int32
	data, flags, time uint32
	_                 uint32
	extra             uintptr
}

type keyInput struct {
	kind        uint32 // 1
	_           uint32
	key, scan   uint16
	flags, time uint32
	extra       uintptr
	_           uint64
}

// extended are the scan codes, behind 0xe0, of the keys that Linux numbers from 96 on.
var extended = [...]uint16{96: 0x1c, 97: 0x1d, 98: 0x35, 100: 0x38, 102: 0x47, 103: 0x48, 104: 0x49, 105: 0x4b, 106: 0x4d, 107: 0x4f,
	108: 0x50, 109: 0x51, 110: 0x52, 111: 0x53, 125: 0x5b, 126: 0x5c}

// input: as input() in watcher/picture.c. The place of a key goes in, so its letter is that of the layout in Windows.
// u: a UTF-16 character, whatever the layout.
func input(what byte, a, b uint16) {
	m := mouseInput{x: int32(a), y: int32(b)}
	switch what {
	case 'k':
		k := keyInput{kind: 1, scan: a, flags: 8} // SCANCODE
		if a > 88 {
			if int(a) >= len(extended) || extended[a] == 0 {
				return
			}
			k.scan, k.flags = extended[a], 9
		}
		if b == 0 {
			k.flags |= 2
		}
		sendInput.Call(1, uintptr(unsafe.Pointer(&k)), unsafe.Sizeof(k))
		return
	case 'u':
		k := keyInput{kind: 1, scan: a, flags: 4} // UNICODE
		if b == 0 {
			k.flags |= 2
		}
		sendInput.Call(1, uintptr(unsafe.Pointer(&k)), unsafe.Sizeof(k))
		return
	case 'p':
		m.flags = 0x8001 // ABSOLUTE, MOVE
	case 'b':
		if a > 2 {
			return
		}
		m.x, m.y, m.flags = 0, 0, 2<<(2*a) // LEFT, RIGHT, MIDDLE down
		if b == 0 {
			m.flags *= 2
		}
	case 'w':
		m.x, m.y, m.flags, m.data = 0, 0, 0x800, uint32(int32(int16(a))*120)
	default:
		return
	}
	sendInput.Call(1, uintptr(unsafe.Pointer(&m)), unsafe.Sizeof(m))
}
