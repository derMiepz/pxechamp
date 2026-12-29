//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// withImages starts the server on a data directory of its own with images of cacheDir, all on.
func (n *testnet) withImages(t *testing.T, ids ...string) (*logLines, func(t *testing.T, method, path, body string) string) {
	data := n.path("data")
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", data).Run() })
	bin := build(t, n.dir)
	os.MkdirAll(filepath.Join(data, "entries"), 0o755)
	for _, id := range ids {
		if exec.Command("cp", "-a", filepath.Join(cacheDir, "entries", id), filepath.Join(data, "entries")).Run() != nil {
			sudo(t, bin, "update", "--data", data, id)
		}
	}
	logs, api := n.loggedIn(bin, data)
	for _, id := range ids {
		api(t, "PUT", "/entries/"+id, `{"enabled":true}`)
	}
	return logs, api
}

// choice returns the default choice of image id when it asks for one in the menu, else id: what can be
// a next boot.
func choice(menu, id string) string {
	if m := regexp.MustCompile("choose --default (" + regexp.QuoteMeta(id) + `/\S+) `).FindStringSubmatch(menu); m != nil {
		return m[1]
	}
	return id
}

// TestAdvanced switches to the advanced view and back with the key t, on a BIOS and a UEFI client, opens
// the pages of images there, uses "Boot now", and starts the rescue mode of Debian. All images but that
// one are fakes that fail to load.
// The iPXE in the network card of a BIOS client shows the menu itself, so it starts ours from there.
func TestAdvanced(t *testing.T) {
	n := newTestnet(t)
	for _, id := range []string{"debian-bookworm", "debian-sid"} {
		dir := n.path("data/entries/" + id)
		os.MkdirAll(filepath.Join(dir, "0"), 0o755)
		if err := os.Symlink("0", filepath.Join(dir, "current")); err != nil {
			t.Fatal(err)
		}
	}
	oursPlugin(t, n.path("data"))
	logs, api := n.withImages(t, "debian-trixie")
	api(t, "PUT", "/entries/ours", `{"enabled":true}`)
	for _, id := range []string{"debian-bookworm", "debian-sid"} {
		api(t, "PUT", "/entries/"+id, `{"enabled":true}`)
	}
	api(t, "PUT", "/entries/debian-trixie", `{"args":"console=ttyS0"}`)
	t.Run("clients", func(t *testing.T) {
		for i, arch := range []string{"bios", "uefi"} {
			t.Run(arch, func(t *testing.T) {
				t.Parallel()
				vm, mac, serial := "TestAdvanced-"+arch, fmt.Sprintf("52:54:00:99:00:%02x", i+1), n.path(arch+".serial")
				n.vm(t, vm, mac, arch == "uefi", 1024, "virtio-net-pci", "-serial", "file:"+serial)
				ip := n.waitLease(t, mac, 60*time.Second)
				t.Cleanup(func() {
					if t.Failed() {
						t.Logf("on failure: %s\nlog: %s", n.screendump(t, vm, vm+"-failed"), api(t, "GET", "/v1/machines/"+mac+"/log", ""))
					}
				})
				keys := func(keys ...string) {
					time.Sleep(time.Second)
					n.sendkeys(t, vm, keys...)
				}
				picks := 0
				picked := func(label string) { // "" is the key t
					t.Helper()
					picks++
					logs.waitN(t, "pick "+label, picks, 20*time.Second, fetched(ip, "/client/picked", "200"))
					if s := api(t, "GET", "/v1/machines/"+mac+"/log", ""); label != "" && !strings.Contains(s, "Menu choice: "+label) {
						t.Errorf("no pick of %s: %s", label, s)
					}
				}
				quiet := func(where string) { // the countdown of 5 s does not run
					t.Helper()
					time.Sleep(8 * time.Second)
					t.Logf("%s: %s", where, n.screendump(t, vm, vm+"-"+where))
					if c := logs.count(fetched(ip, "/client/picked", "200")); c != picks {
						t.Fatalf("%s: %d picks, want %d", where, c, picks)
					}
				}

				logs.wait(t, "splash", 180*time.Second, fetched(ip, "/splash.png", "200"))
				if arch == "bios" {
					keys("end", "up", "ret") // the last one is the advanced view
					picked("")
					logs.waitN(t, "splash of ours", 2, 60*time.Second, fetched(ip, "/splash.png", "200"))
				}
				keys("down", "t") // the first, Trixie
				picked("")
				keys("ret")
				quiet("page")
				keys("esc")
				quiet("back")
				keys("down", "ret") // Bookworm, when Esc has marked Trixie
				keys("down", "ret")
				picked("Debian Bookworm 0 · Rescue mode")
				keys("x") // Boot failed
				quiet("failed")
				keys("down", "down", "down", "ret") // the last, Sid
				keys("ret")
				picked("Debian Sid (unstable) 0\"")
				keys("x")
				time.Sleep(time.Second)
				api(t, "PUT", "/v1/machines/"+mac, `{"next":"debian-bookworm"}`)
				api(t, "POST", "/v1/machines/"+mac+"/now", "")
				logs.waitN(t, "Boot now", 2, 20*time.Second, fetched(ip, "/files/debian-bookworm/debian-installer/amd64/linux", "404"))
				keys("x")                                 // to the normal menu
				keys("down", "down", "down", "down", "t") // Network info
				picked("")
				keys("t")
				picked("")
				quiet("normal")
				keys("up", "up", "up", "t") // Trixie
				picked("")
				keys("ret")
				keys("down", "ret")
				picked("Debian Trixie ")
				t.Logf("kernel: %s", n.waitScreen(t, vm, 180*time.Second, func(string) error {
					out, _ := exec.Command("sudo", "cat", serial).Output()
					if !strings.Contains(string(out), "rescue/enable=true console=ttyS0") {
						return fmt.Errorf("the kernel has not started with the arguments of the rescue mode")
					}
					return nil
				}))
			})
		}
	})
	n.watch()
}

