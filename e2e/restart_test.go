//go:build e2e

package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestRestart restarts a Linux from the web UI into another image. "disk" has UEFI with a system on a disk
// that comes before the network: BootNext leads past it, once. In the suite only Debian and that one.
func TestRestart(t *testing.T) {
	images := []struct {
		id, args, nic string
		uefi          bool
		memMiB        int
	}{
		{"debian-trixie", "", "virtio-net-pci", false, 1024},
		{"debian-trixie", "", "virtio-net-pci", true, 1024},
		{"alpine", "alpine_repo=http://10.99.0.2:7930/files/alpine-repo/alpine/main", "virtio-net-pci", false, 1024},
		{"systemrescue", "", "virtio-net-pci", true, 4096},
		{"fedora", "", "virtio-net-pci", true, 4096},
		{"shredos", "", "e1000e", true, 2048},
		{"zfsbootmenu", "", "virtio-net-pci", false, 2048}, // its init is a script in bash
		{"disk", "", "virtio-net-pci", true, 1024},
	}
	ids := []string{"debian-trixie"}
	for _, i := range images[2:] {
		if named(i.id) && i.id != "disk" {
			ids = append(ids, i.id)
		}
	}
	n := newTestnet(t)
	if named("alpine") {
		alpineRepo(t, n.path("data")) // before the server makes the folder as root
	}
	logs, api := n.withImages(t, ids...)
	for k, i := range images {
		if !named(i.id) && i.id != "debian-trixie" && i.id != "disk" {
			continue
		}
		t.Run(fmt.Sprintf("%s-%v", i.id, map[bool]string{true: "uefi", false: "bios"}[i.uefi]), func(t *testing.T) {
			vm, mac := strings.ReplaceAll(t.Name(), "/", "-"), fmt.Sprintf("52:54:00:99:00:%02x", 0x70+k)
			extra := []string{"-cpu", "host", "-smp", "2"}
			disk, id := n.path(vm+".disk"), i.id
			if i.id == "disk" {
				id = "debian-trixie"
				sudo(t, "truncate", "-s", "8G", disk) // empty at first, so the firmware goes on to the network
				extra = append(append(extra, n.secureVM(t, vm, false)...), "-drive", "file="+disk+",format=raw,if=none,id=d", "-device", "virtio-blk-pci,drive=d,bootindex=0")
			}
			if i.args != "" {
				api(t, "PUT", "/entries/"+id, fmt.Sprintf(`{"enabled":true,"args":%q}`, i.args))
			}
			n.vm(t, vm, mac, i.uefi, i.memMiB, i.nic, extra...)
			ip := n.waitLease(t, mac, 90*time.Second)
			w := &watchVM{t: t, n: n, vm: vm, mac: mac, api: api}
			asked := fetched(ip, "/client/next", "200")
			api(t, "PUT", "/v1/machines/"+mac, fmt.Sprintf(`{"next":%q}`, choice(get(t, "/boot.ipxe"), id)))
			if id == "debian-trixie" {
				debianQuestions(w)
			}
			if !w.wait("the Linux", 300*time.Second, func(s linuxScreen) bool { return s.Linux != nil }) {
				return
			}
			time.Sleep(20 * time.Second) // it goes on starting
			w.wait("the Linux still", 60*time.Second, func(s linuxScreen) bool { return s.Linux != nil })
			if i.id == "disk" {
				sudo(t, "qemu-img", "convert", "-O", "raw", debianDisk(t), disk+".new")
				sudo(t, "dd", "if="+disk+".new", "of="+disk, "bs=1M", "conv=notrunc,sparse")
			}
			before := logs.count(asked)
			api(t, "PUT", "/v1/machines/"+mac, `{"next":"debian-trixie"}`)
			start := time.Now()
			api(t, "POST", "/v1/machines/"+mac+"/restart", "")
			for w.screen().Linux != nil && time.Since(start) < 60*time.Second {
				time.Sleep(100 * time.Millisecond)
			}
			gone := time.Since(start)
			t.Logf("after %s: %s", gone.Round(100*time.Millisecond), api(t, "GET", "/v1/machines", ""))
			logs.waitN(t, "the menu again", before+1, 120*time.Second, asked)
			t.Logf("gone after %s, back in the network after %s", gone.Round(100*time.Millisecond), time.Since(start).Round(100*time.Millisecond))
			n.waitScreen(t, vm, 120*time.Second, installerShown)
			t.Logf("log: %s", api(t, "GET", "/v1/machines/"+mac+"/log", ""))
			if i.id != "disk" {
				return
			}
			n.monitor(t, vm, "system_reset") // without us the disk comes first, so the order is as before
			time.Sleep(45 * time.Second)
			t.Logf("after a reset: %s", n.screendump(t, vm, vm+"-disk"))
			if logs.count(asked) != before+1 {
				t.Error("the firmware goes to the network by itself, so this shows nothing")
			}
		})
	}
	n.watch()
}
