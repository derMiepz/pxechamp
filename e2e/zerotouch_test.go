//go:build e2e

package e2e

import (
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestZeroTouch: a machine with two disks installs itself after somebody has picked the second one in the web UI, without
// a key at the machine. The first disk stays as it is, and the next start installs nothing.
func TestZeroTouch(t *testing.T) {
	n := quickInstallNet(t)
	logs, api := n.quickInstall(t)
	api(t, "PUT", "/entries/quick-install", `{"picked":["debian-13"]}`)
	api(t, "PUT", "/install/defaults", `{"user":"champ","password":"password1","keymap":"de"}`)
	hw := []string{"-device", "ahci,id=ahci"}
	for i, serial := range []string{"E2EKEEP1", "E2EERASE"} {
		disk := n.path(serial)
		sh := fmt.Sprintf("head -c 20M /dev/urandom >%s && truncate -s %dG %s", disk, 20+i, disk)
		if out, err := exec.Command("sh", "-c", sh).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		t.Cleanup(func() { exec.Command("sudo", "rm", "-f", disk).Run() })
		hw = append(hw, "-device", fmt.Sprintf("ide-hd,drive=d%d,bus=ahci.%d,serial=%s,bootindex=%d", i, i, serial, i+2),
			"-drive", fmt.Sprintf("file=%s,format=raw,if=none,id=d%d,cache=unsafe", disk, i))
	}
	sum := func() string {
		out, err := exec.Command("sudo", "sha256sum", n.path("E2EKEEP1")).Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	before := sum()
	vm, ip := n.clientHW(t, true, 2048, "e1000e", append(append(hw, n.secureVM(t, "zerotouch", false)...), "-cpu", "host", "-smp", "2")...)
	mac, menu := fmt.Sprintf("52:54:00:99:00:%02x", macs.Load()), fetched(ip, "/client/next", "200")
	logs.wait(t, "menu", 180*time.Second, menu)

	// the installer comes up once, and PXEChamp knows the disks
	api(t, "PUT", "/v1/machines/"+mac, `{"next":"quick-install"}`)
	n.monitor(t, vm, "system_reset")
	n.installState(t, vm, mac, "waiting", 180*time.Second)
	key := ""
	for range 30 {
		if key = regexp.MustCompile(`"key":"([^"]*E2EERASE)"`).FindString(api(t, "GET", "/install/plans", "")); key != "" {
			break
		}
		time.Sleep(time.Second)
	}
	if key == "" {
		t.Fatalf("no disk: %s", api(t, "GET", "/install/plans", ""))
	}
	menus := logs.count(menu)
	n.monitor(t, vm, "system_reset")
	logs.waitN(t, "menu", menus+1, 120*time.Second, menu)
	allow := func() {
		t.Helper()
		api(t, "POST", "/install/plans", `{"confirm":true,"next":"quick-install","image":"debian-13","user":"champ","timezone":"Europe/Vienna","keymap":"de","machines":[{"mac":"`+mac+`","hostname":"zero","disk":`+strings.TrimPrefix(key, `"key":`)+`}]}`)
		n.monitor(t, vm, "system_reset")
		n.installState(t, vm, mac, "auto", 180*time.Second)
	}
	// somebody at the machine is stronger, even with a key that means nothing
	allow()
	n.waitScreen(t, vm, 60*time.Second, shows(0xe8, 0xb0, 0x20)) // the frame of the overview, with the line that says so
	n.sendkeys(t, vm, "x")
	n.installState(t, vm, mac, "keyboard", 10*time.Second)
	time.Sleep(6 * time.Second) // what it says then stays there
	n.screendump(t, vm, vm+"-stopped")
	menus = logs.count(menu)
	n.monitor(t, vm, "system_reset")
	logs.waitN(t, "menu", menus+1, 120*time.Second, menu)
	start := time.Now()
	menus = logs.count(menu)
	allow()
	n.screendump(t, vm, vm+"-auto")
	n.installState(t, vm, mac, "done", 240*time.Second)
	t.Logf("installed after %s", time.Since(start).Round(time.Second))
	logs.waitN(t, "restart", menus+2, 90*time.Second, menu)
	got := n.waitLogin(t, vm, ip, login{"champ", "password1"})
	if !strings.Contains(got, "root=yes") {
		t.Error(got)
	}
	if out, err := n.ssh(ip, login{"champ", "password1"}, "hostname; lsblk -nro SERIAL,MOUNTPOINT,PKNAME,NAME; findmnt -no SOURCE /"); err != nil || !strings.HasPrefix(out, "zero\n") {
		t.Errorf("%v %s", err, out)
	} else {
		t.Log(out)
	}
	if sum() != before {
		t.Error("the other disk has changed")
	}

	// once more from the network: the menu, and no installer
	menus = logs.count(menu)
	n.monitor(t, vm, "system_reset")
	logs.waitN(t, "menu", menus+1, 120*time.Second, menu)
	time.Sleep(20 * time.Second)
	if s := api(t, "GET", "/v1/machines", ""); strings.Contains(s, `"plan"`) || !strings.Contains(s, `"state":"done"`) {
		t.Errorf("after a restart: %s", s)
	}
}