// TestSubmenus opens the submenus of Proxmox VE and Hardware (scan and test) on a BIOS and a UEFI client:
// Back, a pick, and the default, which waits for Enter. With Secure Boot on Hardware has only the scan.
// The images are fakes, so each boot fails and leads back to the menu.
func TestSubmenus(t *testing.T) {
	n := newTestnet(t)
	data := n.path("data")
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", data).Run() })
	for file, version := range map[string]string{"proxmox/%s/boot/linux26": "9.1-1", "systemrescue/%s/sysresccd/boot/x86_64/vmlinuz": "13.04", "quick-install/%s/linux": "7"} {
		path := filepath.Join(data, "entries", fmt.Sprintf(file, version))
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte("no kernel"), 0o644); err != nil {
			t.Fatal(err)
		}
		id, _, _ := strings.Cut(file, "/")
		if err := os.Symlink(version, filepath.Join(data, "entries", id, "current")); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(data, "entries/quick-install/7/shimx64.efi"), nil, 0o644) // no modules.cpio: so it fails
	logs, api := n.loggedIn(build(t, n.dir), data)
	for _, id := range []string{"proxmox", "hwtest", "hwinfo"} {
		api(t, "PUT", "/entries/"+id, `{"enabled":true}`)
	}
	menu := get(t, "/boot.ipxe")
	t.Run("clients", func(t *testing.T) {
		for arch, platform := range map[string]string{"bios": "pcbios", "uefi": "efi", "secure": "signed"} {
			t.Run(arch, func(t *testing.T) {
				t.Parallel()
				items := menuItems(menu, platform)
				vm, mac := "TestSubmenus-"+arch, map[string]string{"bios": "52:54:00:94:00:01", "uefi": "52:54:00:94:00:02", "secure": "52:54:00:94:00:03"}[arch]
				var hw []string
				if arch == "secure" {
					hw = n.secureVM(t, vm, true)
				}
				n.vm(t, vm, mac, arch != "bios", 1024, "virtio-net-pci", hw...)
				ip := n.waitLease(t, mac, 60*time.Second)
				t.Cleanup(func() {
					if t.Failed() {
						t.Logf("on failure: %s\nlog: %s", n.screendump(t, vm, vm+"-failed"), api(t, "GET", "/v1/machines/"+mac+"/log", ""))
					}
				})
				picked, picks := fetched(ip, "/client/picked", "200"), 0
				pick := func(keys ...string) {
					t.Helper()
					n.sendkeys(t, vm, append(keys, "ret")...)
					picks++
					logs.waitN(t, fmt.Sprintf("pick %d", picks), picks, 20*time.Second, picked)
					time.Sleep(time.Second)
				}
				open := func(id string) {
					t.Helper()
					pick(slices.Repeat([]string{"down"}, slices.Index(items, id)-slices.Index(items, "local"))...)
				}
				kernel := func(path string, nth int) {
					t.Helper()
					logs.waitN(t, path, nth, 20*time.Second, fetched(ip, "/files/"+path, "200"))
					time.Sleep(3 * time.Second) // BIOS loads the initrd of the scan, too
					n.sendkeys(t, vm, "x")      // "Boot failed, press any key"
					time.Sleep(time.Second)
				}
				logs.wait(t, "splash", 180*time.Second, fetched(ip, "/splash.png", "200"))
				time.Sleep(time.Second)

				wants := func(want ...string) {
					t.Helper()
					var got []string
					for _, l := range strings.Split(api(t, "GET", "/v1/machines/"+mac+"/log", ""), "Menu choice: ")[1:] {
						l, _, _ = strings.Cut(l, `"`)
						got = append(got, l)
					}
					if !slices.Equal(got, want) {
						t.Errorf("picked %q, want %q", got, want)
					}
				}
				if arch == "secure" {
					open("/hardware")
					t.Logf("hardware: %s", n.screendump(t, vm, vm+"-hardware"))
					pick() // the scan is marked, as the test is not there
					kernel("hwinfo/linux", 1)
					wants("Hardware scan")
					return
				}

				open("proxmox")
				t.Logf("Proxmox VE: %s", n.screendump(t, vm, vm+"-proxmox"))
				n.sendkeys(t, vm, "down", "down", "ret") // Back
				time.Sleep(time.Second)
				t.Logf("back: %s", n.screendump(t, vm, vm+"-back"))
				pick() // it is still marked
				pick("down")
				kernel("proxmox/boot/linux26", 1)

				open("/hardware")
				t.Logf("hardware: %s", n.screendump(t, vm, vm+"-hardware"))
				n.sendkeys(t, vm, "down", "down", "down", "ret") // Back
				time.Sleep(time.Second)
				t.Logf("back from it: %s", n.screendump(t, vm, vm+"-hardware-back"))
				pick() // it is still marked
				pick("up", "up")
				kernel("hwtest/sysresccd/boot/x86_64/vmlinuz", 1)
				open("/hardware")
				pick("up", "up", "up")
				kernel("hwinfo/linux", 1)

				open("proxmox")
				time.Sleep(15 * time.Second)
				if got := logs.count(picked); got != picks {
					t.Errorf("%d picks, want %d: it did not wait for a key", got, picks)
				}
				pick()
				kernel("proxmox/boot/linux26", 2)

				const pve = "Proxmox VE 9.1-1" // the log has the first two picks of it as one line
				wants(pve, pve+" · Terminal installer", "Hardware test · 1 min", "Hardware scan", pve, pve+" · Graphical installer")
			})
		}
	})
	n.watch()
}

