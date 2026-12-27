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

// TestStartSystem erases the boot loaders of an installed Debian: the boot code of BIOS and the EFI partition.
// Then "Start a broken system" starts it with BIOS, UEFI and Secure Boot: the one picked on the page of the machine, or
// the only one, by itself (alone) unless the page cancels that (uefi).
func TestStartSystem(t *testing.T) {
	debian := debianDisk(t)
	n := newTestnet(t)
	logs, api := n.withImages(t)
	for i, name := range []string{"bios", "uefi", "secure", "alone"} {
		t.Run(name, func(t *testing.T) {
			vm, mac := "TestStartSystem-"+name, fmt.Sprintf("52:54:00:8f:00:%02x", i+1)
			disk, serial := n.path(name+".qcow2"), n.path(name+".serial")
			if out, err := exec.Command("sh", "-ec", `qemu-img create -q -f qcow2 -F qcow2 -b "$1" "$2"
				qemu-io -c "write -P 0 0 440" -c "write -z 1M 3M" -c "write -z 4M 124M" "$2"
				cp "$2" "$2.second"`, "sh", debian, disk).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			extra := []string{"-cpu", "host", "-serial", "file:" + serial,
				"-drive", "if=none,id=disk,file=" + disk, "-device", "virtio-blk-pci,drive=disk,bootindex=2"}
			if name == "secure" {
				extra = append(extra, n.secureVM(t, vm, true)...)
			}
			if name == "bios" || name == "secure" {
				extra = append(extra, "-drive", "if=none,id=second,file="+disk+".second", "-device", "virtio-blk-pci,drive=second")
			}
			n.vm(t, vm, mac, name != "bios", 1280, "virtio-net-pci", extra...)
			ip := n.waitLease(t, mac, 90*time.Second)
			t.Cleanup(func() {
				if t.Failed() {
					t.Logf("on failure: %s\nlog: %s", n.screendump(t, vm, vm+"-failed"), api(t, "GET", "/v1/machines/"+mac+"/log", ""))
				}
			})
			menu := fetched(ip, "/client/next", "200")
			logs.wait(t, "menu", 180*time.Second, menu)
			api(t, "PUT", "/v1/machines/"+mac, `{"next":"start-system"}`)
			n.monitor(t, vm, "system_reset")
			logs.waitN(t, "menu again", 2, 180*time.Second, menu)
			asked := fetched(ip, "/client/grub", "200")
			logs.wait(t, "question of GRUB", 60*time.Second, asked) // only the first is in the log
			time.Sleep(2 * time.Second)
			if name == "uefi" {
				api(t, "POST", "/clients/"+mac+"/start", `{"system":""}`)
				time.Sleep(2 * time.Second)
			}
			t.Logf("what it found: %s", n.screendump(t, vm, vm))
			if name != "alone" {
				time.Sleep(6 * time.Second) // it waits
				found := regexp.MustCompile(`"found":\{"state":"menu","systems":\[(?:"[^"]+",)?"([^"]+)"\](?:,"own":"hd\d")?\}`).FindStringSubmatch(api(t, "GET", "/v1/machines", ""))
				if found == nil {
					t.Fatal("the page does not show that it waits")
				}
				t.Logf("found: %s", found[0])
				api(t, "POST", "/clients/"+mac+"/start", `{"system":"`+found[1]+`"}`)
			}
			n.wantSerial(t, serial, "Linux version", 120*time.Second)
			if name == "secure" {
				n.wantSerial(t, serial, "Secure boot enabled", 10*time.Second)
			}
		})
	}
	n.watch()
}

// TestStartNothing: with an empty disk it goes on asking, for minutes, and reboots from the web UI into another image.
func TestStartNothing(t *testing.T) {
	n := newTestnet(t)
	logs, api := n.withImages(t, "debian-trixie")
	for i, name := range []string{"bios", "uefi", "secure"} {
		t.Run(name, func(t *testing.T) {
			vm, mac, disk := "TestStartNothing-"+name, fmt.Sprintf("52:54:00:8f:01:%02x", i+1), n.path(name+".disk")
			sudo(t, "truncate", "-s", "1G", disk)
			extra := []string{"-cpu", "host", "-drive", "if=none,id=disk,format=raw,file=" + disk, "-device", "virtio-blk-pci,drive=disk,bootindex=2"}
			if name == "secure" {
				extra = append(extra, n.secureVM(t, vm, true)...)
			}
			n.vm(t, vm, mac, name != "bios", 1280, "virtio-net-pci", extra...)
			ip := n.waitLease(t, mac, 90*time.Second)
			menu, asked := fetched(ip, "/client/next", "200"), fetched(ip, "/client/grub", "200")
			logs.wait(t, "menu", 180*time.Second, menu)
			api(t, "PUT", "/v1/machines/"+mac, `{"next":"start-system"}`)
			n.monitor(t, vm, "system_reset")
			logs.wait(t, "question of GRUB", 60*time.Second, asked) // only the first is in the log
			time.Sleep(2 * time.Minute)                             // the page shows it only while it asks
			t.Logf("nothing found: %s", n.screendump(t, vm, vm))
			if c := api(t, "GET", "/v1/machines", ""); !strings.Contains(c, `"found":{"state":"menu","systems":[]`) {
				t.Errorf("the page shows %s", c)
			}
			before := logs.count(menu)
			api(t, "PUT", "/v1/machines/"+mac, `{"next":"debian-trixie"}`)
			api(t, "POST", "/v1/machines/"+mac+"/restart", "")
			start := time.Now()
			logs.waitN(t, "menu after the reboot", before+1, 60*time.Second, menu)
			t.Logf("back in the menu after %s", time.Since(start).Round(100*time.Millisecond))
			logs.wait(t, "Debian", 60*time.Second, fetched(ip, "/files/debian-trixie/debian-installer/amd64/initrd.gz", "200"))
			t.Logf("log: %s", api(t, "GET", "/v1/machines/"+mac+"/log", ""))
		})
	}
	n.watch()
}
