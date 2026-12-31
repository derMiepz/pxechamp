//go:build windows

package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// countdown says in the console of pxechamp.cmd which disk gets erased and when, and takes any key there.
type countdown struct {
	page    string // of the web UI, for when it is over
	in, out windows.Handle
	runs    bool
	soon    bool // the next wait is none
	pressed bool
	end     time.Time
	erases  string
	shown   int
}

const gold, white, grey = 14, 15, 7 // the colours of a console

// digits as rows of three dots
var digits = [10]string{"75557", "26227", "71747", "71717", "55711", "74717", "74757", "71111", "75757", "75717"}

// value of a line NAME=VALUE.
func value(text, name string) string {
	for line := range strings.Lines(text) {
		if v, ok := strings.CutPrefix(line, name+"="); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// show takes what the server says. What was typed before it can be read does not count, all after it does.
func (c *countdown) show(text string) {
	left, err := strconv.Atoi(value(text, "left"))
	if err != nil { // the disk is not there: the server says no in the end
		return
	}
	end := time.Now().Add(time.Duration(left) * time.Second)
	if d := end.Sub(c.end); d < -time.Second || d > time.Second {
		c.end = end
	}
	if c.runs && c.erases == value(text, "erases") {
		return
	}
	if c.out == 0 {
		kernel32.NewProc("AttachConsole").Call(uintptr(^uint32(0))) // that of the parent
		open := func(name string) windows.Handle {
			h, _ := windows.CreateFile(windows.StringToUTF16Ptr(name), windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
			return h
		}
		c.in, c.out = open("CONIN$"), open("CONOUT$")
	}
	if !c.runs {
		windows.FlushConsoleInputBuffer(c.in)
	}
	c.runs, c.erases, c.shown = true, value(text, "erases"), -1
	c.clear()
	c.print(1, gold, "PXEChamp Windows Unattended")
	c.print(3, white, "System  "+value(text, "installs"))
	c.print(4, white, "Disk    "+c.erases)
	c.paint()
}

func (c *countdown) paint() {
	left := max(0, int((time.Until(c.end)+time.Second-1)/time.Second))
	if left == c.shown {
		return
	}
	c.shown = left
	for y := range 5 {
		line := ""
		for _, d := range strconv.Itoa(left) {
			for x := 2; x >= 0; x-- {
				line += map[bool]string{false: "  ", true: "██"}[(digits[d-'0'][y]-'0')>>x&1 == 1]
			}
			line += "  "
		}
		c.print(7+y, gold, line)
	}
	c.print(13, gold, fmt.Sprintf("Erases %s in %d s.", c.erases, left))
	c.print(14, white, "Press any key to cancel.")
}

// wait takes d, and less when somebody presses a key or the time is over.
func (c *countdown) wait(d time.Duration) {
	if !c.runs {
		time.Sleep(d)
		return
	}
	if c.soon {
		c.soon = false
		return
	}
	for until := time.Now().Add(d); time.Now().Before(until) && !c.pressed; time.Sleep(50 * time.Millisecond) {
		c.look()
		c.paint()
		if c.shown == 0 { // the server says when
			time.Sleep(300 * time.Millisecond)
			return
		}
	}
}

// look sees whether somebody has pressed a key.
func (c *countdown) look() {
	for c.runs {
		var n, got uint32
		if windows.GetNumberOfConsoleInputEvents(c.in, &n) != nil || n == 0 {
			return
		}
		var event struct { // INPUT_RECORD
			kind uint16
			_    uint16
			down int32
			_    [12]byte
		}
		if ok, _, _ := kernel32.NewProc("ReadConsoleInputW").Call(uintptr(c.in), uintptr(unsafe.Pointer(&event)), 1, uintptr(unsafe.Pointer(&got))); ok == 0 {
			return
		}
		c.pressed = c.pressed || event.kind == 1 && event.down != 0
	}
}

// stop: it does not go by itself any more, the web UI has the questions.
func (c *countdown) stop(why string) {
	if !c.runs {
		return
	}
	c.runs = false
	c.clear()
	c.print(1, white, why)
	c.print(3, grey, "Unattended: open this page and pick this machine.")
	c.print(4, grey, c.page)
}

func (c *countdown) size() (width, height int, top int16) {
	var info windows.ConsoleScreenBufferInfo
	if windows.GetConsoleScreenBufferInfo(c.out, &info) != nil {
		return 80, 25, 0
	}
	return int(info.Size.X), int(info.Window.Bottom-info.Window.Top) + 1, info.Window.Top
}

func (c *countdown) clear() {
	_, height, _ := c.size()
	for y := range height {
		c.print(y, grey, "")
	}
}

// print fills a line of the window.
func (c *countdown) print(y int, colour uintptr, text string) {
	width, _, top := c.size()
	line := windows.StringToUTF16(fmt.Sprintf("  %-*.*s", max(1, width-3), max(1, width-3), text))
	windows.SetConsoleCursorPosition(c.out, windows.Coord{Y: top + int16(y)})
	kernel32.NewProc("SetConsoleTextAttribute").Call(uintptr(c.out), colour)
	var n uint32
	windows.WriteConsole(c.out, &line[0], uint32(len(line)-1), &n, nil)
}
