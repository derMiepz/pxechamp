package server

import (
	"bytes"
	"cmp"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// Turning on a machine from the web UI (Wake-on-LAN). Its wish stays until the boot menu takes it.

const (
	quiet      = 5 * time.Minute // without a word for longer, a machine is most likely off
	wakeCounts = time.Hour       // what a machine does later has nothing to do with it
	askAgain   = 9 * time.Second // how often a machine is asked at most, however many look at its page
	enough     = 2               // so many times without an answer in a row, and it is off
	linkUp     = time.Minute     // a machine that starts loses its network again and again, and some switches take 45 seconds then
)

// wakeJSON: the machine was turned on here.
type wakeJSON struct {
	At   *time.Time `json:"at"`
	Came string     `json:"came"` // "" = not yet, network, or disk: its system asked for an address
}

func magicPacket(mac net.HardwareAddr) []byte {
	return append(bytes.Repeat([]byte{0xff}, 6), bytes.Repeat(mac, 16)...)
}

// sendWake sends the magic packet for each MAC 3 times, into the subnet of the interface only.
func sendWake(ifname string, macs ...string) error {
	n, err := interfaceNet(ifname)
	if err != nil {
		return err
	}
	to := &net.UDPAddr{IP: make(net.IP, 4), Port: 9}
	for i := range to.IP {
		to.IP[i] = n.IP[i] | ^n.Mask[i]
	}
	d := net.Dialer{LocalAddr: &net.UDPAddr{IP: n.IP}, Control: bindTo(ifname)}
	conn, err := d.Dial("udp4", to.String())
	if err != nil {
		return err
	}
	defer conn.Close()
	for i := range 3 {
		if i > 0 {
			time.Sleep(100 * time.Millisecond)
		}
		for _, mac := range macs {
			hw, err := net.ParseMAC(mac)
			if err != nil {
				return err
			}
			if _, err := conn.Write(magicPacket(hw)); err != nil {
				return err
			}
		}
	}
	return nil
}

// handleWake turns a machine on.
func (app *webApp) handleWake(w http.ResponseWriter, r *http.Request) {
	cs := app.clients
	cs.mu.Lock()
	c := cs.find(parseMAC(r.PathValue("mac")))
	var mac string
	var macs []string
	if c != nil {
		mac, macs = c.MAC, append([]string{c.MAC}, c.MACs...) // which card it is that wakes it, nobody knows
	}
	cs.mu.Unlock()
	if c == nil {
		problem(w, http.StatusNotFound, "no machine "+r.PathValue("mac"))
		return
	}
	if app.consoles.get(mac) != nil {
		problem(w, http.StatusConflict, "the machine is on")
		return
	}
	n := app.net.Load().Interface
	if app.about.PXE { // else a dev server, which sends nothing into the network
		if err := app.sendWake(n, macs...); err != nil {
			slog.Error("wake", "mac", mac, "interface", n, "err", err)
			problem(w, http.StatusBadGateway, "the packet that turns it on could not be sent: "+err.Error())
			return
		}
	}
	slog.Info("wake", "mac", mac, "interface", n, "sent", app.about.PXE)
	cs.mu.Lock()
	if c := cs.find(mac); c != nil {
		c.woken, c.came, c.rebooted = time.Now(), "", time.Time{}
		if tokenName(r) == "" {
			c.rebooted = c.woken
		}
		cs.tell(c.MAC)
	}
	cs.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// cameBy notes how a machine came that was turned on here. The caller holds mu.
func (cs *clients) cameBy(c *client, how string) {
	if time.Since(c.woken) < wakeCounts && c.came != how && c.came != "network" {
		c.came = how
		if !c.Added { // from its disk it has not booted from here
			c.LastSeen = time.Now().Unix()
		}
		cs.changed(c.MAC)
	}
}

// handleAsk asks a machine whether it is there. Its page does so every 10 seconds while somebody looks at it.
func (app *webApp) handleAsk(w http.ResponseWriter, r *http.Request) {
	cs := app.clients
	cs.mu.Lock()
	c := cs.find(parseMAC(r.PathValue("mac")))
	if c == nil {
		cs.mu.Unlock()
		problem(w, http.StatusNotFound, "no machine "+r.PathValue("mac"))
		return
	}
	mac, ip := c.MAC, cmp.Or(c.addr, c.IP)
	o := app.consoles.get(mac)
	linux := o != nil && o.scr.linux != nil                                       // that says every second that it is there
	skip := !app.about.PXE || ip == "" || linux || time.Since(c.asked) < askAgain // a dev server sends nothing into the network
	if !skip {
		c.asked = time.Now()
	}
	cs.mu.Unlock()
	if !skip {
		got, asked, err := app.ask(app.net.Load().Interface, ip)
		if err != nil {
			problem(w, http.StatusBadGateway, "the machine could not be asked: "+err.Error())
			return
		}
		if asked {
			cs.noteAnswer(mac, ip, got)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// noteAnswer notes which MAC has the address of a machine now, "" = nobody answered. An answer is no proof that it is on: many
// network cards answer in standby. So it only takes back what the silence before it said. Another MAC is silence when it is
// known at this address: a Wi-Fi repeater puts its own in place of all others.
func (cs *clients) noteAnswer(mac, ip, got string) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	c := cs.byMAC[mac]
	if c == nil {
		return
	}
	o, other, d := cs.consoles.get(mac), cs.find(got), cs.devices[got]
	if got == "" || o == nil && (other != nil && other != c || other == nil && d != nil && d.ip == ip) {
		c.silent++
	} else {
		c.silent = 0
	}
	gone := c.gone()
	if gone && o != nil && o.scr.linux == nil {
		cs.consoles.close(mac) // it was turned off in the menu, which says no goodbye
	}
	if gone != c.told {
		c.told = gone
		cs.tell(mac)
	}
}

// linuxGone: its Linux showed its screen, and has ended since. Nobody asked for that here, nor was it an installation: then
// the machine starts again.
func (c *client) linuxGone() bool {
	return c.pass != nil && c.pass.HostKey != "" && !c.pass.Windows && c.restart == "" && c.LastResult != "installed"
}

// gone: the machine does not answer any more, and nothing else was heard of it. Not while it may be starting: then nobody
// answers for a while.
func (c *client) gone() bool {
	starts := c.since
	if c.linuxGone() {
		starts = time.Time{} // since is when that was
	}
	return c.silent >= enough && time.Since(starts) > quiet && time.Since(c.woken) > quiet &&
		time.Since(c.logged) > linkUp // not LastSeen: an open menu keeps that new, also of a machine that was turned off in it
}

// off: the machine is most likely off. An installed system that runs says nothing, so it counts as off, too. One that
// was added counts from when it was in the network last.
func (c *client) off(o *console, install *installNow) bool {
	installing := install != nil && install.State != "done" && install.State != "failed" &&
		!(install.State == "starting" && time.Duration(install.Seconds)*time.Second > 2*quiet) // it never came up
	asks := c.found != nil && c.found.State == "menu" // its GRUB does (startsystem.go)
	if o != nil || installing || asks {
		return false
	}
	last := time.Unix(c.LastSeen, 0)
	if c.Added {
		last = c.answered
	}
	return c.gone() || time.Since(last) > quiet && time.Since(c.since) > quiet
}
