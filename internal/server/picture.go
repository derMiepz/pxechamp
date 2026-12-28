package server

import (
	"encoding/binary"
	"errors"
	"io"
	"strings"
)

// The picture of a graphical screen (watcher/picture.c, F140): packed tiles come in, and go on to the browsers as
// they are (tiles.go).

const (
	tile      = 64
	maxPixels = 3840 * 2160 // up to 33 MB of RAM for each machine that somebody looks at
)

// picture is there only while somebody looks.
type picture struct {
	tiles
	done int // seq of the last one that is complete
}

// readPicture reads what follows the header of a frame of type P, J or E.
func (c *console) readPicture(r io.Reader, kind byte, tiles, w, h, x, y int) (err error) {
	var run *run
	why := ""
	switch {
	case kind == 'E':
		if w > 200 {
			return errors.New("too much text")
		}
		b := make([]byte, w)
		_, err = io.ReadFull(r, b)
		why = strings.ToValidUTF8(strings.TrimRight(string(b), "\x00"), "?")
	case tiles > 0:
		run, err = readRun(r, kind, tiles, w, h, x, y)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil || c.pic == nil {
		return err
	}
	if run != nil {
		return c.pic.put(run)
	}
	if l := c.scr.linux; l.Problem != why {
		l.Problem = why
		c.version++
	}
	c.pic.done = c.pic.seq
	c.changed()
	return nil
}

// picture returns the message for a browser that has all up to seq, nil when there is nothing new, and what it has then.
func (c *console) picture(seq int) ([]byte, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pic == nil || c.pic.done <= seq {
		return nil, seq
	}
	return c.pic.since(seq)
}

// look counts the browsers that look. It tells the machine, which reads no picture for nobody and sends
// all of it after each word of this.
func (c *console) look(viewers int) {
	if c.scr.linux == nil {
		return
	}
	c.lookMu.Lock()
	defer c.lookMu.Unlock()
	v := min(c.viewers, 1)
	c.viewers += viewers
	if v == min(c.viewers, 1) {
		return
	}
	c.mu.Lock()
	if c.viewers == 0 {
		c.pic = nil
	} else if c.pic == nil {
		c.pic = &picture{}
	}
	c.mu.Unlock()
	c.event('v', min(c.viewers, 1), 0)
}

func (c *console) event(what byte, a, b int) error {
	m := []byte{0xfe, what}
	m = binary.LittleEndian.AppendUint16(m, uint16(a))
	return c.press(string(binary.LittleEndian.AppendUint16(m, uint16(b))))
}

// input passes on what mouse and keyboard do over the picture: 5 bytes each, what it is and two numbers.
func (c *console) input(b []byte) error {
	var m []byte
	for ; len(b) >= 5; b = b[5:] {
		if strings.IndexByte("kpbwu", b[0]) < 0 {
			return errors.New("no such event")
		}
		m = append(append(m, 0xfe), b[:5]...)
	}
	return c.press(string(m))
}
