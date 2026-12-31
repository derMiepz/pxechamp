//go:build e2e

package e2e

import (
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestZeroTouch: a machine with two disks installs itself after somebody has picked the second one in the web UI, without
// a key at the machine. The first disk stays as it is, and the next start installs nothing.
func TestZeroTouch(t *testing.T) {
	t.Run("uefi", func(t *testing.T) { zeroTouch(t, true, false) })
	t.Run("bios", func(t *testing.T) { zeroTouch(t, false, false) })
	t.Run("nvme", func(t *testing.T) { zeroTouch(t, true, true) }) // two of the same size and model, with an EUI-64
}

// keyAtThree waits until the machine is 3 seconds before it erases its disk, and presses a key that means nothing.
func (n *testnet) keyAtThree(t *testing.T, vm, mac string) {
	t.Helper()
	left := regexp.MustCompile(`"mac":"` + mac + `".*?"left":(\d+)`)
	for deadline, shown := time.Now().Add(60*time.Second), false; ; time.Sleep(100 * time.Millisecond) {
		m := left.FindStringSubmatch(n.api(t, "GET", "/v1/machines", ""))
		if time.Now().After(deadline) {
			t.Fatalf("no countdown: %s", n.screendump(t, vm, vm+"-failed"))
		}
		if m == nil {
			continue
		}
		s, _ := strconv.Atoi(m[1])
		if s < 20 && !shown {
			shown = true
			time.Sleep(400 * time.Millisecond) // not while it draws the next number
			n.screendump(t, vm, vm+"-countdown")
		}
		if s <= 3 {
			n.sendkeys(t, vm, "x")
			t.Logf("a key at %d s", s)
			return
		}
	}
}

func zeroTouch(t *testing.T, uefi, nvme bool) {
	n := quickInstallNet(t)
	logs, api := n.quickInstall(t)
	api(t, "PUT", "/settings", `{"update_time":"04:00","menu_timeout":5,"zero_touch":true}`)
	api(t, "PUT", "/entries/quick-install", `{"picked":["debian-13"]}`)
	api(t, "PUT", "/install/defaults", `{"user":"champ","password":"password1","keymap":"de"}`)
	hw := []string{"-device", "ahci,id=ahci"}
	for i, serial := range []string{"E2EKEEP1", "E2EERASE"} {
		disk := n.path(serial)
		size := 20 + i
		if nvme {
			size = 20
		}
		sh := fmt.Sprintf("head -c 20M /dev/urandom >%s && truncate -s %dG %s", disk, size, disk)
		if out, err := exec.Command("sh", "-c", sh).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		t.Cleanup(func() { exec.Command("sudo", "rm", "-f", disk).Run() })
		device := []string{"-device", fmt.Sprintf("ide-hd,drive=d%d,bus=ahci.%d,serial=%s,bootindex=%d", i, i, serial, i+2)}
		if nvme {
			device = []string{"-device", fmt.Sprintf("nvme,id=n%d,serial=%s", i, serial), "-device", fmt.Sprintf("nvme-ns,drive=d%d,bus=n%d,eui64=0x0025385b01b41c2%d", i, i, i)} // with a bootindex here, OVMF starts from the disks first
		}
		hw = append(append(hw, "-drive", fmt.Sprintf("file=%s,format=raw,if=none,id=d%d,cache=unsafe", disk, i)), device...)
	}
	sum := func() string {
		out, err := exec.Command("sudo", "sha256sum", n.path("E2EKEEP1")).Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	before := sum()
	if out, err := exec.Command("sh", "-c", `head -c 1M "$1" >"$1.before"`, "sh", n.path("E2EERASE")).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if uefi {
		hw = append(hw, n.secureVM(t, "zerotouch", false)...)
	}
	vm, ip := n.clientHW(t, uefi, 2048, "e1000e", append(hw, "-cpu", "host", "-smp", "2")...)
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
	again := func() {
		menus := logs.count(menu)
		n.monitor(t, vm, "system_reset")
		logs.waitN(t, "menu", menus+1, 120*time.Second, menu)
	}
	// taken back when the installer has it already
	allow()
	api(t, "PUT", "/v1/machines/"+mac, `{"next":""}`)
	n.installState(t, vm, mac, "waiting", 10*time.Second)
	time.Sleep(35 * time.Second) // more than the countdown
	if s := api(t, "GET", "/install/"+mac, ""); !strings.Contains(s, `"state":"waiting"`) {
		t.Fatalf("it goes on: %s", s)
	}
	n.screendump(t, vm, vm+"-taken-back")
	again()
	// somebody at the machine is stronger, even with a key that means nothing
	allow()
	n.keyAtThree(t, vm, mac)
	n.installState(t, vm, mac, "keyboard", 10*time.Second)
	time.Sleep(6 * time.Second) // what it says then stays there
	n.screendump(t, vm, vm+"-stopped")
	if out, err := exec.Command("sudo", "cmp", "-n", "1M", n.path("E2EERASE"), n.path("E2EERASE.before")).CombinedOutput(); err != nil {
		t.Errorf("something was erased: %v %s", err, out)
	}
	again()
	start := time.Now()
	menus = logs.count(menu)
	allow()
	n.screendump(t, vm, vm+"-auto")
	n.installState(t, vm, mac, "done", 240*time.Second)
	t.Logf("installed after %s", time.Since(start).Round(time.Second))
	for deadline := time.Now().Add(120 * time.Second); logs.count(menu) < menus+2; time.Sleep(time.Second) {
		if time.Now().After(deadline) {
			t.Errorf("it does not restart from the network: %s", n.screendump(t, vm, vm+"-restart"))
			break
		}
	}
	got := n.waitLogin(t, vm, ip, login{"champ", "password1"})
	if !strings.Contains(got, "root=yes") {
		t.Error(got)
	}
	if out, err := n.ssh(ip, login{"champ", "password1"}, "hostname; lsblk -nro SERIAL,MOUNTPOINT,PKNAME,NAME; findmnt -no SOURCE /; tail -n +1 /sys/block/nvme*/wwid /sys/block/nvme*/eui /sys/block/nvme*/nguid 2>&1; cd /sys/firmware/efi/efivars && for f in BootCurrent-* BootOrder-* Boot0*; do echo ${f%%-*} $(od -An -v -tx1 $f | tr -d ' \\n'); done; true"); err != nil || !strings.HasPrefix(out, "zero\n") {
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

// TestZeroTouchTwo: two machines, picked together, go on from their menu at once. Their disks have the same size and model
// and come in another order. Each gets its own name on its own disk.
func TestZeroTouchTwo(t *testing.T) {
	n := quickInstallNet(t)
	logs, api := n.quickInstall(t)
	api(t, "PUT", "/settings", `{"update_time":"04:00","menu_timeout":5,"zero_touch":true}`)
	api(t, "PUT", "/entries/quick-install", `{"picked":["debian-13"]}`)
	api(t, "PUT", "/install/defaults", `{"user":"champ","password":"password1","keymap":"de"}`)
	api(t, "PUT", "/entries/hwinfo", `{"enabled":true}`)
	type pc struct{ vm, mac, ip, keep, erase, sum string }
	sum := func(file string) string {
		out, err := exec.Command("sudo", "sha256sum", n.path(file)).Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	var pcs []*pc
	for i, name := range []string{"zero-a", "zero-b"} {
		p := &pc{vm: name, mac: fmt.Sprintf("52:54:00:99:00:%02x", macs.Add(1)), keep: fmt.Sprintf("E2EKEEP%d", i), erase: fmt.Sprintf("E2EERAS%d", i)}
		hw := []string{"-cpu", "host", "-smp", "2", "-device", "ahci,id=ahci"}
		for port, serial := range [][]string{{p.keep, p.erase}, {p.erase, p.keep}}[i] {
			if out, err := exec.Command("sh", "-c", `head -c 20M /dev/urandom >"$1" && truncate -s 20G "$1"`, "sh", n.path(serial)).CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
			t.Cleanup(func() { exec.Command("sudo", "rm", "-f", n.path(serial)).Run() })
			hw = append(hw, "-device", fmt.Sprintf("ide-hd,drive=d%d,bus=ahci.%d,serial=%s", port, port, serial),
				"-drive", fmt.Sprintf("file=%s,format=raw,if=none,id=d%d,cache=unsafe", n.path(serial), port))
		}
		p.sum = sum(p.keep)
		n.vm(t, p.vm, p.mac, true, 2048, "e1000e", append(hw, n.secureVM(t, name, false)...)...)
		p.ip = n.waitLease(t, p.mac, 60*time.Second)
		pcs = append(pcs, p)
	}
	menu := func(p *pc) func(string) bool { return fetched(p.ip, "/client/next", "200") }
	for _, p := range pcs {
		logs.wait(t, "menu", 180*time.Second, menu(p))
		api(t, "PUT", "/v1/machines/"+p.mac, `{"next":"hwinfo"}`)
		n.monitor(t, p.vm, "system_reset")
	}
	var list []string
	for i, p := range pcs {
		var key []string
		for range 180 {
			if key = regexp.MustCompile(`"key":("[^"]*\|` + p.erase + `")`).FindStringSubmatch(api(t, "GET", "/install/plans", "")); key != nil {
				break
			}
			time.Sleep(time.Second)
		}
		if key == nil {
			t.Fatalf("no disk %s: %s", p.erase, api(t, "GET", "/install/plans", ""))
		}
		list = append(list, fmt.Sprintf(`{"mac":"%s","hostname":"lab-%d","disk":%s}`, p.mac, i+1, key[1]))
	}
	menus := []int{logs.count(menu(pcs[0])), logs.count(menu(pcs[1]))} // together: a menu goes on by itself after a while
	for _, p := range pcs {
		n.monitor(t, p.vm, "system_reset")
	}
	for i, p := range pcs {
		logs.waitN(t, "menu", menus[i]+1, 120*time.Second, menu(p))
	}
	time.Sleep(3 * time.Second) // their screens connect
	api(t, "POST", "/install/plans", `{"confirm":true,"next":"quick-install","image":"debian-13","user":"champ","timezone":"Europe/Vienna","keymap":"de","machines":[`+strings.Join(list, ",")+`]}`)
	start := time.Now()
	for _, p := range pcs {
		api(t, "POST", "/v1/machines/"+p.mac+"/now", "")
	}
	for i, p := range pcs {
		n.installState(t, p.vm, p.mac, "done", 300*time.Second)
		t.Logf("%s after %s", p.vm, time.Since(start).Round(time.Second))
		n.waitLogin(t, p.vm, p.ip, login{"champ", "password1"})
		root := `hostname; lsblk -ndo SERIAL /dev/$(lsblk -no PKNAME $(findmnt -no SOURCE /))`
		if out, err := n.ssh(p.ip, login{"champ", "password1"}, root); err != nil || strings.Join(strings.Fields(out), " ") != fmt.Sprintf("lab-%d %s", i+1, p.erase) {
			t.Errorf("%s: %v %q", p.vm, err, out)
		}
		if sum(p.keep) != p.sum {
			t.Errorf("%s: the other disk has changed", p.vm)
		}
	}
}
