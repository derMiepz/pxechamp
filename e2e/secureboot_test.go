//go:build e2e

package e2e

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// secureVM are the QEMU arguments for UEFI firmware that knows Secure Boot. It is on with the
// variables that hold the keys of Microsoft (OVMF_VARS_4M.ms.fd), else off.
func (n *testnet) secureVM(t *testing.T, vm string, on bool) []string {
	vars := map[bool]string{true: "/usr/share/OVMF/OVMF_VARS_4M.ms.fd", false: "/usr/share/OVMF/OVMF_VARS_4M.fd"}[on]
	b, err := os.ReadFile(vars)
	if err == nil {
		err = os.WriteFile(n.path(vm+".vars"), b, 0o644)
	}
	if err != nil {
		t.Fatal(err)
	}
	return []string{"-machine", "q35,smm=on", "-global", "driver=cfi.pflash01,property=secure,value=on",
		"-drive", "if=pflash,unit=0,format=raw,readonly=on,file=/usr/share/OVMF/OVMF_CODE_4M.secboot.fd",
		"-drive", "if=pflash,unit=1,format=raw,file=" + n.path(vm+".vars")}
}

// debianDisk returns the disk of an installed Debian, with the shim and GRUB of Debian. It logs to
// the serial port.
func debianDisk(t *testing.T) string {
	const name = "debian-13-nocloud-amd64.qcow2"
	dir := filepath.Join(cacheDir, "disk")
	disk := filepath.Join(dir, name)
	if _, err := os.Stat(disk); err == nil {
		return disk
	}
	sudo(t, "mkdir", "-p", dir)
	sudo(t, "sh", "-ec", `cd "$1"; u=https://cloud.debian.org/images/cloud/trixie/latest
		curl -fsSL -o new "$u/$2"; sum=$(curl -fsSL "$u/SHA512SUMS" | awk -v n="$2" '$2 == n {print $1}')
		echo "$sum  new" | sha512sum -c; mv new "$2"`, "sh", dir, name)
	return disk
}

// TestSecureBoot: the setting is on by itself. With Secure Boot on at the machine the menu comes with the
// signed iPXE, the key t works, Debian and the disk start, and the UEFI Shell says why it does not.
// With Secure Boot off our own iPXE takes over (the screen in the web UI), and BIOS is as always.
func TestSecureBoot(t *testing.T) {
	disk := debianDisk(t)
	n := newTestnet(t)
	data := n.path("data")
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", data).Run() })
	bin := build(t, n.dir)
	sudo(t, bin, "update", "--data", data, "debian-trixie") // the one in cacheDir may be from before the shim
	logs, api := n.loggedIn(bin, data)
	t.Run("clients", func(t *testing.T) {
		for i, name := range []string{"on", "off", "bios"} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				vm, mac, serial := "TestSecureBoot-"+name, fmt.Sprintf("52:54:00:93:00:%02x", i+1), n.path(name+".serial")
				extra := []string{"-cpu", "host", "-serial", "file:" + serial,
					"-drive", "if=none,id=disk,snapshot=on,file=" + disk, "-device", "virtio-blk-pci,drive=disk,bootindex=2"}
				if name != "bios" {
					extra = append(extra, n.secureVM(t, vm, name == "on")...)
				}
				n.vm(t, vm, mac, name != "bios", 1280, "virtio-net-pci", extra...)
				ip := n.waitLease(t, mac, 90*time.Second)
				t.Cleanup(func() {
					if t.Failed() {
						t.Logf("on failure: %s\nlog: %s", n.screendump(t, vm, vm+"-failed"), api(t, "GET", "/v1/machines/"+mac+"/log", ""))
					}
				})
				menu, menus := fetched(ip, "/client/next", "200"), 0
				waitMenu := func() {
					t.Helper()
					menus++
					logs.waitN(t, fmt.Sprintf("menu %d", menus), menus, 180*time.Second, menu)
					time.Sleep(2 * time.Second)
				}
				boot := func(next string) {
					t.Helper()
					api(t, "PUT", "/v1/machines/"+mac, `{"next":"`+next+`"}`)
					menus = logs.count(menu) // a page that is left asks for the next boot too
					n.monitor(t, vm, "system_reset")
					waitMenu()
				}
				rescue := func(pressT func()) {
					t.Helper()
					pressT()
					time.Sleep(2 * time.Second)
					t.Logf("key t: %s", n.screendump(t, vm, vm+"-advanced"))
					n.sendkeys(t, vm, "down", "ret")
					time.Sleep(time.Second)
					n.sendkeys(t, vm, "down", "ret")
					t.Logf("installer: %s", n.waitScreen(t, vm, 180*time.Second, installerShown))
					if log := api(t, "GET", "/v1/machines/"+mac+"/log", ""); !strings.Contains(log, "Rescue mode") {
						t.Errorf("t did not lead to the rescue mode: %s", log)
					}
				}
				waitMenu()
				t.Logf("menu: %s", n.screendump(t, vm, vm+"-menu"))
				log := api(t, "GET", "/v1/machines/"+mac+"/log", "")
				t.Logf("log:\n%s", strings.ReplaceAll(log, "},{", "},\n{"))
				for file, want := range map[string]bool{"snponly-signed-shim.efi": name != "bios", "snponly-signed.efi": name != "bios", "snponly.efi": name == "off"} {
					if strings.Contains(log, `"`+file+" sent, ") != want {
						t.Errorf("%s sent: want %v", file, want)
					}
				}
				if strings.Contains(log, `"bad":true`) {
					t.Error("something is wrong in the log")
				}
				// only our own iPXE shows its screen in the web UI; the BIOS client runs that of its network card
				_, c, _ := strings.Cut(api(t, "GET", "/v1/machines", ""), `"mac":"`+mac)
				if _, c, _ = strings.Cut(c, `"screen":`); strings.HasPrefix(c, "true") != (name == "off") {
					t.Errorf("screen in the web UI: %.5s", c)
				}

				switch name {
				case "on":
					boot("uefi-shell")
					t.Logf("not signed: %s", n.screendump(t, vm, vm+"-unsigned"))
					if logs.count(fetched(ip, "/files/uefi-shell/shellx64.efi", "200")) > 0 {
						t.Error("it tried to start the UEFI Shell")
					}
					n.sendkeys(t, vm, "x") // to the menu, which starts the disk
				case "off":
					rescue(func() { api(t, "POST", "/clients/"+mac+"/keys", `{"keys":"t"}`) })
					n.monitor(t, vm, "system_reset")
					waitMenu()
				}
				n.wantSerial(t, serial, "Linux version", 300*time.Second) // the disk: the firmware tries IPv6 first
				if name == "on" {
					n.wantSerial(t, serial, "Secure boot enabled", 10*time.Second)
					boot("")
					rescue(func() { n.sendkeys(t, vm, "t") })
				}
			})
		}
	})
	n.watch()
}

