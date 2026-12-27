package server

import (
	"bytes"
	"io"
	"net"
	"reflect"
	"testing"
	"time"
)

func TestUnpack(t *testing.T) {
	// 3x2: a color, the same, a tiny step; then the row above
	pix, err := unpack([]byte{0xea, 1, 2, 3, 0x40, 0xff, 0x02}, 3, 2)
	want := []byte{1, 2, 3, 255, 1, 2, 3, 255, 2, 3, 4, 255}
	if err != nil || !reflect.DeepEqual(pix, append(want, want...)) {
		t.Errorf("%v %v", pix, err)
	}
	for _, b := range [][]byte{{}, {0}, {0x20}, {0xea, 1}, {0x7f, 0}, {0x7f, 0, 0}, {0x7f, 255, 255}} {
		if _, err := unpack(b, 3, 2); err == nil {
			t.Errorf("%v is not broken", b)
		}
	}
}

// FuzzPicture: whatever a machine sends, nobody panics and the picture keeps its limit.
func FuzzPicture(f *testing.F) {
	tile := []byte{'P', 0, 0, 1, 2, 0, 1, 0, 0, 0, 0, 0, 5, 0, 0, 0, 0xea, 255, 0, 0, 0x40}
	end := []byte{'P', 0, 0, 0, 2, 0, 1, 0, 0, 0, 0, 0}
	f.Add(append(bytes.Clone(tile), end...))
	f.Add([]byte{'P', 0, 0, 255, 2, 0, 1, 0, 0, 0, 0, 0, 5, 0, 0, 0, 0xea, 255, 0, 0, 0x40}) // more tiles than there are
	f.Add([]byte{'P', 0, 0, 1, 255, 255, 255, 255, 0, 0, 0, 0, 1, 0, 0, 0, 0})               // too large
	f.Add([]byte{'J', 0, 0, 1, 2, 0, 1, 0, 0, 0, 0, 0, 2, 0, 0, 0, 1, 2})
	f.Add([]byte{'E', 0, 0, 0, 255, 255, 0, 0, 0, 0, 0, 0})
	f.Fuzz(func(t *testing.T, b []byte) {
		for _, pic := range []*picture{nil, {}} { // nobody looks, somebody does
			c := &console{scr: newScreen(80, 25), pic: pic}
			c.scr.linux = &linuxState{}
			for in := bytes.NewReader(b); c.readFrame(in) == nil; {
				c.picture(0)
			}
			if c.pic != pic || pic != nil && pic.size > 5*maxPixels {
				t.Error("a picture that must not be")
			}
		}
	})
}

// TestLook: the machine hears of the first and of the last one who looks, and the picture goes with the last.
func TestLook(t *testing.T) {
	var sent bytes.Buffer
	c := &console{conn: nopConn{}, keys: &sent, scr: newScreen(80, 25)}
	c.scr.linux = &linuxState{}
	for _, step := range []struct {
		viewers int
		want    string
	}{{1, "\xfev\x01\x00\x00\x00"}, {1, ""}, {-1, ""}, {-1, "\xfev\x00\x00\x00\x00"}} {
		c.look(step.viewers)
		if got, _ := io.ReadAll(&sent); string(got) != step.want || (c.pic != nil) != (c.viewers > 0) {
			t.Errorf("%+v: %q", step, got)
		}
	}
}

type nopConn struct{ net.Conn }

func (nopConn) SetWriteDeadline(time.Time) error { return nil }
