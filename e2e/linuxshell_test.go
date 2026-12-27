//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// watchCache has what the images in cacheDir lack: alpine/, the packages of Alpine for a network without
// internet (alpine-repo.py), and entries/ of Debian and AlmaLinux with their shim for Secure Boot
// (pxechamp update --data watchCache debian-trixie almalinux-10), when those in cacheDir are older.
const watchCache = "/var/tmp/pxechamp-e2e-watch"

// alpineRepo lets the server serve watchCache/alpine.
func alpineRepo(t *testing.T, data string) {
	plugin(t, data, "alpine-repo", "category: tools\nscript: imgfetch {{.URL}}/alpine/\n", nil)
	sudo(t, "cp", "-r", watchCache+"/alpine", pluginDir(data, "alpine-repo"))
}

// watchServer starts the server with links to the images of TestLinuxScreen.
func (n *testnet) watchServer(t *testing.T) (*logLines, func(t *testing.T, method, path, body string) string) {
	bin, data := build(t, n.dir), n.path("data")
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", data).Run() })
	os.MkdirAll(filepath.Join(data, "entries"), 0o755)
	os.MkdirAll(filepath.Join(data, "custom/isos"), 0o755)
	for _, i := range watchImages { // links: they are big, and nothing updates them here
		dir := filepath.Join(watchCache, "entries", i.id) // newer ones, with a shim
		if _, err := os.Stat(dir); err != nil {
			dir = filepath.Join(cacheDir, "entries", i.id)
		}
		os.Symlink(dir, filepath.Join(data, "entries", i.id))
	}
	if _, err := os.Stat(watchCache + "/alpine"); err == nil {
		alpineRepo(t, data)
	}
	return n.loggedIn(bin, data)
}

