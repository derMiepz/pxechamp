//go:build e2e

package e2e

import (
	"cmp"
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

// TestWindowsUnattended installs Windows 11 Pro, Windows Server and others from the web UI, without a key at the machine, until
// the new Windows says that it is there. Then it looks for the password on the disk.
func TestWindowsUnattended(t *testing.T) {
	for _, c := range []struct {
		name, version, image, user string
		uefi, drivers              bool
		virtio                     string // the disk, as Proxmox makes it, with a VirtIO network card
	}{
		{"win11", win11, "Windows 11 Pro", "champ", true, true, ""},
		{"server", server2025, "Windows Server 2025 SERVERSTANDARD", "Administrator", true, false, ""},
		{"server2022", server2022, "Windows Server 2022 SERVERSTANDARD", "Administrator", true, false, ""},
		{"server2019", server2019, "Windows Server 2019 SERVERSTANDARD", "Administrator", true, false, ""},
		{"server-fr", server2025 + "-fr-fr", "Windows Server 2025 SERVERSTANDARD", "Administrator", true, false, ""}, // its account is Administrateur
		{"win10", win10, "Windows 10 Pro", "champ", true, false, ""},
		{"win11-ja", win11 + "-ja-jp", "Windows 11 Pro", "champ", true, false, ""},
		{"win11-old-pc", win11, "Windows 11 Pro", "champ", true, false, ""},
		{"iso", server2025, "Windows Server 2025 SERVERSTANDARD", "Administrator", true, false, ""}, // dropped in as one's own
		{"iso2016", "windows-server-2016/14393.0", "Windows Server 2016 SERVERSTANDARD", "Administrator", true, false, ""},
		{"core-bios", server2025, "Windows Server 2025 SERVERSTANDARDCORE", "Administrator", false, false, ""},
		{"win11-virtio", win11, "Windows 11 Pro", "champ", true, false, virtioSCSI},
		{"server-virtio", server2025, "Windows Server 2025 SERVERSTANDARD", "Administrator", true, false, virtioBlk},
		{"2022-virtio", server2022, "Windows Server 2022 SERVERSTANDARD", "Administrator", true, false, virtioSCSI},
		{"2019-bios", server2019, "Windows Server 2019 SERVERSTANDARD", "Administrator", false, false, virtioBlk},
		{"win10-virtio", win10, "Windows 10 Pro", "champ", true, false, virtioSCSI},
		{"win11-proxmox", win11, "Windows 11 Pro", "champ", true, false, "proxmox"},
		{"server-proxmox", server2025, "Windows Server 2025 SERVERSTANDARD", "Administrator", true, false, "proxmox"},
		{"win10-proxmox", win10, "Windows 10 Pro", "champ", false, false, "proxmox"},
	} {
		t.Run(c.name, func(t *testing.T) {
			id, _, _ := strings.Cut(c.version, "/")
			var n *testnet
			var logs *logLines
			if strings.HasPrefix(c.name, "iso") {
				n, logs, id, _ = newWindowsISO(t, filepath.Join(winDir, c.version, "windows.iso"))
			} else {
				n, logs = newWindows(t, c.version)
			}
			if c.drivers {
				if err := os.CopyFS(n.path("data/drivers"), os.DirFS(winDrivers)); err != nil {
					t.Fatal(err)
				}
			}
			hardware, disk, cpu := n.sataDisk, "disk.img", "host"
			if c.virtio == "proxmox" {
				hardware = func(t *testing.T) []string { return n.proxmox(t, c.uefi, false) }
			} else if c.name == "win11-old-pc" {
				cpu = oldCPU
				n.noTPM(t)
			} else if strings.HasPrefix(c.version, win11) {
				hardware, disk = func(t *testing.T) []string { return n.pc11(t, false) }, "pc11.img"
			}
			args := hardware(t)
			if c.virtio != "" && c.virtio != "proxmox" {
				args = n.virtio(t, args, c.virtio)
			}
			vm, ip := n.clientHW(t, c.uefi, 4096, cmp.Or(n.windowsNIC, "e1000e"), append([]string{"-cpu", cpu, "-smp", "4"}, args...)...)
			mac := fmt.Sprintf("52:54:00:99:00:%02x", macs.Load())
			logs.wait(t, "menu", 180*time.Second, fetched(ip, "/client/next", "200")) // earlier, this start would take the wish
			n.api(t, "PUT", "/v1/machines/"+mac, `{"next":"`+id+`/unattended"}`)
			n.monitor(t, vm, "system_reset")
			t.Cleanup(func() {
				t.Log(logs.tail(40, func(l string) bool {
					return strings.Contains(l, "quick install") || strings.Contains(l, "path=/client/")
				}))
			})
			offer := n.installState(t, vm, mac, "waiting", 15*time.Minute)
			t.Log(n.screendump(t, vm, vm+"-asks"))
			image := regexp.MustCompile(`"id":"(` + c.image + `)"`).FindStringSubmatch(offer)
			run := regexp.MustCompile(`"id":"(\w+)"`).FindStringSubmatch(offer)
			password := regexp.MustCompile(randomPassword).FindString(offer)
			if image == nil || run == nil || password == "" {
				t.Fatal("the offer lacks something")
			}
			if strings.HasPrefix(c.name, "iso") && !strings.Contains(offer, `"image":""`) {
				t.Errorf("it picks one of the editions in the ISO by itself: %s", offer)
			}
			start := time.Now()
			n.api(t, "PUT", "/install/"+mac, fmt.Sprintf(`{"id":"%s","confirm":true,"image":"%s","disk":"Disk 0","hostname":"winbox","user":"%s","password":"%s","timezone":"Europe/Vienna","keymap":"%s"}`, run[1], image[1], c.user, password, map[bool]string{true: "jp", false: "de"}[c.name == "win11-ja"]))
			menus := func() int { return logs.count(fetched(ip, "/client/next", "200")) }
			before := menus()
			for shots := 1; menus() == before; shots++ {
				if time.Since(start) > 75*time.Minute {
					t.Fatalf("not copied: %s", n.screendump(t, vm, vm+"-failed"))
				}
				time.Sleep(20 * time.Second)
				n.screendump(t, vm, fmt.Sprintf("%s-%02d", vm, min(shots, 12)))
				t.Logf("%s %s", time.Since(start).Round(time.Second), regexp.MustCompile(`"state":"\w+","percent":\d+,"text":"[^"]*"`).FindString(n.api(t, "GET", "/install/"+mac, "")))
			}
			t.Logf("files copied after %s", time.Since(start).Round(time.Second))
			n.installState(t, vm, mac, "done", 25*time.Minute)
			t.Logf("installed after %s", time.Since(start).Round(time.Second))
			time.Sleep(3 * time.Minute) // the first sign-in goes on
			t.Log(n.screendump(t, vm, vm+"-desktop"))
			again := menus() + 1 // the automatic sign-in was for once
			n.monitor(t, vm, "system_reset")
			logs.waitN(t, "menu after the installation", again, 180*time.Second, fetched(ip, "/client/next", "200"))
			time.Sleep(4 * time.Minute)
			t.Log(n.screendump(t, vm, vm+"-signin"))
			n.monitor(t, vm, "system_powerdown")
			time.Sleep(90 * time.Second)
			t.Log(n.screendumpSoft(vm))
			out, err := exec.Command("sudo", "sh", "-c", winSecrets, "sh", n.path(disk), password).CombinedOutput()
			t.Logf("%v\n%s", err, out)
			if s := string(out); strings.Contains(s, "FOUND") || strings.Contains(s, "LEFT") || !strings.Contains(s, "files looked at") {
				t.Error("the password is still on the disk")
			}
		})
	}
}

// TestWindowsLanguages has a Windows 11 in English and German: the submenu, the setup of the English one, then the German one
// Unattended up to its desktop.
func TestWindowsLanguages(t *testing.T) {
	german := win11 + "-de-de"
	if _, err := os.Stat(filepath.Join(winDir, german)); err != nil {
		t.Skip(err)
	}
	n, logs := newWindows(t, win11)
	id, v, _ := strings.Cut(german, "/")
	dir := n.path("data/entries/" + id + ".de-de")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.Symlink(filepath.Join(winDir, german), filepath.Join(dir, v))
	os.Symlink(v, dir+"/current")
	n.api(t, "PUT", "/entries/"+id, `{"language":"de-de"}`) // its update fails without internet, and it stays in the menu

	vm, ip := n.clientHW(t, true, 4096, "e1000e", append([]string{"-cpu", "host", "-smp", "4"}, n.pc11(t, false)...)...)
	mac := fmt.Sprintf("52:54:00:99:00:%02x", macs.Load())
	menu := fetched(ip, "/client/next", "200")
	logs.wait(t, "menu", 180*time.Second, menu)
	time.Sleep(2 * time.Second)
	items := menuItems(get(t, "/boot.ipxe"), "efi")
	n.sendkeys(t, vm, append(slices.Repeat([]string{"down"}, slices.Index(items, id)-slices.Index(items, "local")), "ret")...)
	time.Sleep(2 * time.Second)
	t.Log(n.screendump(t, vm, vm+"-submenu"))
	n.sendkeys(t, vm, "ret")
	n.waitScreen(t, vm, 10*time.Minute, setupShown)
	n.still(t, vm, 10*time.Second)
	t.Log(n.screendump(t, vm, vm+"-setup"))
	if s := n.api(t, "GET", "/v1/machines", ""); !strings.Contains(s, ` · English (Setup)"`) {
		t.Errorf("setup: %s", s)
	}

	n.api(t, "PUT", "/v1/machines/"+mac, `{"next":"`+id+`.de-de/unattended"}`)
	n.monitor(t, vm, "system_reset")
	offer := n.installState(t, vm, mac, "waiting", 15*time.Minute)
	if !strings.Contains(offer, `"keymap":"de"`) {
		t.Errorf("not the German one: %s", offer)
	}
	run := regexp.MustCompile(`"id":"(\w+)"`).FindStringSubmatch(offer)
	password := regexp.MustCompile(randomPassword).FindString(offer)
	n.api(t, "PUT", "/install/"+mac, fmt.Sprintf(`{"id":"%s","confirm":true,"image":"Windows 11 Pro","disk":"Disk 0","hostname":"winbox","user":"champ","password":"%s","timezone":"Europe/Vienna","keymap":"de"}`, run[1], password))
	t.Cleanup(func() {
		t.Log(logs.tail(40, func(l string) bool {
			return strings.Contains(l, "quick install") || strings.Contains(l, "path=/client/")
		}))
	})
	start := time.Now()
	n.installState(t, vm, mac, "done", 150*time.Minute)
	t.Logf("installed after %s", time.Since(start).Round(time.Second))
	time.Sleep(3 * time.Minute) // the first sign-in goes on
	t.Log(n.screendump(t, vm, vm+"-desktop"))
}

// oldCPU says that it is an AMD FX of 2012, which Windows 11 does not support. For a host with an AMD CPU: WinPE hangs when the
// maker is another one.
const oldCPU = "host,family=21,model=2,stepping=0"

// noTPM turns on the switch for PCs without TPM 2.0.
func (n *testnet) noTPM(t *testing.T) {
	n.api(t, "PUT", "/settings", `{"update_time":"04:00","menu_timeout":5,"windows_no_tpm":true}`)
}

// TestWindows11OldPC: without the switch, the setup stops on a PC without TPM 2.0 and Secure Boot. The old CPU is fine for it.
// That it installs with the switch is win11-old-pc of TestWindowsUnattended.
func TestWindows11OldPC(t *testing.T) {
	n, logs := newWindows(t, win11)
	vm, _ := n.windowsSetup(t, logs, win11, true, append(n.sataDisk(t), "-cpu", oldCPU)...)
	n.toImages(t, vm, "tab", "ret")
	n.click(t, vm, "5-stopped", "alt-n") // look at it: "This PC doesn't currently meet Windows 11 system requirements"
	if listShown(n.screendump(t, vm, vm)) == nil {
		t.Error("the list of images is still there")
	}
}

// TestWindowsChoices starts Setup and Unattended in the submenu of a Windows and as the next boot. The plain id is Setup.
func TestWindowsChoices(t *testing.T) {
	n, logs := newWindows(t, server2025)
	id, _, _ := strings.Cut(server2025, "/")
	for _, arch := range []string{"uefi", "bios"} {
		t.Run(arch, func(t *testing.T) {
			vm, ip := n.clientHW(t, arch == "uefi", 4096, "e1000e", append([]string{"-cpu", "host", "-smp", "4"}, n.sataDisk(t)...)...)
			mac := fmt.Sprintf("52:54:00:99:00:%02x", macs.Load())
			menu, share := fetched(ip, "/client/next", "200"), func(l string) bool {
				return strings.Contains(l, `msg="windows share"`) && field(l, "client") == ip
			}
			run := regexp.MustCompile(`"id":"\w+"`)
			last := ""
			for i, c := range []struct{ next, keys, label string }{
				{"", "ret", "Setup"}, {"", "down ret", "Unattended"}, {id, "", "Setup"}, {id + "/setup", "", "Setup"}, {id + "/unattended", "", "Unattended"},
			} {
				if i > 0 {
					n.monitor(t, vm, "system_reset")
				}
				logs.waitN(t, "menu", logs.count(menu)+1, 180*time.Second, menu)
				if c.next != "" {
					n.api(t, "PUT", "/v1/machines/"+mac, `{"next":"`+c.next+`"}`)
					before := logs.count(menu)
					n.monitor(t, vm, "system_reset")
					logs.waitN(t, "menu again", before+1, 180*time.Second, menu)
				} else {
					time.Sleep(2 * time.Second)
					items := menuItems(get(t, "/boot.ipxe"), map[string]string{"uefi": "efi", "bios": "pcbios"}[arch])
					n.sendkeys(t, vm, append(slices.Repeat([]string{"down"}, slices.Index(items, id)-slices.Index(items, "local")), "ret")...)
					time.Sleep(2 * time.Second)
					t.Log(n.screendump(t, vm, vm+"-submenu"))
					n.sendkeys(t, vm, strings.Fields(c.keys)...)
				}
				shares := logs.count(share)
				if c.label == "Setup" {
					logs.waitN(t, "connection to the share", shares+1, 6*time.Minute, share)
					n.waitScreen(t, vm, 180*time.Second, setupShown)
				} else {
					for start := time.Now(); ; time.Sleep(2 * time.Second) {
						if s := n.api(t, "GET", "/install/"+mac, ""); strings.Contains(s, `"state":"waiting"`) && run.FindString(s) != last {
							last = run.FindString(s)
							break
						}
						if time.Since(start) > 6*time.Minute {
							t.Fatalf("not waiting: %s", n.screendump(t, vm, vm+"-failed"))
						}
					}
				}
				if s := n.api(t, "GET", "/v1/machines", ""); !strings.Contains(s, " · "+c.label+`","at"`) {
					t.Errorf("%q %s: %s", c.next, c.label, s)
				}
				t.Logf("%q %s: %s", c.next, c.label, n.screendump(t, vm, fmt.Sprintf("%s-%d", vm, i)))
			}
		})
	}
}

// TestWindowsReboot presses Reboot in Windows Setup, while Windows Unattended waits, and while it writes: each time the
// machine is back in the menu within a minute and starts its next boot.
func TestWindowsReboot(t *testing.T) {
	n, logs := newWindows(t, server2025)
	id, _, _ := strings.Cut(server2025, "/")
	vm, ip := n.clientHW(t, true, 4096, "e1000e", append([]string{"-cpu", "host", "-smp", "4"}, n.sataDisk(t)...)...)
	mac := fmt.Sprintf("52:54:00:99:00:%02x", macs.Load())
	menu := fetched(ip, "/client/next", "200")
	next := func(what string) { n.api(t, "PUT", "/v1/machines/"+mac, `{"next":"`+id+"/"+what+`"}`) }
	reboot := func(when string) {
		t.Helper()
		t.Logf("%s: %s", when, n.screendump(t, vm, vm+"-"+when))
		before, start := logs.count(menu), time.Now()
		n.api(t, "POST", "/v1/machines/"+mac+"/restart", "")
		if s := n.api(t, "GET", "/v1/machines", ""); !strings.Contains(s, `"restart":"network"`) || strings.Contains(s, `"install"`) {
			t.Errorf("%s, right after it: %s", when, s)
		}
		logs.waitN(t, "menu", before+1, time.Minute, menu)
		t.Logf("%s: in the menu after %s", when, time.Since(start).Round(time.Second))
		if s := n.api(t, "GET", "/install/"+mac, ""); !strings.Contains(s, `"state":"none"`) {
			t.Errorf("%s, in the menu: %s", when, s)
		}
	}
	setup := func() {
		t.Helper()
		for start := time.Now(); !strings.Contains(n.api(t, "GET", "/v1/machines", ""), `"setup":true`); time.Sleep(time.Second) {
			if time.Since(start) > 10*time.Minute {
				t.Fatalf("Windows Setup is not connected: %s", n.screendump(t, vm, vm+"-failed"))
			}
		}
	}
	logs.wait(t, "menu", 180*time.Second, menu)
	next("setup")
	n.monitor(t, vm, "system_reset")
	setup()
	n.waitScreen(t, vm, 180*time.Second, setupShown)
	next("unattended")
	reboot("setup")
	setup()
	n.installState(t, vm, mac, "waiting", 6*time.Minute)
	next("unattended")
	reboot("waiting")
	setup()
	offer := n.installState(t, vm, mac, "waiting", 6*time.Minute)
	run := regexp.MustCompile(`"id":"(\w+)"`).FindStringSubmatch(offer)
	n.api(t, "PUT", "/install/"+mac, fmt.Sprintf(`{"id":"%s","confirm":true,"image":"Windows Server 2025 SERVERSTANDARDCORE","disk":"Disk 0","hostname":"winbox","user":"Administrator","password":"%s","timezone":"Europe/Vienna","keymap":"de"}`,
		run[1], regexp.MustCompile(randomPassword).FindString(offer)))
	n.installState(t, vm, mac, "writing", 3*time.Minute)
	time.Sleep(2 * time.Minute) // it copies
	next("setup")
	reboot("writing")
	setup()
	if s := n.api(t, "GET", "/v1/machines", ""); !strings.Contains(s, " · Setup") || strings.Contains(s, `"install"`) {
		t.Errorf("Setup after all that: %s", s)
	}
}

// screendumpSoft: a VM that is off has no screen.
func (n *testnet) screendumpSoft(vm string) string {
	if err := exec.Command("sudo", "test", "-S", n.path(vm+".mon")).Run(); err != nil {
		return "off"
	}
	return "monitor still there"
}

// winSecrets looks into the largest partition of the disk $1 for the password $2. 7z reads NTFS by itself: the driver of the
// kernel hangs on some files of Windows.
const winSecrets = `
o=$(mktemp -d /var/tmp/qwsecXXXX); chmod 755 $o
set -- "$1" "$2" $(python3 -I - "$1" <<'END'
import struct, sys
f = open(sys.argv[1], 'rb'); b = f.read(1 << 20); best = (0, 0)
if b[512:520] == b'EFI PART':
    for n in range(128):
        e = b[1024 + n * 128:][:128]; a, z = struct.unpack('<QQ', e[32:48])
        if any(e[:16]): best = max(best, (z - a + 1, a))
else:
    for n in range(4):
        e = b[446 + n * 16:][:16]; best = max(best, struct.unpack('<I', e[12:]) + struct.unpack('<I', e[8:12]))
print(best[1] * 512, best[0] * 512)
END
)
d=$(losetup -r --show -f -o $3 --sizelimit $4 "$1")
timeout 600 7z x -y -o$o $d Windows/Panther Windows/System32/config Windows/System32/Sysprep Windows/Setup '$WINDOWS.~BT' '$Windows.~BT' >$o.log 2>&1; grep ERROR $o.log; tail -4 $o.log
losetup -d $d
python3 -I - $o "$2" <<'END'
import base64, os, sys
root, pw = sys.argv[1:]
wide = pw.encode('utf-16-le')
hidden = [base64.b64encode((pw + s).encode('utf-16-le'))[:24] for s in ('Password', 'AdministratorPassword')]
needles = [pw.encode(), wide] + hidden + [h.decode().encode('utf-16-le') for h in hidden]
n = 0
for at, _, files in os.walk(root):
    for f in files:
        p = os.path.join(at, f); n += 1
        if 'nattend' in f: print(p[len(root):], os.path.getsize(p))
        if not os.path.isfile(p): continue
        b = open(p, 'rb').read()
        for i, x in enumerate(needles):
            k = b.find(x)
            if k >= 0: print('FOUND', i, p[len(root):], hex(k))
for f in ('unattend.xml', 'unattend-original.xml'):
    if os.path.exists(root + '/Windows/Panther/' + f): print('LEFT', f)
hive = os.path.join(root, 'Windows/System32/config/SYSTEM') # it has the name of the machine, so the search works
soft = open(os.path.join(root, 'Windows/System32/config/SOFTWARE'), 'rb').read()
if b'AutoLogonCount' in soft: print('the name AutoLogonCount is in SOFTWARE') # also when it is deleted
print(n, 'files looked at' if os.path.exists(hive) and 'winbox'.encode('utf-16-le') in open(hive, 'rb').read() else 'files, but no registry')
END
rm -rf $o $o.log
`
