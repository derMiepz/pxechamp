//go:build e2e

package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"
)

// TestStalledDownload cuts the server off while a client loads the Proxmox VE ISO: iPXE has
// to give up and go back to the menu, from where the entry starts again. The server gives up
// too, so that the web UI says "failed".
func TestStalledDownload(t *testing.T) {
	iso, err := os.Stat(filepath.Join(cacheDir, "entries/proxmox/current/proxmox.iso"))
	if err != nil {
		t.Skip("TestBoot/proxmox downloads the ISO: ", err)
	}
	n := newTestnet(t)
	logs := n.server(build(t, n.dir), cacheDir)
	menu, err := exec.Command("sudo", "ip", "netns", "exec", ns+"-server", "curl", "-sf", "http://10.99.0.2:7930/boot.ipxe").Output()
	if err != nil {
		t.Fatalf("GET boot.ipxe: %v", err)
	}
	items := menuItems(string(menu), "efi")
	pick := func(vm string) {
		n.sendkeys(t, vm, append(slices.Repeat([]string{"down"}, slices.Index(items, "proxmox")-slices.Index(items, "local")), "ret")...)
		time.Sleep(2 * time.Second)
		n.sendkeys(t, vm, "ret") // its default
	}

	vm, ip := n.client(t, true, 3072)
	logs.wait(t, "splash", 120*time.Second, fetched(ip, "/splash.png", "200"))
	time.Sleep(time.Second)
	pick(vm)
	initrd := fetched(ip, "/files/proxmox/boot/initrd.img", "200")
	first := logs.wait(t, "initrd.img", 120*time.Second, initrd)
	time.Sleep(3 * time.Second) // into the ISO
	sudo(t, "ip", "-n", ns, "link", "set", "v-server", "down")
	time.Sleep(70 * time.Second) // the timeout, and 3s for /client/failed; "Boot failed" then stays for 30s
	t.Log(n.screendump(t, vm, vm))
	cut := logs.wait(t, "end of the cut proxmox.iso", 30*time.Second, fetched(ip, "/files/proxmox/proxmox.iso", "200"))
	if sent, _ := strconv.ParseInt(field(cut, "bytes"), 10, 64); sent >= iso.Size() {
		t.Errorf("sent %d of %d bytes, not cut off", sent, iso.Size())
	}
	sudo(t, "ip", "-n", ns, "link", "set", "v-server", "up")
	n.sendkeys(t, vm, "x")
	time.Sleep(3 * time.Second) // the menu gets its picture back
	pick(vm)
	logs.wait(t, "second initrd.img", 120*time.Second, func(l string) bool { return l != first && initrd(l) })
}
