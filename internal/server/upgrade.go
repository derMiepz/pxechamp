package server

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// The upgrade in the web UI: a daily look for a newer release, and the button that does what
// self-upgrade does and starts the new program in the place of this one.

// upgradeEnv tells the program that is started anew what happened: "new" = it is the new one,
// "failed: WHY" = the new one did not start, so this is the old one again.
const upgradeEnv = "PXECHAMP_UPGRADE"

// newRelease is a newer release, as the web UI shows it.
type newRelease struct {
	Version string `json:"version"`
	URL     string `json:"url"`     // what is new
	By      string `json:"by"`      // who upgrades: web, or by hand with Command: program, package, container
	Command string `json:"command"` // more than one line for a container
	Busy    bool   `json:"busy"`
	Error   string `json:"error"` // why the last try failed

	exe, name, sum string
}

// lookForReleases is the setting for the daily look, on until somebody turns it off.
func lookForReleases(db *sql.DB) bool { return settingOr(db, "look_for_releases", "true") == "true" }

// upgradeState is the newer release for the web UI, nil = there is none, or nobody wants to know.
func (app *webApp) upgradeState() *newRelease {
	app.upgradeMu.Lock()
	defer app.upgradeMu.Unlock()
	if app.newer == nil || !lookForReleases(app.db) {
		return nil
	}
	n := *app.newer
	return &n
}

// firstLook is a minute after the start: the network may come late. After a failed upgrade it is
// at once, for the card that says why.
func (app *webApp) firstLook() {
	if !strings.HasPrefix(os.Getenv(upgradeEnv), "failed: ") {
		time.Sleep(time.Minute)
	}
	app.lookForRelease()
}

// lookForRelease looks for a newer release. Without internet it says so only in the log.
func (app *webApp) lookForRelease() {
	if release == "" || !lookForReleases(app.db) {
		return
	}
	v, name, sum, err := newestRelease()
	if err != nil {
		slog.Info("could not look for a newer release", "err", err)
		return
	}
	app.upgradeMu.Lock()
	defer app.upgradeMu.Unlock()
	if old := app.newer; !newerRelease(v) || old != nil && (old.Busy || old.Version == v) {
		return
	}
	exe, err := program()
	if err != nil {
		slog.Error("upgrade", "err", err)
		return
	}
	n := &newRelease{Version: v, URL: releases + "/tag/v" + v, exe: exe, name: name, sum: sum}
	n.By, n.Command = installedBy(exe)
	switch {
	case n.By != "":
	case unix.Access(exe, unix.W_OK) == nil && unix.Access(filepath.Dir(exe), unix.W_OK) == nil:
		n.By = "web"
	default:
		n.By, n.Command = "program", "sudo "+exe+" self-upgrade"
	}
	if why, failed := strings.CutPrefix(os.Getenv(upgradeEnv), "failed: "); failed {
		n.Error = why
		os.Unsetenv(upgradeEnv)
	}
	app.newer = n
	slog.Info("a newer release is out", "version", v, "this", release, "new", n.URL)
	app.upd.ev.send("images", nil)
}

func (app *webApp) handleUpgrade(w http.ResponseWriter, r *http.Request) {
	app.upgradeMu.Lock()
	defer app.upgradeMu.Unlock()
	switch n := app.newer; {
	case n == nil:
		problem(w, http.StatusConflict, "there is no newer release")
	case n.By != "web":
		problem(w, http.StatusConflict, "PXEChamp can't replace itself here: "+n.Command)
	case n.Busy:
		problem(w, http.StatusConflict, "the upgrade runs already")
	default:
		n.Busy, n.Error = true, ""
		go app.upgrade(*n)
		w.WriteHeader(http.StatusNoContent)
	}
}

// upgrade returns only when it failed: else the new program runs in the place of this one.
func (app *webApp) upgrade(n newRelease) {
	slog.Info("upgrade", "from", release, "to", n.Version)
	err := replaceProgram(n.exe, n.Version, releases+"/download/v"+n.Version+"/"+n.name, n.sum)
	if err == nil {
		app.clients.save()
		app.clients.saveLogs(true)
		err = errors.Join(startAnew(n.exe, "new"), os.Rename(n.exe+".old", n.exe))
	}
	slog.Error("upgrade", "to", n.Version, "err", err)
	app.upgradeMu.Lock()
	app.newer.Busy, app.newer.Error = false, err.Error()
	app.upgradeMu.Unlock()
	app.upd.ev.send("images", nil)
}

// startAnew runs exe in the place of this program, with its arguments and its process id: so
// systemd and a terminal see no end. The kernel closes all files and ports before (Go opens them
// with O_CLOEXEC).
func startAnew(exe, state string) error {
	os.Setenv(upgradeEnv, state)
	return fmt.Errorf("%s: %w", exe, syscall.Exec(exe, os.Args, os.Environ()))
}

// orOld goes back to the old program when serve of the new one does not start (err).
func orOld(err error) error {
	if err == nil || os.Getenv(upgradeEnv) != "new" {
		return err
	}
	exe, err2 := os.Executable()
	if err2 == nil {
		err2 = os.Rename(exe+".old", exe)
	}
	if err2 == nil {
		slog.Error("the new version did not start, back to the old one", "err", err)
		err2 = startAnew(exe, "failed: the new version did not start: "+err.Error())
	}
	return errors.Join(err, err2)
}