// TestSecureBootKey enrolls the key of PXEChamp with the keyboard of the machine. From then on our own
// iPXE starts there with Secure Boot on, and still nothing that is not signed.
func TestSecureBootKey(t *testing.T) {
	disk := debianDisk(t)
	n := newTestnet(t)
	data := n.path("data")
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", data).Run() })
	bin := build(t, n.dir)
	shell, _ := filepath.Abs("../entries/uefi-shell/shellx64.efi")
	// changed: the kernel of Debian with another byte; foreign: the UEFI Shell with the key of somebody else
	for id, start := range map[string]string{"shell": "chain --autofree {{.URL}}/shell.efi", "foreign": "chain --autofree {{.URL}}/foreign.efi",
		"changed": "kernel {{.URL}}/changed && shim ${server}/files/debian-trixie/debian-installer/amd64/bootnetx64.efi ||\n  boot"} {
		plugin(t, data, id, "category: tools\nsort: zz\nsecure_boot: true\nscript: |\n  "+start+" ||\n  imgfree\n  imgfetch {{.URL}}/refused ||\n  goto menu\n", nil)
	}
	sudo(t, bin, "update", "--data", data, "debian-trixie") // after the images: it makes the folder as root
	sudo(t, "sh", "-ec", `cd "$1/custom/image-plugins"
		cp "$1/entries/debian-trixie/current/debian-installer/amd64/linux" changed/changed
		printf X | dd of=changed/changed bs=1 seek=5000000 conv=notrunc status=none
		cp "$2" shell/shell.efi
		openssl req -new -x509 -newkey rsa:2048 -nodes -subj /CN=Foreign -keyout "$1/key" -out "$1/crt" 2>/dev/null
		sbsign --key "$1/key" --cert "$1/crt" --output foreign/foreign.efi shell/shell.efi`, "sh", data, shell)
	logs, api := n.loggedIn(bin, data)
	api(t, "PUT", "/entries/shell", `{"enabled":true}`)
	api(t, "PUT", "/entries/foreign", `{"enabled":true}`)
	api(t, "PUT", "/entries/changed", `{"enabled":true}`)

	const vm, mac = "TestSecureBootKey", "52:54:00:93:00:09"
	serial := n.path("key.serial")
	n.vm(t, vm, mac, true, 1280, "virtio-net-pci", append(n.secureVM(t, vm, true), "-cpu", "host", "-serial", "file:"+serial,
		"-drive", "if=none,id=disk,snapshot=on,file="+disk, "-device", "virtio-blk-pci,drive=disk,bootindex=2")...)
	ip := n.waitLease(t, mac, 90*time.Second)
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("on failure: %s\nlog: %s", n.screendump(t, vm, vm+"-failed"), strings.ReplaceAll(api(t, "GET", "/v1/machines/"+mac+"/log", ""), "},{", "},\n{"))
		}
	})
	menu := fetched(ip, "/client/next", "200")
	menus := 0 // before the last restart
	reset := func() {
		menus = logs.count(menu)
		n.monitor(t, vm, "system_reset")
	}
	waitMenu := func(own bool) {
		t.Helper()
		logs.waitN(t, "menu", menus+1, 180*time.Second, menu)
		time.Sleep(2 * time.Second)
		if screen := strings.Contains(api(t, "GET", "/v1/machines", ""), `"screen":true`); screen != own {
			t.Fatalf("screen in the web UI: %v", screen)
		}
	}
	waitMenu(false)
	n.sendkeys(t, vm, "end", "up") // the last one is the advanced view
	t.Logf("menu: %s", n.screendump(t, vm, vm+"-1-menu"))
	n.sendkeys(t, vm, "ret")
	time.Sleep(time.Second)
	t.Logf("what to do: %s", n.screendump(t, vm, vm+"-2-page"))
	n.sendkeys(t, vm, "e")
	logs.wait(t, "MokManager", 30*time.Second, fetched(ip, "/client/mmx64.efi", "200"))
	time.Sleep(3 * time.Second)
	menus = logs.count(menu)
	n.enroll(t, vm, true)
	waitMenu(true)
	t.Logf("our iPXE: %s", n.screendump(t, vm, vm+"-5-own"))
	log := api(t, "GET", "/v1/machines/"+mac+"/log", "")
	if !strings.Contains(log, `"snponly.efi sent, `) || strings.Contains(log, `"bad":true`) {
		t.Errorf("log: %s", log)
	}

	for id, file := range map[string]string{"shell": "shell.efi", "foreign": "foreign.efi", "changed": "changed"} {
		api(t, "PUT", "/v1/machines/"+mac, `{"next":"`+id+`"}`)
		api(t, "POST", "/v1/machines/"+mac+"/now", "")
		refused := fetched(ip, "/files/"+id+"/refused", "404")
		for range 15 { // the shim wants an OK
			time.Sleep(2 * time.Second)
			if logs.count(refused) > 0 {
				break
			}
			t.Logf("%s: %s", id, n.screendump(t, vm, vm+"-6-"+id))
			n.sendkeys(t, vm, "ret")
		}
		logs.wait(t, id+" refused", 5*time.Second, refused)
		if logs.count(fetched(ip, "/files/"+id+"/"+file, "200")) == 0 {
			t.Errorf("%s was not loaded, so nobody refused it", file)
		}
		reset()
		waitMenu(true)
	}

	api(t, "PUT", "/v1/machines/"+mac, `{"next":"uefi-shell"}`)
	api(t, "POST", "/v1/machines/"+mac+"/now", "")
	time.Sleep(3 * time.Second)
	t.Logf("not signed: %s", n.screendump(t, vm, vm+"-7-unsigned"))
	if logs.count(fetched(ip, "/files/uefi-shell/shellx64.efi", "200")) > 0 {
		t.Error("it tried to start the UEFI Shell")
	}
	n.sendkeys(t, vm, "x") // to the menu, which starts the disk
	n.wantSerial(t, serial, "Secure boot enabled", 300*time.Second)
	api(t, "PUT", "/v1/machines/"+mac, `{"next":"debian-trixie"}`)
	n.monitor(t, vm, "system_reset")
	t.Logf("installer: %s", n.waitScreen(t, vm, 180*time.Second, installerShown))
}

