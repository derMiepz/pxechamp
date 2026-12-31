package server

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Restarting a machine, so that it boots what is picked next: one whose Linux shows its screen (restart in watcher.c),
// or that is in Windows Setup (watcher/windows/restart.go), or whose GRUB asks what to start (startsystem.go).

// restart returns what decides where the machine boots from then: "network", or "order", that of its firmware.
func (c *console) restart() (string, error) {
	s, err := c.client.NewSession()
	if err != nil {
		return "", err
	}
	defer s.Close()
	defer time.AfterFunc(10*time.Second, func() { s.Close() }).Stop()
	out, _ := s.StdoutPipe()
	if err := s.Start("restart"); err != nil {
		return "", err
	}
	b := make([]byte, len("restart network"))
	n, _ := io.ReadAtLeast(out, b, len("restart order"))
	boots, ok := strings.CutPrefix(strings.TrimSpace(string(b[:n])), "restart ")
	if !ok { // started before an update of PXEChamp, it takes this for the name of a terminal
		return "", errors.New("no answer")
	}
	return boots, nil
}

// handleRestart restarts a machine. Its wish stays until the boot menu takes it.
func (app *webApp) handleRestart(w http.ResponseWriter, r *http.Request) {
	if app.planNeedsLogin(w, r) {
		return
	}
	mac := parseMAC(r.PathValue("mac"))
	c, cs := app.consoles.linux()[mac], app.clients
	cs.mu.Lock()
	cl := cs.byMAC[mac]
	under := cl != nil && cl.restart != "" && time.Since(cl.since) < 5*time.Minute // as long as the page waits
	grub := cl != nil && cl.found != nil && cl.found.State == "menu"
	cs.mu.Unlock()
	if !grub && !under && c == nil {
		problem(w, http.StatusNotFound, "there is no Linux and no Windows Setup that shows its screen")
		return
	}
	// the web UI asks before it breaks off an installation, a script can't answer
	if i := app.installs.now(mac); !grub && i != nil && tokenName(r) != "" && !slices.Contains([]string{"waiting", "done", "failed"}, i.State) {
		what := map[bool]string{true: "Windows Unattended", false: "Quick install"}[i.Unattended]
		problem(w, http.StatusConflict, what+" runs on this machine, reboot it in the web UI")
		return
	}
	if under {
		problem(w, http.StatusConflict, "the machine reboots already")
		return
	}
	boots, source, err := "order", "MENU", error(nil)
	windows := !grub && c.scr.linux.Windows
	if !grub {
		source = "LINUX"
		boots, err = c.restart()
	}
	if err != nil {
		slog.Error("restart", "mac", mac, "err", err)
		if windows && strings.HasPrefix(err.Error(), "ssh: command") { // the program refuses it
			problem(w, http.StatusBadGateway, "Windows Setup was started before the update of PXEChamp, reboot it at the machine")
			return
		}
		problem(w, http.StatusBadGateway, "the machine does not answer, reboot it there")
		return
	}
	text := "Rebooted in the web UI"
	if name := tokenName(r); name != "" {
		text = "Rebooted with the API token " + name
	}
	if boots != "network" {
		text += ", its firmware decides what it boots from"
	}
	slog.Info("restart", "mac", mac, "boots", boots)
	cs.mu.Lock()
	if cl := cs.byMAC[mac]; cl != nil {
		if grub { // it asks once a second
			cs.finds(cl, &found{State: "reboots", Systems: []string{}}, 5*time.Minute)
		}
		cl.restart, cl.since, cl.rebooted, cl.installer = boots, time.Now(), time.Time{}, time.Time{}
		if tokenName(r) == "" {
			cl.rebooted = time.Now()
		}
		cl.restarted = cs.note(cl, source, text, false)
	}
	cs.mu.Unlock()
	if windows {
		app.installs.cutOff(mac)
	}
	w.WriteHeader(http.StatusNoContent)
}