// TestLinuxShell logs in from a terminal to the Linux that starts, with the name and the password of the
// page: the shell in it is that of the web UI, too. In the suite only Arch. The live systems have SELinux on, they are
// ISOs in the folder PXECHAMP_ISOS: PXECHAMP_ISOS=/var/tmp/pxechamp-isos go test -tags e2e -run TestLinuxShell/iso-fedora ./e2e
// (UEFI=1: not with BIOS)
func TestLinuxShell(t *testing.T) {
	n := newTestnet(t)
	logs, api := n.watchServer(t)
	os.WriteFile(n.path("askpass"), []byte("#!/bin/sh\necho \"$PASSWORD\"\n"), 0o755)
	for k, i := range []struct {
		id, args, prompt string
		memMiB           int
	}{
		{"archlinux", "", "root@archiso", 3072},
		{"debian-trixie", "", "", 1024},
		{"alpine", "alpine_repo=http://10.99.0.2:7930/files/alpine-repo/alpine/main", "login:", 1024},
		{"almalinux-10", "", "", 4096},
		{"systemrescue", "", "root@sysrescue", 4096},
		{"iso-fedora", "", "", 5900}, // the desktop
		{"iso-alma", "", "", 5900},
		{"iso-kde", "", "", 5900},
	} {
		if !named(i.id) && i.id != "archlinux" {
			continue
		}
		t.Run(i.id, func(t *testing.T) {
			name, live := strings.CutPrefix(i.id, "iso-")
			if live {
				if err := os.Symlink(filepath.Join(os.Getenv("PXECHAMP_ISOS"), name+".iso"), filepath.Join(n.path("data"), "custom/isos", name+".iso")); err != nil {
					t.Fatal(err)
				}
				logs.wait(t, "the ISO", 60*time.Second, func(l string) bool { return strings.Contains(l, "msg=iso ") && field(l, "file") == name+".iso" })
				time.Sleep(time.Second)
				i.id = regexp.MustCompile("\\b" + i.id + "-[0-9a-f]{4}\\b").FindString(api(t, "GET", "/v1/images", ""))
			}
			api(t, "PUT", "/entries/"+i.id, fmt.Sprintf(`{"enabled":true,"args":%q}`, i.args))
			vm, mac := strings.ReplaceAll(t.Name(), "/", "-"), fmt.Sprintf("52:54:00:99:20:%02x", k+1)
			n.vm(t, vm, mac, os.Getenv("UEFI") != "", i.memMiB, "virtio-net-pci", "-cpu", "host", "-smp", "4")
			ip := n.waitLease(t, mac, 90*time.Second)
			w := &watchVM{t: t, n: n, vm: vm, mac: mac, api: api}
			api(t, "PUT", "/v1/machines/"+mac, fmt.Sprintf(`{"next":%q}`, choice(get(t, "/boot.ipxe"), i.id)))
			if strings.HasPrefix(i.id, "debian") {
				debianQuestions(w)
			}
			if !w.wait("prompt", 300*time.Second, func(s linuxScreen) bool {
				return s.Linux != nil && (s.Linux.Graphics || i.prompt != "") && strings.Contains(s.String(), i.prompt)
			}) {
				return
			}
			if i.prompt == "" { // an installer with a picture; the address of Debian changes until it asks about the route
				w.rests()
			}
			l := w.screen().Linux.Login
			t.Logf("login: %+v", l)
			ssh := func(password, stdin string) string {
				cmd := exec.Command("sudo", "ip", "netns", "exec", ns+"-router", "env", "TERM=xterm-kitty", "SSH_ASKPASS="+n.path("askpass"), "SSH_ASKPASS_REQUIRE=force", "PASSWORD="+password,
					"timeout", "40", "ssh", "-tt", "-F", "none", "-p", l.Port, "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null", "-o", "LogLevel=ERROR",
					"-o", "PubkeyAuthentication=no", "-o", "NumberOfPasswordPrompts=1", l.User+"@"+l.Host)
				in, _ := cmd.StdinPipe()
				go func() {
					for line := range strings.Lines(stdin) {
						time.Sleep(time.Second)
						io.WriteString(in, line)
					}
				}()
				out, err := cmd.CombinedOutput()
				return fmt.Sprintf("%s (%v)", out, err)
			}
			if live {
				before := w.picture()
				w.tap(125)                                                         // the key with the logo
				w.wait("another picture", 30*time.Second, func(linuxScreen) bool { // not the same as on the machine: photos are JPEG
					now := w.picture()
					return before != nil && now != nil && pixels(now, before) > len(now.Pix)/4/10
				})
				got := ssh(l.Password, "getenforce; id -Z\nexit\n")
				t.Logf("SELinux: %s", got)
				if !strings.Contains(got, "Enforcing") || !strings.Contains(got, "unconfined_t") {
					t.Error("the shell is not that of root with SELinux on")
				}
			}
			got := ssh(l.Password, "id\ntty; stty size; echo $TERM $SHELL $0 $LANG; stty -a | grep -o iutf8\necho grüße; head -n 1 /etc/os-release; cat /proc/1/comm; ls /\n"+
				"(sleep 1000 &)\necho a-$((40+2))\nexit 7\n")
			t.Logf("the shell: %s", got)
			for _, want := range []string{"uid=0", "/dev/pts/", "grüße", "a-42", "(exit status 7)"} {
				if !strings.Contains(got, want) {
					t.Errorf("no %q", want)
				}
			}
			file := n.path("dropped")
			if out, err := exec.Command("sh", "-c", "head -c 20000001 /dev/urandom >"+file+"; sha256sum <"+file).Output(); err != nil {
				t.Error(err)
			} else {
				sum := strings.Fields(string(out))[0]
				drop := func(name string, more ...string) string {
					start := time.Now()
					out, _ := exec.Command("sudo", append([]string{"ip", "netns", "exec", ns + "-server", "env", "PATH=" + os.Getenv("PATH"), "node", "drop.mjs", n.path("cookies"), mac, name, file}, more...)...).CombinedOutput()
					t.Logf("dropped %q in %s: %s", name, time.Since(start).Round(10*time.Millisecond), out)
					var f struct{ Path string }
					json.Unmarshal(out, &f)
					return f.Path
				}
				drop("cut", "5000000")
				one, two := drop("a \"b\" $(id).conf"), drop("a \"b\" $(id).conf")
				if path.Base(one) != "a \"b\" $(id).conf" || path.Base(two) != "a \"b\" $(id)-2.conf" {
					t.Errorf("dropped as %q and %q", one, two)
				}
				got := ssh(l.Password, "cd "+path.Dir(one)+"/\nls -lA\nsha256sum a*.conf\nexit\n")
				if strings.Count(got, sum) != 2 || strings.Contains(got, "cut") || strings.Contains(got, ".pxechamp-") {
					t.Errorf("not the two files: %s", got)
				}
			}
			if out := ssh("wrong", "id\n"); !strings.Contains(out, "Permission denied") {
				t.Errorf("a wrong password: %s", out)
			}
			if m := api(t, "GET", "/clients/"+mac+"/messages", ""); !strings.Contains(m, "Linux version") || strings.Count(m, "\n") < 100 {
				t.Errorf("messages: %d bytes, %.300q", len(m), m)
			} else {
				t.Logf("messages: %d bytes, %d lines, the last ones: %q", len(m), strings.Count(m, "\n"), m[max(0, len(m)-300):])
			}
			w.shot("shell") // the monitor shows nothing of it
			if live {       // a new connection, and the way back to the menu
				ssh(l.Password, "kill $(pgrep -f @pxechamp-ssh)\n")
				w.wait("the new connection", 60*time.Second, func(s linuxScreen) bool { return s.Linux != nil })
				w.rests()
				if got := ssh(l.Password, "id -Z\nexit\n"); !strings.Contains(got, "unconfined_t:") {
					t.Errorf("the shell after that: %s", got)
				}
				if got := ssh(l.Password, "journalctl -b | grep 'denied .*\\(dropbear\\|pxechamp\\)'; echo none-$?\nexit\n"); !strings.Contains(got, "none-1") {
					t.Errorf("SELinux had something against us, the desktop may tell: %s", got)
				}
				menu := fetched(ip, "/client/next", "200")
				before := logs.count(menu)
				api(t, "POST", "/v1/machines/"+mac+"/restart", "")
				logs.waitN(t, "the menu again", before+1, 120*time.Second, menu)
			}
			t.Logf("log: %s", api(t, "GET", "/v1/machines/"+mac+"/log", ""))
		})
	}
	n.watch()
}