// enroll goes through MokManager, from its first screen to the restart. With a disk in the machine
// that has an EFI partition, iPXE is the second one in the list.
func (n *testnet) enroll(t *testing.T, vm string, disk bool) {
	t.Helper()
	iPXE := []string{"ret"}
	if disk {
		iPXE = []string{"down", "ret"}
	}
	for i, keys := range [][]string{{"ret"}, {"down", "ret"}, iPXE, {"ret"}, {"ret"}, {"ret"}, {"down", "ret"}, {"down", "ret"}, {"ret"}} {
		n.sendkeys(t, vm, keys...)
		time.Sleep(1500 * time.Millisecond)
		if i == 4 {
			t.Logf("fingerprint: %s", n.screendump(t, vm, vm+"-3-fingerprint"))
		}
		if i == 7 {
			t.Logf("enrolled: %s", n.screendump(t, vm, vm+"-4-enrolled"))
		}
	}
}

func (n *testnet) wantSerial(t *testing.T, file, want string, timeout time.Duration) {
	t.Helper()
	for end := time.Now().Add(timeout); time.Now().Before(end); time.Sleep(time.Second) {
		if exec.Command("sudo", "grep", "-qi", want, file).Run() == nil {
			return
		}
	}
	out, _ := exec.Command("sudo", "tail", "-c", "2000", file).Output()
	t.Fatalf("no %q on the serial port within %s:\n%s", want, timeout, out)
}

