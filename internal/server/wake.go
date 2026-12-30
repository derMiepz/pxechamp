package server

import (
	"bytes"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// Waking up a machine from the web UI (Wake-on-LAN). Its wish stays until the boot menu takes it.

const (
	quiet      = 5 * time.Minute // without a word for longer, a machine is most likely off
	wakeCounts = time.Hour       // what a machine does later has nothing to do with it
)

// wakeJSON: the machine was woken here.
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

// handleWake wakes a machine up.
func (app *webApp) handleWake(w http.ResponseWriter, r *http.Request) {
	if app.planNeedsLogin(w, r) {
		return
	}
	cs := app.clients
	cs.mu.Lock()
	c := cs.find(parseMAC(r.PathValue("mac")))
	var mac string
	var macs []string
	on := false
	if c != nil {
		on = cs.connected(c)
		mac, macs = c.MAC, append([]string{c.MAC}, c.MACs...) // which card it is that wakes it, nobody knows
	}
	cs.mu.Unlock()
	if c == nil {
		problem(w, http.StatusNotFound, "no machine "+r.PathValue("mac"))
		return
	}
	if on {
		problem(w, http.StatusConflict, "the machine is on")
		return
	}
	n := app.net.Load().Interface
	if app.about.PXE { // else a dev server, which sends nothing into the network
		if err := app.sendWake(n, macs...); err != nil {
			slog.Error("wake", "mac", mac, "interface", n, "err", err)
			problem(w, http.StatusBadGateway, "the packet that wakes it up could not be sent: "+err.Error())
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

// cameBy notes how a machine came that was woken here. The caller holds mu.
func (cs *clients) cameBy(c *client, how string) {
	if time.Since(c.woken) < wakeCounts && c.came != how && c.came != "network" {
		c.came = how
		if how == "disk" && c.plan != nil { // somebody may work on it now
			cs.stopPlan(c, "the machine started from its disk")
		}
		if !c.Added { // from its disk it has not booted from here
			c.LastSeen = time.Now().Unix()
		}
		cs.changed(c.MAC)
	}
}

// connected: the machine has a connection to us, so it is on. Not one whose other end is gone: iPXE and most systems close
// none when they end. The caller holds mu.
func (cs *clients) connected(c *client) bool {
	o := cs.consoles.get(c.MAC)
	return o.lives() || o != nil && o.scr.linux == nil && !o.over.Load() || c.found != nil && c.found.State == "menu" // its GRUB (startsystem.go)
}

// off: the machine is most likely off, for the API. An installed system that runs says nothing, so it counts as off, too.
// One that was added counts from when it was in the network last.
func (c *client) off(o *console, install *installNow) bool {
	installing := install != nil && install.State != "done" && install.State != "failed"
	asks := c.found != nil && c.found.State == "menu" // its GRUB does (startsystem.go)
	last := time.Unix(c.LastSeen, 0)
	if c.Added {
		last = c.answered
	}
	return o == nil && !installing && !asks && time.Since(last) > quiet && time.Since(c.since) > quiet
}