// TestLinuxScreenCost starts three images with and without the program, until Arch answers on port 22 and the
// others show their installer. Then five machines are on at once and nobody looks: what that costs PXEChamp.
func TestLinuxScreenCost(t *testing.T) {
	if !named("Cost") {
		t.Skip("25 minutes: -run TestLinuxScreenCost")
	}
	n := newTestnet(t)
	logs, api := n.withImages(t, "archlinux", "debian-trixie", "fedora")
	for i, c := range []struct {
		id, last string
		memMiB   int
		shown    func(string) error
	}{{"archlinux", "archlinux/arch/boot/x86_64/initramfs-linux.img", 3072, nil}, {"debian-trixie", "debian-trixie/debian-installer/amd64/initrd.gz", 1024, installerShown}, {"fedora/graphical-installer", "fedora/initrd.img", 4096, anacondaShown}} {
		t.Run(strings.Split(c.id, "/")[0], func(t *testing.T) {
			vm, mac := fmt.Sprintf("cost-%d", i), fmt.Sprintf("52:54:00:99:00:%02x", 0x30+i)
			n.vm(t, vm, mac, false, c.memMiB, "virtio-net-pci", "-cpu", "host", "-smp", "2")
			ip := n.waitLease(t, mac, 90*time.Second)
			for round := range 8 {
				on := round%2 == 1
				api(t, "PUT", "/settings", fmt.Sprintf(`{"update_time":"04:00","menu_timeout":5,"linux_screen":%v}`, on))
				api(t, "PUT", "/v1/machines/"+mac, fmt.Sprintf(`{"next":%q}`, c.id))
				if round > 0 {
					n.monitor(t, vm, "system_reset")
				}
				logs.waitN(t, "initramfs", round+1, 120*time.Second, fetched(ip, "/files/"+c.last, "200"))
				start := time.Now()
				for up := false; !up; time.Sleep(200 * time.Millisecond) {
					if c.shown != nil {
						up = c.shown(n.screendump(t, vm, vm)) == nil
					} else {
						up = exec.Command("sudo", "ip", "netns", "exec", ns+"-router", "bash", "-c", "exec 3<>/dev/tcp/"+ip+"/22 && read -t 1 -u 3").Run() == nil
					}
					if time.Since(start) > 200*time.Second {
						t.Fatalf("not up: %s", n.screendump(t, vm, vm+"-failed"))
					}
				}
				t.Logf("screen %v: %s", on, time.Since(start).Round(100*time.Millisecond))
			}
		})
	}
	pid, _ := exec.Command("sh", "-c", "for p in $(sudo ip netns pids "+ns+"-server); do grep -qx pxechamp /proc/$p/comm && echo $p; done").Output()
	for _, on := range []bool{false, true} {
		t.Run(fmt.Sprintf("five-%v", on), func(t *testing.T) {
			usage := func(when string) {
				out, _ := exec.Command("sudo", "sh", "-c", "p="+strings.TrimSpace(string(pid))+"; grep -E 'VmRSS' /proc/$p/status; cut -d' ' -f14,15 /proc/$p/stat").Output()
				t.Logf("screen %v, %s: %s", on, when, strings.Join(strings.Fields(string(out)), " "))
			}
			api(t, "PUT", "/settings", fmt.Sprintf(`{"update_time":"04:00","menu_timeout":5,"linux_screen":%v}`, on))
			usage("before")
			for i := range 5 {
				vm, mac := fmt.Sprintf("five-%v-%d", on, i), fmt.Sprintf("52:54:00:99:00:%02x", 0x40+i)
				n.vm(t, vm, mac, true, 1024, "virtio-net-pci", "-cpu", "host")
				n.waitLease(t, mac, 90*time.Second)
				api(t, "PUT", "/v1/machines/"+mac, `{"next":"debian-trixie"}`)
			}
			for i := range 5 {
				n.waitScreen(t, fmt.Sprintf("five-%v-%d", on, i), 180*time.Second, installerShown)
			}
			time.Sleep(30 * time.Second)
			usage("five are on")
			time.Sleep(60 * time.Second)
			usage("a minute later")
		})
	}
}

