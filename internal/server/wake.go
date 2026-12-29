package server

import (
	"bytes"
	"log/slog"
	"net"
	"net/http"
	"syscall"
	"time"
)

// Turning on a machine from the web UI (Wake-on-LAN). Its wish stays until the boot menu takes it.

const (
	quiet      = 5 * time.Minute  // without a word for longer, a machine is most likely off
	lost       = 30 * time.Second // for one whose Linux showed its screen: that tells every second that it is there
	wakeCounts = time.Hour        // what a machine does later has nothing to do with it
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
	// the address alone does not tell the interface: Ethernet and Wi-Fi can be in the same subnet
	d := net.Dialer{LocalAddr: &net.UDPAddr{IP: n.IP}, Control: func(_, _ string, c syscall.RawConn) (err error) {
		if e := c.Control(func(fd uintptr) { err = syscall.BindToDevice(int(fd), ifname) }); e != nil {
			return e
		}
		return err
	}}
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
		cs.seen(c.MAC, "")
	}
}

// off: the machine is most likely off. An installed system that runs says nothing, so it counts as off, too.
func (c *client) off(o *console, install *installNow) bool {
	installing := install != nil && install.State != "done" && install.State != "failed"
	asks := c.found != nil && c.found.State == "menu" // its GRUB does (startsystem.go)
	wait := quiet
	if p := c.pass; p != nil && p.HostKey != "" && !p.Windows && c.restart == "" && c.LastResult != "installed" {
		wait = lost // one that starts again, or its network, may take longer: turning it on does no harm then
	}
	return o == nil && !installing && !asks && time.Since(time.Unix(c.LastSeen, 0)) > wait && time.Since(c.since) > wait
}
