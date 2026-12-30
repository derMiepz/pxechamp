package server

import (
	"net/http"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/insomniacslk/dhcp/dhcpv4"
	"github.com/wubbl0rz/pxechamp/internal/dhcp"
	"github.com/wubbl0rz/pxechamp/internal/ui"
)

const (
	maxLogLines = 100
	bootPause   = time.Minute // a machine that was quiet for longer starts a new boot
)

// logLine is one thing the server saw of a boot. The log of the last boot of each machine is in
// memory, logs.go keeps them.
type logLine struct {
	At     time.Time `json:"at"`
	Source string    `json:"source"` // DHCP, TFTP, MENU, HTTP
	Text   string    `json:"text"`
	Bad    bool      `json:"bad"`

	file  string // a file that comes in several requests has one line
	sent  int64
	start bool // maybe the first line of a new boot, the next menu tells
}

// note adds a line to the log of c; the same again is no new line. The caller holds mu.
func (cs *clients) note(c *client, source, text string, bad bool) *logLine {
	// names come from anyone in the LAN
	text = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, text)
	if r := []rune(text); len(r) > 200 {
		text = string(r[:200]) + "…"
	}
	c.logged, c.unsaved, c.silent = time.Now(), true, 0
	cs.tell(c.MAC)
	if n := len(c.log); n > 0 && c.log[n-1].Source == source && c.log[n-1].Text == text {
		return c.log[n-1]
	}
	if len(c.log) >= maxLogLines {
		c.log = slices.Delete(c.log, 0, len(c.log)-maxLogLines+1)
	}
	l := &logLine{At: c.logged, Source: source, Text: text, Bad: bad}
	c.log = append(c.log, l)
	return l
}

// noteDHCP notes an answered request for a boot file. A new boot starts a new log: the firmware
// asks again, or anything asks after a pause. An iPXE that asks after the menu is either the
// network card of a machine that was reset or a system picked in the menu (netboot.xyz): only
// the next menu tells (menuAsked).
func (cs *clients) noteDHCP(c *client, req *dhcpv4.DHCPv4, file string) {
	who := strings.TrimSpace(map[string]string{"bios": "BIOS", "efi": "UEFI"}[c.Arch] + " firmware")
	if dhcp.IsIPXE(req) {
		who = "iPXE"
	}
	text := who + " asked for a boot file: " + path.Base(file)
	again := len(c.log) > 0 && c.log[len(c.log)-1].Text == text
	if req.MessageType() == dhcpv4.MessageTypeDiscover && !dhcp.IsIPXE(req) {
		cs.consoles.close(c.MAC)
	}
	if req.MessageType() == dhcpv4.MessageTypeDiscover && (time.Since(c.logged) > bootPause || !dhcp.IsIPXE(req) && !again) {
		cs.endLog(c)
		c.inMenu = false
	}
	l := cs.note(c, "DHCP", text, false)
	if c.inMenu {
		l.start, c.inMenu = true, false
	}
}

// menuAsked ends the log of the boot before this one.
func (cs *clients) menuAsked(c *client) {
	for i, l := range slices.Backward(c.log) {
		if l.start {
			lines := slices.Clone(c.log[i:])
			c.log, c.unsaved = c.log[:i], true
			cs.endLog(c)
			c.log, c.unsaved, c.inMenu = lines, true, false
			l.start = false
			break
		}
	}
	if c.inMenu {
		cs.endLog(c)
	}
	c.inMenu = true
}

// uses notes that c has the address ip now, and nobody else. nil: a machine not in the list.
func (cs *clients) uses(c *client, ip string) {
	for _, o := range cs.byMAC {
		if o.addr == ip {
			o.addr = ""
		}
	}
	if c != nil {
		c.addr = ip
	}
}

// at finds the machine that has the address ip for sure, or nil.
func (cs *clients) at(ip string) *client {
	for _, c := range cs.byMAC {
		if c.addr == ip && ip != "" {
			return c
		}
	}
	return nil
}

// noteMenu notes that the machine at ip has loaded the menu.
func (cs *clients) noteMenu(ip string) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if c := cs.at(ip); c != nil {
		cs.note(c, "MENU", "Menu loaded", false)
	}
}

// sending notes a file on its way to the machine at ip, size < 0: there is none. The function it
// returns notes how it ended. A file in parts (range requests) is one line that grows; over TFTP
// the firmware asks for the size first and breaks that off: one line, too.
func (cs *clients) sending(ip, source, file string, size int64, parts bool) func(sent int64) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	c, name := cs.at(ip), path.Base(file)
	if c == nil {
		return func(int64) {}
	}
	if size < 0 {
		cs.note(c, source, name+" is missing on the server", true)
		return func(int64) {}
	}
	began := time.Now()
	var l *logLine
	if parts || source == "TFTP" {
		for _, o := range slices.Backward(c.log) {
			if o.Source == source && o.file == file {
				l = o
			}
			if l != nil || o.start {
				break
			}
		}
	}
	if l == nil {
		l = cs.note(c, source, "Sending "+name+", "+ui.Bytes(size), false)
		if parts || source == "TFTP" {
			l.file = file
		}
	}
	return func(sent int64) {
		cs.mu.Lock()
		defer cs.mu.Unlock()
		l.sent += sent
		l.Bad = false
		switch {
		case parts:
			l.Text = name + ": " + ui.Bytes(l.sent) + " sent in parts"
		case sent < size:
			l.Text, l.Bad = name+" stopped at "+ui.Bytes(sent)+" of "+ui.Bytes(size), true
		default:
			l.Text = name + " sent, " + ui.Bytes(size) + " in " + ui.Dur(max(time.Since(began), time.Millisecond))
		}
		c.logged, c.unsaved = time.Now(), true
		cs.tell(c.MAC)
	}
}

// tell sends the browsers an event for a machine, at most one a second. The caller holds mu.
func (cs *clients) tell(mac string) {
	if _, wait := cs.told[mac]; wait {
		cs.told[mac] = true
		return
	}
	cs.told[mac] = false
	cs.ev.send("machine", map[string]string{"mac": mac})
	time.AfterFunc(time.Second, func() {
		cs.mu.Lock()
		defer cs.mu.Unlock()
		more := cs.told[mac]
		delete(cs.told, mac)
		if more {
			cs.tell(mac)
		}
	})
}

// handleClientLog returns the log of the last boot of a machine, the oldest line first.
func (app *webApp) handleClientLog(w http.ResponseWriter, r *http.Request) {
	cs, list := app.clients, []logLine{}
	cs.mu.Lock()
	c := cs.byMAC[parseMAC(r.PathValue("mac"))]
	if c != nil {
		for _, l := range c.log {
			list = append(list, *l)
		}
	}
	cs.mu.Unlock()
	if c == nil {
		problem(w, http.StatusNotFound, "no machine "+r.PathValue("mac"))
		return
	}
	writeJSON(w, list)
}
