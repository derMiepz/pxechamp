//go:build e2e

package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestWindowsScreen: the page shows the screen of Windows Setup and works its mouse and keys, until the machine restarts.
func TestWindowsScreen(t *testing.T) {
	n, logs := newWindows(t, win11)
	vm, ip := n.windowsSetup(t, logs, win11, true, n.pc11(t, false)...)
	w := &watchVM{t: t, n: n, vm: vm, mac: fmt.Sprintf("52:54:00:99:00:%02x", macs.Load()), api: n.api}
	seen := w.sees("setup", nil)
	w.tap(15) // Tab
	seen = w.sees("tab", seen)
	w.tap("0.7,0.794") // Next
	w.rests()
	seen = w.sees("next", seen)
	w.tap("42+68") // Shift+F10 opens a console
	w.rests()
	seen = w.sees("console", seen)
	menus := func() int { return logs.count(fetched(ip, "/client/next", "200")) }
	before := menus()
	w.page("6", "windows=wpeutil setkeyboardlayout 0407:00000407\n") // a pasted text is right with any layout
	w.page("6", "windows=rem zyZY-/@|\\~^ öß€é\n")
	w.shot("pasted")
	w.page("6", "windows=wpeutil reboot\n")
	logs.waitN(t, "menu", before+1, 180*time.Second, fetched(ip, "/client/next", "200"))
	for start := time.Now(); ; time.Sleep(time.Second) {
		c := n.api(t, "GET", "/v1/machines", "")
		if strings.Contains(c, "Boot from local disk") && !strings.Contains(c, "awaits") {
			break
		}
		if time.Since(start) > time.Minute {
			t.Fatalf("after the restart: %s", c)
		}
	}
	if log := n.api(t, "GET", "/v1/machines/"+w.mac+"/log", ""); !strings.Contains(log, "Screen of Windows Setup ended") {
		t.Errorf("log: %s", log)
	}
	n.watch()
}
