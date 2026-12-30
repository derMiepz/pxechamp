//go:build e2e

package e2e

import (
	"bytes"
	"crypto/rand"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestHardwareInfo starts the entry that shows the hardware, without any system of Quick install, on machines with
// 1 GB of RAM: BIOS (by its name in 0.1.0-beta.1), UEFI and Secure Boot. The rows are on the screen and on the page
// of the machine, the disk stays as it is, R restarts and O turns off. The UEFI machine boots from one network card,
// then from another, and stays one machine.
func TestHardwareInfo(t *testing.T) {
	n := quickInstallNet(t)
	logs, api := n.quickInstall(t)
	api(t, "PUT", "/entries/hwinfo", `{"enabled":true}`)
	api(t, "PUT", "/settings", `{"update_time":"04:00","menu_timeout":5,"zero_touch":true}`)
	api(t, "PUT", "/entries/quick-install", `{"picked":[]}`)
	for i, arch := range []string{"bios", "uefi", "secure"} {
		t.Run(arch, func(t *testing.T) {
			vm, mac, next := "hwinfo-"+arch, "52:54:00:96:00:1"+string(rune('0'+i)), "hwinfo"
			known := mac
			disk, before := n.path(arch+".disk"), make([]byte, 8<<20)
			rand.Read(before)
			if err := os.WriteFile(disk, before, 0o644); err != nil {
				t.Fatal(err)
			}
			hw := []string{"-cpu", "host", "-smp", "2", "-drive", "if=none,id=nvme,format=raw,file=" + disk, "-device", "nvme,serial=test,drive=nvme",
				"-uuid", "8f2b6c1e-90d7-4a35-b1e6-7c0d5fa92e4" + string(rune('0'+i)), "-smbios", "type=1,manufacturer=Dell Inc.,product=OptiPlex 7050,serial=ABC123" + string(rune('0'+i))}
			switch arch {
			case "bios":
				next = "hwtest/info-only"
			case "uefi":
				known = "52:54:00:96:00:0a"
				n.vm(t, vm+"-1", known, false, 512, "virtio-net-pci", hw...)
				logs.wait(t, "menu", 120*time.Second, fetched(n.waitLease(t, known, 60*time.Second), "/client/next", "200"))
				n.monitor(t, vm+"-1", "quit")
			}
			if arch != "bios" {
				hw = append(hw, n.secureVM(t, vm, arch == "secure")...)
			}
			n.vm(t, vm, mac, arch != "bios", 1024, "e1000e", hw...)
			defer func() {
				if t.Failed() {
					t.Logf("screen: %s", n.screendump(t, vm, vm+"-failed"))
				}
			}()
			menu := fetched(n.waitLease(t, mac, 90*time.Second), "/client/next", "200")
			logs.wait(t, "menu", 180*time.Second, menu)
			api(t, "PUT", "/v1/machines/"+known, `{"name":"Office","next":"`+next+`"}`)
			n.monitor(t, vm, "system_reset")
			var got string
			for deadline := time.Now().Add(3 * time.Minute); !strings.Contains(got, "nvme0n1"); time.Sleep(time.Second) {
				if time.Now().After(deadline) {
					t.Fatalf("no hardware: %s", got)
				}
				got = api(t, "GET", "/v1/machines/"+known, "")
			}
			t.Log(got)
			secure := map[string]string{"bios": `"label":"TPM","value":"none"`, "uefi": `"Secure Boot","value":"off"`, "secure": `"Secure Boot","value":"on"`}[arch]
			for _, want := range []string{`"CPU"`, "1 GB, 1 of 1 slots", "nvme0n1: 8 MB QEMU", mac + " Intel", `"BIOS"`, secure} {
				if !strings.Contains(got, want) {
					t.Errorf("no %s", want)
				}
			}
			if plans := api(t, "GET", "/install/plans", ""); !strings.Contains(plans, `"key":"8388608|QEMU NVMe Ctrl nvme|test"`) || !strings.Contains(plans, `"has":["nothing that Linux knows"]`) {
				t.Errorf("the disk for an installation: %s", plans[strings.Index(plans, `"machines"`):])
			}
			w := &watchVM{t: t, n: n, vm: vm, mac: mac, api: api}
			w.shows("on the page of this machine now", 60*time.Second)
			t.Logf("%s\n%s", n.screendump(t, vm, vm), w.last)
			for _, want := range []string{"Machine      Dell Inc. OptiPlex 7050", "RAM slots", "Disks        nvme0n1: 8 MB"} {
				if !strings.Contains(w.last.String(), want) {
					t.Errorf("not on the screen: %s", want)
				}
			}
			list := api(t, "GET", "/v1/machines", "")
			if strings.Contains(list, `"install":`) || strings.Contains(list, "Quick install") {
				t.Errorf("it is called Quick install: %s", list)
			}
			if arch == "uefi" && !strings.Contains(list, `"macs":["`+known+`"]`) {
				t.Errorf("not one machine: %s", list)
			}
			menus := logs.count(menu)
			w.press("r") // in the web UI
			logs.waitN(t, "the menu after R", menus+1, 90*time.Second, menu)
			if after, _ := exec.Command("sudo", "cat", disk).Output(); !bytes.Equal(before, after) {
				t.Error("the disk has changed")
			}
			if arch != "secure" {
				return
			}
			api(t, "PUT", "/v1/machines/"+known, `{"next":"hwinfo"}`)
			n.monitor(t, vm, "system_reset")
			time.Sleep(20 * time.Second)
			w.shows("on the page of this machine now", 120*time.Second)
			n.sendkeys(t, vm, "o")
			for start := time.Now(); exec.Command("sudo", "test", "-S", n.path(vm+".mon")).Run() == nil; time.Sleep(time.Second) {
				if time.Since(start) > 30*time.Second {
					t.Fatal("O does not turn it off")
				}
			}
		})
	}
	n.watch()
}
