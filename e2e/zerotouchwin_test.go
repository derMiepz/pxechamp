//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestZeroTouchWindows installs Windows 11 Pro on the NVMe disk of a PC that has a SATA disk with data, too. The Hardware
// scan, a Linux, tells the disks, so this shows how Windows calls the same ones. Nobody presses a key at the machine.
// eui64: the NVMe disk has an identifier, as most real ones, which Windows tells instead of the serial number. This one
// ends when Windows writes to the disk.
func TestZeroTouchWindows(t *testing.T) {
	t.Run("serial", func(t *testing.T) { zeroTouchWindows(t, "") })
	t.Run("eui64", func(t *testing.T) { zeroTouchWindows(t, "0x0025385b01b41c2d") })
}

func zeroTouchWindows(t *testing.T, eui64 string) {
	if _, err := os.Stat(filepath.Join(winDir, win11)); err != nil {
		t.Skip(err)
	}
	n := newTestnet(t)
	id, version, _ := strings.Cut(win11, "/")
	dir := n.path("data/entries/" + id)
	os.MkdirAll(dir, 0o755)
	os.Symlink(filepath.Join(winDir, win11), filepath.Join(dir, version))
	os.Symlink(version, dir+"/current")
	logs, api := n.quickInstall(t)
	logs.wait(t, "the share", 10*time.Second, func(l string) bool { return strings.Contains(l, "listen=10.99.0.2:445") })
	api(t, "PUT", "/entries/hwinfo", `{"enabled":true}`)

	data := n.path("data.disk")
	if out, err := exec.Command("sh", "-c", `set -e; mkdir "$1.d"; head -c 20M /dev/urandom >"$1.d/photos"; truncate -s 2G "$1"
		echo 'start=2048, type=linux, name=photos' | /usr/sbin/sfdisk -q -X gpt "$1"; /usr/sbin/mkfs.ext4 -q -L photos -d "$1.d" -E offset=1048576 "$1" 2000M`, "sh", data).CombinedOutput(); err != nil {
		t.Fatalf("the disk with data: %v %s", err, out)
	}
	sum := func() string {
		out, err := exec.Command("sudo", "sha256sum", data).Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	before := sum()
	hw := append([]string{"-cpu", "host", "-smp", "4"}, n.pc11(t, false)...)
	if eui64 != "" {
		hw = append(hw[:len(hw)-1], "nvme,serial=pxechamp,id=nvme", "-device", "nvme-ns,drive=d0,bus=nvme,bootindex=2,eui64="+eui64)
	}
	vm, ip := n.clientHW(t, true, 4096, "e1000e", append(hw, "-drive", "if=none,id=data,format=raw,file="+data, "-device", "ide-hd,drive=data,bus=ide.0,serial=E2EKEEP1")...)
	mac, menu := fmt.Sprintf("52:54:00:99:00:%02x", macs.Load()), fetched(ip, "/client/next", "200")
	defer func() {
		if t.Failed() {
			t.Logf("screen: %s\n%s", n.screendump(t, vm, vm+"-failed"), api(t, "GET", "/v1/machines", ""))
		}
	}()
	logs.wait(t, "menu", 180*time.Second, menu)
	api(t, "PUT", "/v1/machines/"+mac, `{"next":"hwinfo"}`)
	n.monitor(t, vm, "system_reset")
	plans, key := "", []string(nil)
	for deadline := time.Now().Add(3 * time.Minute); key == nil; time.Sleep(time.Second) {
		if time.Now().After(deadline) {
			t.Fatal("no disks from the scan")
		}
		plans = api(t, "GET", "/install/plans", "")
		key = regexp.MustCompile(`"key":("[^"]*\|pxechamp")`).FindStringSubmatch(plans)
	}
	t.Logf("Linux: %s", regexp.MustCompile(`"machines":.*`).FindString(plans))
	system := regexp.MustCompile(`"next":"` + id + `/unattended","image":("[^"]*"),"label":"Windows 11 Pro"`).FindStringSubmatch(plans)
	if system == nil {
		t.Fatalf("no Windows 11 Pro: %.600s", plans)
	}
	api(t, "POST", "/install/plans", `{"confirm":true,"next":"`+id+`/unattended","image":`+system[1]+`,"user":"champ","timezone":"Europe/Vienna","keymap":"de","machines":[{"mac":"`+mac+`","hostname":"winzero","disk":`+key[1]+`}]}`)
	start := time.Now()
	n.monitor(t, vm, "system_reset")
	offer := n.installState(t, vm, mac, "auto", 15*time.Minute)
	disks := regexp.MustCompile(`"disks":.*?\],"keymaps"`).FindString(offer)
	t.Logf("Windows: %s", disks)
	if eui64 != "" && !regexp.MustCompile(`"serial":"0025_385B_01B4_1C2D\.?"`).MatchString(disks) {
		t.Error("not the identifier, so this tests nothing")
	}
	state := regexp.MustCompile(`"state":"(\w+)","percent":\d+,"text":"[^"]*"`)
	for shots := 1; ; shots++ {
		s := state.FindStringSubmatch(api(t, "GET", "/install/"+mac, ""))
		t.Logf("%s %v", time.Since(start).Round(time.Second), s)
		if s != nil && s[1] == "done" {
			break
		}
		if percent := regexp.MustCompile(`"state":"writing","percent":([5-9]|\d\d)`); eui64 != "" && s != nil && percent.MatchString(s[0]) {
			if sum() != before {
				t.Error("the disk with data has changed")
			}
			return
		}
		if s == nil || s[1] == "waiting" || s[1] == "failed" || time.Since(start) > 100*time.Minute {
			t.Fatal("it does not install itself")
		}
		time.Sleep(20 * time.Second)
		n.screendump(t, vm, fmt.Sprintf("%s-%02d", vm, min(shots, 12)))
	}
	t.Logf("installed after %s", time.Since(start).Round(time.Second))
	time.Sleep(3 * time.Minute) // the first sign-in goes on
	t.Log(n.screendump(t, vm, vm+"-desktop"))
	if s := api(t, "GET", "/install/"+mac, ""); !regexp.MustCompile(`"user":"champ","password":"` + randomPassword + `"`).MatchString(s) {
		t.Errorf("no password on the page: %s", s)
	}
	if sum() != before {
		t.Error("the disk with data has changed")
	}
	menus := logs.count(menu)
	n.monitor(t, vm, "system_reset")
	logs.waitN(t, "the menu", menus+1, 180*time.Second, menu)
	time.Sleep(30 * time.Second)
	if s := api(t, "GET", "/v1/machines", ""); strings.Contains(s, `"plan"`) || !strings.Contains(s, `"state":"done"`) || strings.Contains(s, `"stopped"`) {
		t.Errorf("after a restart: %s", s)
	}
}