// secureFiles are what a system without a check of its screen in bootCases loads by itself: then its kernel runs.
var secureFiles = map[string]string{
	"clonezilla": "live/filesystem.squashfs",
	"grml":       "live/grml-full-amd64/grml-full-amd64.squashfs",
	"kde-neon":   "medium.iso",
}

// TestShims starts every image that has a shim, with Secure Boot on, one at a time. Quick install, which
// needs a system first, is in TestQuickInstall/secure, hwinfo in TestHardwareInfo/secure.
// One alone: -run TestShims/grml. The names are short: the path of a socket has at most 107 characters.
func TestShims(t *testing.T) {
	bin := build(t, t.TempDir())
	yamls, _ := filepath.Glob("../entries/*/entry.yaml")
	for i, file := range yamls {
		id := filepath.Base(filepath.Dir(file))
		if b, _ := os.ReadFile(file); id == "quick-install" || strings.Contains(string(b), "\nuses: ") || !strings.Contains(string(b), "\nshim: ") {
			continue
		}
		t.Run(id, func(t *testing.T) {
			c := bootCases[slices.IndexFunc(bootCases, func(c bootCase) bool { return c.id == id })]
			if id == "opensuse-tumbleweed" {
				c.screen = shows(0, 0, 170) // linuxrc, which asks for the internet
			}
			n := newTestnet(t)
			data, err := os.MkdirTemp(filepath.Dir(cacheDir), "pxechamp-e2e-secureboot-") // big, so not in /tmp
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", data).Run() })
			os.MkdirAll(filepath.Join(data, "entries"), 0o755)
			exec.Command("cp", "-al", filepath.Join(cacheDir, "entries", id), filepath.Join(data, "entries")).Run()
			start := time.Now()
			sudo(t, bin, "update", "--data", data, id)
			t.Logf("update in %s", time.Since(start).Round(time.Second))
			logs, api := n.loggedIn(bin, data)
			vm, mac := "shim-"+id, fmt.Sprintf("52:54:00:92:00:%02x", i+1)
			n.vm(t, vm, mac, true, cmp.Or(c.memMiB, 3072), "virtio-net-pci", append(n.secureVM(t, vm, true), "-cpu", "host", "-smp", "2")...)
			ip := n.waitLease(t, mac, 90*time.Second)
			t.Cleanup(func() {
				if t.Failed() {
					t.Logf("on failure: %s\nlog: %s", n.screendump(t, vm, vm+"-failed"), api(t, "GET", "/v1/machines/"+mac+"/log", ""))
				}
			})
			logs.wait(t, "menu", 180*time.Second, fetched(ip, "/client/next", "200"))
			api(t, "PUT", "/v1/machines/"+mac, `{"next":"`+choice(get(t, "/boot.ipxe"), id)+`"}`)
			n.monitor(t, vm, "system_reset")
			start = time.Now()
			if f := secureFiles[id]; f != "" {
				logs.wait(t, f, 400*time.Second, func(l string) bool { // the system may have another address than iPXE
					return strings.Contains(l, "msg=http") && field(l, "path") == "/files/"+id+"/"+f && field(l, "status") == "200"
				})
			} else {
				n.waitScreen(t, vm, 600*time.Second, c.screen)
			}
			time.Sleep(5 * time.Second)
			t.Logf("started after %s: %s", time.Since(start).Round(time.Second), n.screendump(t, vm, vm))
		})
	}
}
