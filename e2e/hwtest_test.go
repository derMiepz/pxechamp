//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestHardwareTest runs the hardware test for a minute on a BIOS and a UEFI client with the
// least RAM it takes, and shows what a client with less gets. Both have a SATA and an NVMe disk:
// PASS on the first, FAIL on the second, whose NVMe disk reports a failure during the test.
func TestHardwareTest(t *testing.T) {
	n := newTestnet(t)
	data := n.path("data")
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", data).Run() })
	bin := build(t, n.dir)
	os.MkdirAll(filepath.Join(data, "entries"), 0o755)
	if exec.Command("cp", "-a", filepath.Join(cacheDir, "entries/systemrescue"), filepath.Join(data, "entries")).Run() != nil {
		sudo(t, bin, "update", "--data", data, "systemrescue")
	}
	logs, api := n.loggedIn(bin, data)
	api(t, "PUT", "/entries/hwtest", `{"enabled":true}`)
	const sfs = "/files/hwtest/sysresccd/x86_64/airootfs.sfs"
	t.Run("clients", func(t *testing.T) {
		for i, c := range []struct {
			name   string
			memMiB int
		}{{"bios", 3584}, {"uefi", 3584}, {"small", 2048}} {
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				vm, mac := "TestHardwareTest-"+c.name, fmt.Sprintf("52:54:00:96:00:%02x", i+1)
				disk := n.path(vm + ".disk")
				if err := os.WriteFile(disk, make([]byte, 1<<20), 0o644); err != nil {
					t.Fatal(err)
				}
				n.vm(t, vm, mac, c.name == "uefi", c.memMiB, "virtio-net-pci", "-cpu", "host", "-smp", "2",
					"-drive", "if=none,id=sata,format=raw,snapshot=on,file="+disk, "-device", "ahci,id=ahci", "-device", "ide-hd,bus=ahci.0,drive=sata",
					"-drive", "if=none,id=nvme,format=raw,snapshot=on,file="+disk, "-device", "nvme,id=nvme0,serial=test,drive=nvme")
				ip := n.waitLease(t, mac, 60*time.Second)
				logs.wait(t, "menu", 120*time.Second, fetched(ip, "/client/next", "200"))
				api(t, "PUT", "/v1/machines/"+mac, `{"next":"hwtest/1-min"}`)
				n.monitor(t, vm, "system_reset")
				logs.wait(t, "memcheck", 180*time.Second, fetched(ip, "/files/hwtest/memcheck", "200"))
				if c.name == "small" {
					time.Sleep(30 * time.Second)
					t.Log(n.screendump(t, vm, vm))
					if logs.count(fetched(ip, sfs, "200")) > 0 {
						t.Error("it went on with too little memory")
					}
					return
				}
				logs.wait(t, sfs, 180*time.Second, fetched(ip, sfs, "200"))
				t.Log(n.waitScreen(t, vm, 180*time.Second, barShown(0, 0, 170)))
				time.Sleep(10 * time.Second)
				t.Log(n.screendump(t, vm, vm+"-running"))
				if c.name == "uefi" {
					n.monitor(t, vm, "qom-set /machine/peripheral/nvme0 smart_critical_warning 4")
					t.Log(n.waitScreen(t, vm, 120*time.Second, barShown(170, 0, 0)))
					return
				}
				t.Log(n.waitScreen(t, vm, 120*time.Second, barShown(0, 170, 0)))

				// Ctrl-C, twice, ends a test at once
				n.sendkeys(t, vm, "h", "w", "t", "e", "s", "t", "spc", "5", "ret")
				n.waitScreen(t, vm, 30*time.Second, barShown(0, 0, 170))
				time.Sleep(15 * time.Second)
				start := time.Now()
				n.sendkeys(t, vm, "ctrl-c")
				t.Log(n.screendump(t, vm, vm+"-stopping"))
				n.sendkeys(t, vm, "ctrl-c")
				for barShown(170, 85, 0)(n.screendump(t, vm, vm+"-stopped")) != nil && time.Since(start) < time.Minute {
					time.Sleep(100 * time.Millisecond)
				}
				took := time.Since(start)
				t.Logf("stopped after %.1f s", took.Seconds())
				if took > 2500*time.Millisecond {
					t.Error("Ctrl-C takes too long")
				}
				n.sendkeys(t, vm, "p", "g", "r", "e", "p", "spc", "minus", "c", "spc", "s", "t", "r", "e", "s", "s", "ret")
				time.Sleep(time.Second)
				t.Log(n.screendump(t, vm, vm+"-stopped"))
			})
		}
	})
	n.watch()
}

