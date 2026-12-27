//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestLoading: Pixie is there while an image loads, picked in the menu or as a next boot, with BIOS, UEFI and
// Secure Boot. The menu is without her, also after an image that did not start. With UEFI the page of the
// machine has the same picture: the iPXE of the other two is not ours and shows its screen only at the machine.
func TestLoading(t *testing.T) {
	n := newTestnet(t)
	// a kernel that is none, without an initrd: iPXE for BIOS would start any file
	fake := n.path("data/entries/debian-bookworm/0/debian-installer/amd64")
	os.MkdirAll(fake, 0o755)
	os.Symlink("0", n.path("data/entries/debian-bookworm/current"))
	for _, f := range []string{"linux", "bootnetx64.efi"} {
		os.WriteFile(filepath.Join(fake, f), []byte("no kernel"), 0o644)
	}
	logs, api := n.withImages(t, "debian-trixie")
	api(t, "PUT", "/entries/debian-bookworm", `{"enabled":true}`)
	// large, so that there is time to look
	sudo(t, "truncate", "-s", "300M", n.path("data/entries/debian-trixie/current/debian-installer/amd64/initrd.gz"))
	menu, _ := exec.Command("sudo", "ip", "netns", "exec", ns+"-server", "curl", "-sf", "http://10.99.0.2:7930/boot.ipxe").Output()
	t.Run("clients", func(t *testing.T) {
		for i, name := range []string{"bios", "uefi", "secure"} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				vm, mac, platform := "TestLoading-"+name, fmt.Sprintf("52:54:00:90:00:%02x", i+1), "efi"
				var extra []string
				if name == "secure" {
					extra = n.secureVM(t, vm, true)
				} else if name == "bios" {
					platform = "pcbios"
				}
				items := menuItems(string(menu), platform)
				n.vm(t, vm, mac, name != "bios", 1280, "virtio-net-pci", extra...)
				ip := n.waitLease(t, mac, 90*time.Second)
				t.Cleanup(func() {
					if t.Failed() {
						t.Logf("on failure: %s\nserver:\n%s\nlog: %s", n.screendump(t, vm, vm+"-failed-now"), logs.tail(40, func(l string) bool { return field(l, "ip") == ip }), api(t, "GET", "/v1/machines/"+mac+"/log", ""))
					}
				})
				look := func(what string, want bool) {
					t.Helper()
					png := n.screendump(t, vm, vm+"-"+what)
					t.Log(png)
					img, err := decode(png)
					if err != nil {
						t.Fatal(err)
					}
					if err := splashShown(png); err != nil {
						t.Errorf("%s: %v", what, err)
						return
					}
					r, g, b, _ := img.At(872, 488).RGBA() // her hair
					if got := [3]uint32{r >> 8, g >> 8, b >> 8} == [3]uint32{0x5f, 0xd0, 0xc5}; got != want {
						t.Errorf("%s: Pixie is there: %v, want %v", what, got, want)
					}
					path := map[bool]string{false: "/api/splash/Midnight?menu", true: "/api/splash/Midnight?loading"}[want]
					if name != "uefi" {
						path = ""
					}
					if got := (&watchVM{t: t, n: n, mac: mac}).screen().Picture; got != path {
						t.Errorf("%s: the page has the picture %q, want %q", what, got, path)
					}
					out, err := exec.Command("zbarimg", "-q", "--raw", png).Output()
					if got := strings.TrimSpace(string(out)); got != "http://10.99.0.2:7930/clients/"+mac {
						t.Errorf("%s: the code says %q (%v)", what, got, err)
					}
				}
				next, shown := fetched(ip, "/client/next", "200"), fetched(ip, "/loading.png", "200")
				pick := func(id string) {
					t.Helper()
					n.sendkeys(t, vm, append(slices.Repeat([]string{"down"}, slices.Index(items, id)-slices.Index(items, "local")), "ret")...)
				}
				kernel := func(id string, nth int) {
					t.Helper()
					logs.waitN(t, "her picture", nth, 30*time.Second, shown)
					logs.waitN(t, "the kernel", 1, 30*time.Second, fetched(ip, "/files/"+id+"/debian-installer/amd64/linux", "200"))
					time.Sleep(2 * time.Second)
				}

				logs.wait(t, "menu", 180*time.Second, next)
				time.Sleep(2 * time.Second)
				n.sendkeys(t, vm, "end", "home")
				look("menu", false)
				pick("debian-bookworm")
				kernel("debian-bookworm", 1)
				look("failed", true)
				n.sendkeys(t, vm, "x")
				time.Sleep(3 * time.Second)
				look("menu-again", false)
				n.sendkeys(t, vm, "home")
				pick("debian-trixie")
				kernel("debian-trixie", 2)
				look("picked", true)

				api(t, "PUT", "/v1/machines/"+mac, `{"next":"debian-trixie"}`)
				n.monitor(t, vm, "system_reset")
				logs.waitN(t, "her picture for the next boot", 3, 180*time.Second, shown)
				time.Sleep(2 * time.Second)
				look("next", true)
				t.Log(strings.Join(strings.Split(api(t, "GET", "/v1/machines/"+mac+"/log", ""), "},{"), "\n"))
				t.Log(logs.tail(60, func(l string) bool { return field(l, "ip") == ip }))
			})
		}
	})
	n.watch()
}
