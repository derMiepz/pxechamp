//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestVariants boots ZFSBootMenu from its submenu: a BIOS client picks the second kernel, a UEFI
// client presses Enter and gets the first. On the disk it then finds the system that
// makePool puts there.
func TestVariants(t *testing.T) {
	n := newTestnet(t)
	data := n.path("data")
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", data).Run() })
	bin := build(t, n.dir)
	os.MkdirAll(filepath.Join(data, "entries"), 0o755)
	exec.Command("cp", "-a", filepath.Join(cacheDir, "entries/zfsbootmenu"), filepath.Join(data, "entries")).Run()
	sudo(t, bin, "update", "--data", data, "zfsbootmenu")
	logs := n.server(bin, data)
	out, err := exec.Command("sudo", "ip", "netns", "exec", ns+"-server", "curl", "-sf", "http://10.99.0.2:7930/boot.ipxe").Output()
	if err != nil {
		t.Fatalf("GET boot.ipxe: %v", err)
	}
	items := menuItems(string(out), "efi") // those of the submenu come last
	first := slices.IndexFunc(items, func(i string) bool { return strings.HasPrefix(i, "zfsbootmenu/") })
	if first < 0 || !strings.HasPrefix(items[first+1], "zfsbootmenu/") {
		t.Fatalf("no submenu with two kernels: %v", items)
	}
	down := slices.Index(items, "zfsbootmenu") - slices.Index(items, "local")
	t.Run("clients", func(t *testing.T) {
		for arch, id := range map[string]string{"bios": items[first+1], "uefi": items[first]} {
			t.Run(arch, func(t *testing.T) {
				t.Parallel()
				disk := n.path(arch + ".disk")
				if err := exec.Command("truncate", "-s", "1G", disk).Run(); err != nil {
					t.Fatal(err)
				}
				vm, ip := n.client(t, arch == "uefi", 3072, "-drive", "file="+disk+",format=raw,if=virtio")
				logs.wait(t, "splash", 180*time.Second, fetched(ip, "/splash.png", "200"))
				time.Sleep(time.Second)
				n.sendkeys(t, vm, append(slices.Repeat([]string{"down"}, down), "ret")...)
				logs.wait(t, "the pick", 20*time.Second, fetched(ip, "/client/picked", "200"))
				time.Sleep(time.Second)
				t.Logf("submenu: %s", n.screendump(t, vm, vm+"-submenu"))
				if arch == "bios" {
					n.sendkeys(t, vm, "down")
				}
				n.sendkeys(t, vm, "ret")
				for _, f := range []string{"vmlinuz-bootmenu", "initramfs-bootmenu.img"} {
					logs.wait(t, id+"/"+f, 120*time.Second, fetched(ip, "/files/"+id+"/"+f, "200"))
				}
				t.Logf("no pool: %s", n.waitScreen(t, vm, 120*time.Second, shows(170, 0, 170))) // "pool" in "Unable to import pool"
				n.screendump(t, vm, vm+"-nopool")
				n.sendkeys(t, vm, "esc")
				time.Sleep(3 * time.Second)
				n.sendkeys(t, vm, append(typed(makePool), "ret")...)
				t.Logf("system found: %s", n.waitScreen(t, vm, 60*time.Second, shows(0, 170, 170))) // the keys below its list
			})
		}
	})
	n.watch()
}

// TestNextBootVariant sets the second kernel of ZFSBootMenu as the next boot: it starts without a
// menu, and no file of another kernel is fetched.
func TestNextBootVariant(t *testing.T) {
	n := newTestnet(t)
	data := n.path("data")
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", data).Run() })
	bin := build(t, n.dir)
	os.MkdirAll(filepath.Join(data, "entries"), 0o755)
	exec.Command("cp", "-a", filepath.Join(cacheDir, "entries/zfsbootmenu"), filepath.Join(data, "entries")).Run()
	sudo(t, bin, "update", "--data", data, "zfsbootmenu")
	logs, api := n.loggedIn(bin, data)
	var list struct {
		Images []struct{ Variants []struct{ ID string } }
	}
	if err := json.Unmarshal([]byte(api(t, "GET", "/v1/images", "")), &list); err != nil {
		t.Fatal(err)
	}
	var id string
	for _, e := range list.Images {
		if len(e.Variants) > 1 {
			id = e.Variants[1].ID
		}
	}
	if id == "" {
		t.Fatal("no image with two kernels")
	}
	const mac = "52:54:00:96:00:01"
	n.vm(t, "TestNextBootVariant", mac, false, 3072, "virtio-net-pci")
	ip := n.waitLease(t, mac, 60*time.Second)
	next := fetched(ip, "/client/next", "200")
	logs.waitN(t, "first menu", 1, 120*time.Second, next)
	api(t, "PUT", "/v1/machines/"+mac, `{"next":"`+id+`"}`)
	n.monitor(t, "TestNextBootVariant", "system_reset")
	logs.waitN(t, "the wish", 2, 120*time.Second, next)
	for _, f := range []string{"vmlinuz-bootmenu", "initramfs-bootmenu.img"} {
		logs.wait(t, id+"/"+f, 60*time.Second, fetched(ip, "/files/"+id+"/"+f, "200"))
	}
	if c := logs.count(func(l string) bool {
		return strings.Contains(l, "path=/files/") && !strings.Contains(l, "path=/files/"+id+"/")
	}); c != 0 {
		t.Errorf("%d files of another kernel were fetched", c)
	}
	bootLog := api(t, "GET", "/v1/machines/"+mac+"/log", "")
	t.Logf("log:\n%s", strings.ReplaceAll(bootLog, "},{", "},\n{"))
	if strings.Count(bootLog, "Next boot: ") != 1 || strings.Contains(bootLog, "Menu choice") {
		t.Error("the kernel did not start by the next boot alone")
	}
	n.watch()
}

// makePool is typed into the recovery shell of ZFSBootMenu: a pool with a system to boot (its
// kernel and initramfs are no real ones), found once the shell is left.
const makePool = "zpool create -m none tank /dev/vda; zfs create -o mountpoint=/ -o canmount=noauto tank/debian; " +
	"mkdir -p /mnt; mount -t zfs -o zfsutil tank/debian /mnt; mkdir /mnt/boot; cp /init /mnt/boot/vmlinuz-6.12; cp /init /mnt/boot/initrd.img-6.12; umount /mnt; zpool export tank; exit"

// typed returns the QEMU keys that type s.
func typed(s string) []string {
	var keys []string
	for _, r := range s {
		k, ok := map[rune]string{' ': "spc", '-': "minus", '/': "slash", '=': "equal", ';': "semicolon", '.': "dot", ':': "shift-semicolon", '\\': "backslash", '>': "shift-dot", '*': "shift-8"}[r]
		if !ok {
			k = string(r)
		}
		keys = append(keys, k)
	}
	return keys
}

// shows checks for text in one colour of the Linux console (VGA text mode is a little off).
func shows(r, g, b int) func(string) error {
	near := func(c uint32, want int) bool { d := int(c>>8) - want; return d >= -4 && d <= 4 }
	return func(file string) error {
		img, err := decode(file)
		if err != nil {
			return err
		}
		n := 0
		for y := range img.Bounds().Dy() {
			for x := range img.Bounds().Dx() {
				r1, g1, b1, _ := img.At(x, y).RGBA()
				if near(r1, r) && near(g1, g) && near(b1, b) {
					n++
				}
			}
		}
		if n < 50 {
			return fmt.Errorf("%d pixels of %d,%d,%d", n, r, g, b)
		}
		return nil
	}
}