// TestHardwareTestReport runs the hardware test for a minute. The page of the machine follows it, the
// network is cut off in the middle until the test is over, and the result arrives afterwards.
func TestHardwareTestReport(t *testing.T) {
	n := newTestnet(t)
	data := n.path("data")
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", data).Run() })
	bin := build(t, n.dir)
	os.MkdirAll(filepath.Join(data, "entries"), 0o755)
	if exec.Command("cp", "-a", filepath.Join(cacheDir, "entries/systemrescue"), filepath.Join(data, "entries")).Run() != nil {
		sudo(t, bin, "update", "--data", data, "systemrescue")
	}
	logs, api := n.loggedIn(bin, data)
	api(t, "PUT", "/entries/hwtest", `{"enabled":true}`)
	const vm, mac = "TestHardwareTestReport", "52:54:00:96:00:09"
	n.vm(t, vm, mac, false, 3584, "virtio-net-pci", "-cpu", "host", "-smp", "2")
	ip := n.waitLease(t, mac, 60*time.Second)
	logs.wait(t, "menu", 120*time.Second, fetched(ip, "/client/next", "200"))
	api(t, "PUT", "/v1/machines/"+mac, `{"next":"hwtest/1-min"}`)
	n.monitor(t, vm, "system_reset")
	waitFor := func(want string, timeout time.Duration) {
		t.Helper()
		var got string
		for deadline := time.Now().Add(timeout); time.Now().Before(deadline); time.Sleep(time.Second) {
			if got = api(t, "GET", "/v1/machines", ""); strings.Contains(got, want) {
				t.Logf("%s: %s", time.Now().Format(time.TimeOnly), got)
				return
			}
		}
		t.Fatalf("no %s within %s: %s", want, timeout, got)
	}
	waitFor(`"hwtest":{"state":"running"`, 5*time.Minute)
	time.Sleep(15 * time.Second)
	sudo(t, "ip", "-n", ns, "link", "set", "v-server", "down")
	t.Log(n.waitScreen(t, vm, 90*time.Second, barShown(0, 170, 0)))
	waitFor(`"silent":true`, 90*time.Second)
	sudo(t, "ip", "-n", ns, "link", "set", "v-server", "up")
	waitFor(`"hwtest":{"state":"passed"`, 60*time.Second)
}

// barShown checks for the bar of the hardware test in a color: blue while it runs, green for PASS.
func barShown(r, g, b uint32) func(string) error {
	return func(file string) error {
		img, err := decode(file)
		if err != nil {
			return err
		}
		size, hits := img.Bounds(), 0
		for y := size.Min.Y; y < size.Max.Y; y++ {
			if pr, pg, pb, _ := img.At(size.Max.X-4, y).RGBA(); pr>>8 == r && pg>>8 == g && pb>>8 == b {
				hits++
			}
		}
		if hits < size.Dy()/20 {
			return fmt.Errorf("%d rows of the bar, not the screen of the test", hits)
		}
		return nil
	}
}

// TestHardwareInfo boots a machine from one network card, then from another: it stays one machine, whose next boot
// "Info only" tells its hardware.
func TestHardwareInfo(t *testing.T) {
	n := newTestnet(t)
	data := n.path("data")
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", data).Run() })
	bin := build(t, n.dir)
	os.MkdirAll(filepath.Join(data, "entries"), 0o755)
	if exec.Command("cp", "-a", filepath.Join(cacheDir, "entries/systemrescue"), filepath.Join(data, "entries")).Run() != nil {
		sudo(t, bin, "update", "--data", data, "systemrescue")
	}
	logs, api := n.loggedIn(bin, data)
	api(t, "PUT", "/entries/hwtest", `{"enabled":true}`)
	const mac1, mac2 = "52:54:00:96:00:0a", "52:54:00:96:00:0b"
	machine := []string{"-cpu", "host", "-smp", "2", "-uuid", "8f2b6c1e-90d7-4a35-b1e6-7c0d5fa92e48", "-smbios", "type=1,manufacturer=Dell Inc.,product=OptiPlex 7050,serial=ABC1234"}
	n.vm(t, "TestHardwareInfo-1", mac1, false, 1024, "virtio-net-pci", machine...)
	logs.wait(t, "menu", 120*time.Second, fetched(n.waitLease(t, mac1, 60*time.Second), "/client/next", "200"))
	api(t, "PUT", "/v1/machines/"+mac1, `{"name":"Office","next":"hwtest/info-only"}`)
	n.monitor(t, "TestHardwareInfo-1", "quit")
	const vm = "TestHardwareInfo-2"
	disk := n.path("disk")
	if err := os.WriteFile(disk, make([]byte, 8<<20), 0o644); err != nil {
		t.Fatal(err)
	}
	n.vm(t, vm, mac2, true, 3584, "e1000e", append(append(n.secureVM(t, vm, false), machine...),
		"-drive", "if=none,id=nvme,format=raw,file="+disk, "-device", "nvme,serial=test,drive=nvme")...)
	var got string
	for deadline := time.Now().Add(6 * time.Minute); !strings.Contains(got, `"label":"CPU"`); time.Sleep(2 * time.Second) {
		if time.Now().After(deadline) {
			t.Fatalf("no hardware: %s\\n%s", got, n.screendump(t, vm, vm))
		}
		got = api(t, "GET", "/v1/machines/"+mac1, "")
	}
	t.Log(got)
	time.Sleep(3 * time.Second)
	t.Log(n.screendump(t, vm, vm))
	for _, want := range []string{"3.5 GB, 1 of 1 slots", "RAM slots", "nvme0n1: 8 MB QEMU", mac2 + " Intel", "BIOS", `"Secure Boot","value":"off"`} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s", want)
		}
	}
	if list := api(t, "GET", "/v1/machines", ""); strings.Count(list, `"mac":`) != 1 || !strings.Contains(list, `"name":"Office"`) || !strings.Contains(list, `"macs":["`+mac1+`"]`) {
		t.Errorf("not one machine: %s", list)
	}
	n.watch()
}