// TestProxmoxTerminal sets the terminal installer of Proxmox VE as the next boot.
func TestProxmoxTerminal(t *testing.T) {
	n := newTestnet(t)
	logs, api := n.withImages(t, "proxmox")
	const vm, mac = "TestProxmoxTerminal", "52:54:00:95:00:01"
	disk := n.path("disk") // the installer stops without one
	if err := exec.Command("truncate", "-s", "16G", disk).Run(); err != nil {
		t.Fatal(err)
	}
	n.vm(t, vm, mac, true, 8192, "virtio-net-pci", "-drive", "file="+disk+",format=raw,if=virtio")
	ip := n.waitLease(t, mac, 60*time.Second)
	logs.wait(t, "menu", 120*time.Second, fetched(ip, "/client/next", "200"))
	api(t, "PUT", "/v1/machines/"+mac, `{"next":"proxmox/terminal-installer"}`)
	n.monitor(t, vm, "system_reset")
	logs.wait(t, "the ISO", 600*time.Second, fetched(ip, "/files/proxmox/proxmox.iso", "200"))
	t.Logf("installer: %s", n.waitScreen(t, vm, 180*time.Second, func(file string) error {
		img, err := decode(file)
		if err != nil {
			return err
		}
		// a grey banner across the top, blue at the bottom
		for y, want := range map[int][3]uint32{4: {170, 170, 170}, img.Bounds().Dy() - 4: {0, 0, 170}} {
			for _, x := range []int{4, img.Bounds().Dx() - 4} {
				if r, g, b, _ := img.At(x, y).RGBA(); [3]uint32{r >> 8, g >> 8, b >> 8} != want {
					return fmt.Errorf("pixel %d,%d is not %v, not the installer", x, y, want)
				}
			}
		}
		return nil
	}))
	time.Sleep(5 * time.Second)
	n.screendump(t, vm, vm)
	n.watch()
}
