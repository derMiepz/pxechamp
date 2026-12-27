package server

import (
	"bytes"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/wubbl0rz/pxechamp/internal/isofs"
)

// "Start a broken system" on the page of its machine: its GRUB says what it has found and asks for a choice until
// somebody has made one, here or at its monitor (entries/start-system/grub.cfg).

const startSystem = "Start a broken system" // its name

// found is what the page shows of it, nil = its menu shows only at the monitor.
type found struct {
	State   string   `json:"state"`             // starting, menu, started, reboots
	Systems []string `json:"systems"`           // started: the one
	Own     string   `json:"own,omitempty"`     // the disk that GRUB came from, hd0: not one of the machine
	Seconds int      `json:"seconds,omitempty"` // until the only one starts by itself
	asked   []string // all that GRUB has named
	cancel  bool     // it shall not
	pick    int      // the number of the one to start, -1 = none
	started time.Time
	quiet   *time.Timer
}

// finds shows f, until GRUB is silent for so long (0 = for good). The caller holds mu.
func (cs *clients) finds(c *client, f *found, silent time.Duration) {
	if c.found != nil && c.found.quiet != nil {
		c.found.quiet.Stop()
	}
	if c.found = f; silent > 0 {
		f.quiet = time.AfterFunc(silent, func() {
			cs.mu.Lock()
			defer cs.mu.Unlock()
			if c.found == f {
				c.found = nil
				cs.tell(c.MAC)
			}
		})
	}
	cs.tell(c.MAC)
}

// handleGrub answers GRUB, without a login. The names are from the disks of the machine: only text.
func (app *webApp) handleGrub(w http.ResponseWriter, r *http.Request) {
	cs, q := app.clients, r.URL.Query()
	cs.mu.Lock()
	defer cs.mu.Unlock()
	c, systems, left, answer := cs.at(remoteIP(r)), q["s"], len(q.Get("t")), "none"
	if c == nil || len(systems) > 50 || len(r.URL.RawQuery) > 5000 {
		http.NotFound(w, r)
		return
	}
	c.mute = false
	f, again := c.found, false
	if f == nil || f.State != "menu" { // iPXE is gone, but says no goodbye on UEFI
		cs.consoles.close(c.MAC)
	}
	switch {
	case q.Has("menu"): // somebody is at the monitor
		cs.finds(c, nil, 0)
	case f != nil && f.State == "reboots":
		answer = "boot"
	case f != nil && f.State == "menu" && f.cancel && (left > 0 || q.Has("start")):
		answer = "wait"
		f.quiet.Reset(10 * time.Second)
	case q.Has("start") && len(systems) > 0:
		cs.finds(c, &found{State: "started", Systems: systems[:1]}, 0)
	case f != nil && time.Since(f.started) < 3*time.Second && slices.Equal(f.asked, systems): // UEFI fetches it twice
		answer = fmt.Sprint(f.pick)
	case f == nil || f.State != "menu" || !slices.Equal(f.asked, systems):
		text := "Found on the disks: " + strings.Join(systems, ", ")
		if len(systems) == 0 {
			text = "No system found on the disks"
		}
		cs.note(c, "MENU", text, false)
		cs.finds(c, &found{State: "menu", Own: q.Get("own"), Systems: append([]string{}, systems...), Seconds: left, asked: systems, pick: -1}, 10*time.Second)
	case f.pick >= 0:
		answer = fmt.Sprint(f.pick)
		cs.note(c, "MENU", "Picked here: "+systems[f.pick], false)
		cs.finds(c, &found{State: "started", Systems: systems[f.pick : f.pick+1], asked: systems, pick: f.pick, started: time.Now()}, 0)
	case f.Seconds != left:
		now := *f // the old one may be on its way to a page
		now.Seconds = left
		cs.finds(c, &now, 10*time.Second)
		again = true
	default:
		f.quiet.Reset(10 * time.Second)
		again = true
	}
	if sw, ok := w.(*statusWriter); ok {
		sw.again = again
	}
	fmt.Fprintf(w, "answer=%-4s\n", answer) // always as long: UEFI asks for the size first
}

// startAlone: the GRUB of the machine at ip never asked the last time. The firmware may have no HTTP or hang in it, and
// only our own GRUB is patched for that, not the signed one. Without addresses in its file it shows its menu at once.
func (cs *clients) startAlone(ip string) bool {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	c := cs.at(ip)
	return c != nil && c.alone
}

// handleStartFound picks one of the systems, or none: the only one does not start by itself then. GRUB fetches that
// within a second or two.
func (app *webApp) handleStartFound(w http.ResponseWriter, r *http.Request) {
	var req struct{ System string }
	if !readJSON(w, r, &req) {
		return
	}
	app.clients.mu.Lock()
	defer app.clients.mu.Unlock()
	c := app.clients.byMAC[parseMAC(r.PathValue("mac"))]
	if c == nil || c.found == nil || c.found.State != "menu" || req.System != "" && !slices.Contains(c.found.Systems, req.System) {
		problem(w, http.StatusConflict, "the machine does not ask for it any more")
		return
	}
	if req.System == "" {
		now := *c.found
		now.Seconds, now.cancel = 0, true
		app.clients.finds(c, &now, 10*time.Second)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	c.found.pick = slices.Index(c.found.Systems, req.System)
	w.WriteHeader(http.StatusNoContent)
}

// grubFS writes two addresses into grub.cfg, which is inside the programs: that of PXEChamp and that of the machine,
// as iPXE knows it (IP/NETMASK). On UEFI GRUB can't find them out.
type grubFS struct {
	fs.FS
	base, machine string
}

func (g grubFS) Open(name string) (fs.File, error) {
	b, err := fs.ReadFile(g.FS, name)
	if err != nil {
		return nil, err
	}
	ip, mask, _ := strings.Cut(g.machine, "/")
	if m := net.ParseIP(mask).To4(); m != nil && net.ParseIP(ip).To4() != nil {
		place := []byte("@" + strings.Repeat(".", 62))
		ones, _ := net.IPMask(m).Size()
		if s := fmt.Sprintf("%-63s", fmt.Sprintf("%s %s/%d ", g.base, ip, ones)); len(s) == len(place) {
			b = bytes.ReplaceAll(b, place, []byte(s))
		}
	}
	return isofs.File(name, bytes.NewReader(b)), nil
}