// TestLinuxScreenMissing: PXEChamp can not hand out the program, as it has no key. The images start all the
// same, also the one with its initramfs inside the kernel (ShredOS).
func TestLinuxScreenMissing(t *testing.T) {
	n := newTestnet(t)
	os.MkdirAll(n.path("data"), 0o755)
	if err := os.WriteFile(n.path("data/linuxscreen.pem"), []byte("no key"), 0o600); err != nil {
		t.Fatal(err)
	}
	logs, api := n.withImages(t, "debian-trixie", "shredos")
	for i, c := range []struct {
		id, nic string
		uefi    bool
		shown   func(string) error
	}{{"debian-trixie", "virtio-net-pci", false, installerShown}, {"debian-trixie", "virtio-net-pci", true, installerShown}, {"shredos", "e1000e", false, shows(0, 0, 170)}, {"shredos", "e1000e", true, shows(0, 0, 170)}} {
		vm, mac := fmt.Sprintf("missing-%s-%v", c.id, c.uefi), fmt.Sprintf("52:54:00:99:32:%02x", i+1)
		t.Run(vm, func(t *testing.T) {
			disk := n.path(vm + ".disk") // for the list of ShredOS
			sudo(t, "truncate", "-s", "1M", disk)
			n.vm(t, vm, mac, c.uefi, 2048, c.nic, "-drive", "file="+disk+",format=raw,if=virtio")
			ip := n.waitLease(t, mac, 90*time.Second)
			api(t, "PUT", "/v1/machines/"+mac, fmt.Sprintf(`{"next":%q}`, c.id))
			logs.wait(t, "the refusal", 180*time.Second, fetched(ip, "/client/watcher", "404"))
			t.Logf("started: %s", n.waitScreen(t, vm, 180*time.Second, c.shown))
		})
	}
	n.watch()
}

// TestLinuxScreenGone takes the server away from a running Linux: for a minute, then for good.
// It ends after 15 minutes. A reset in between shows how fast the menu is back.
func TestLinuxScreenGone(t *testing.T) {
	if !named("Gone") {
		t.Skip("18 minutes: -run TestLinuxScreenGone")
	}
	n := newTestnet(t)
	_, api := n.watchServer(t)
	api(t, "PUT", "/entries/alpine", `{"enabled":true,"args":"alpine_repo=http://10.99.0.2:7930/files/alpine-repo/alpine/main"}`)
	const vm, mac = "TestLinuxScreenGone", "52:54:00:99:31:01"
	n.vm(t, vm, mac, true, 1024, "virtio-net-pci", "-cpu", "host")
	n.waitLease(t, mac, 90*time.Second)
	w := &watchVM{t: t, n: n, vm: vm, mac: mac, api: api}
	boot := func() {
		api(t, "PUT", "/v1/machines/"+mac, `{"next":"alpine"}`)
		w.shows("login:", 180*time.Second)
	}
	boot()
	n.monitor(t, vm, "system_reset")
	start := time.Now()
	for !strings.Contains(api(t, "GET", "/v1/machines", ""), `"screen":true`) && time.Since(start) < 90*time.Second {
		time.Sleep(200 * time.Millisecond)
	}
	t.Logf("the menu is on the screen %s after the reset", time.Since(start).Round(time.Second))
	api(t, "PUT", "/v1/machines/"+mac, `{"next":"alpine"}`)
	api(t, "POST", "/v1/machines/"+mac+"/now", "")
	w.shows("login:", 180*time.Second)
	w.press("root\r")
	time.Sleep(2 * time.Second)
	link := func(to string) { sudo(t, "ip", "-n", ns, "link", "set", "v-server", to) }
	link("down")
	time.Sleep(60 * time.Second)
	link("up")
	w.shows("localhost:~#", 60*time.Second)
	link("down")
	count := func(name string) {
		n.sendkeys(t, vm, "c", "l", "e", "a", "r", "ret", "p", "s", "ret")
		time.Sleep(time.Second)
		t.Logf("%s: %s", name, n.screendump(t, vm, vm+"-"+name))
	}
	time.Sleep(13 * time.Minute)
	count("after-13-min")
	time.Sleep(3 * time.Minute)
	count("after-16-min")
	link("up")
}
