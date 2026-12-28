//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestWindowsQuick installs Windows 11 Pro and Windows Server 2025 from the web UI, without a key at the machine, until
// the new Windows says that it is there. Then it looks for the password on the disk.
func TestWindowsQuick(t *testing.T) {
	for _, c := range []struct {
		name, version, image, user string
		uefi, drivers              bool
	}{
		{"win11", win11, "Windows 11 Pro", "champ", true, true},
		{"server", server2025, "Windows Server 2025 SERVERSTANDARD", "Administrator", true, false},
		{"win10", win10, "Windows 10 Pro", "champ", true, false},
		{"core-bios", server2025, "Windows Server 2025 SERVERSTANDARDCORE", "Administrator", false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			n, logs := newWindows(t, c.version)
			if c.drivers {
				if err := os.CopyFS(n.path("data/drivers"), os.DirFS(winDrivers)); err != nil {
					t.Fatal(err)
				}
			}
			hardware, disk := n.sataDisk, "disk.img"
			if c.version == win11 {
				hardware, disk = func(t *testing.T) []string { return n.pc11(t, false) }, "pc11.img"
			}
			id, _, _ := strings.Cut(c.version, "/")
			vm, ip := n.clientHW(t, c.uefi, 4096, "e1000e", append([]string{"-cpu", "host", "-smp", "4"}, hardware(t)...)...)
			mac := fmt.Sprintf("52:54:00:99:00:%02x", macs.Load())
			logs.wait(t, "menu", 180*time.Second, fetched(ip, "/client/next", "200")) // earlier, this start would take the wish
			n.api(t, "PUT", "/v1/machines/"+mac, `{"next":"quick-install/`+id+`"}`)
			n.monitor(t, vm, "system_reset")
			t.Cleanup(func() {
				t.Log(logs.tail(40, func(l string) bool {
					return strings.Contains(l, "quick install") || strings.Contains(l, "path=/client/")
				}))
			})
			offer := n.installState(t, vm, mac, "waiting", 6*time.Minute)
			t.Log(n.screendump(t, vm, vm+"-asks"))
			image := regexp.MustCompile(`"id":"(` + c.image + `[^"]*)"`).FindStringSubmatch(offer)
			run := regexp.MustCompile(`"id":"(\w+)"`).FindStringSubmatch(offer)
			password := regexp.MustCompile(randomPassword).FindString(offer)
			if image == nil || run == nil || password == "" {
				t.Fatal("the offer lacks something")
			}
			start := time.Now()
			n.api(t, "PUT", "/install/"+mac, fmt.Sprintf(`{"id":"%s","confirm":true,"image":"%s","disk":"Disk 0","hostname":"winbox","user":"%s","password":"%s","timezone":"Europe/Vienna","keymap":"de"}`, run[1], image[1], c.user, password))
			menus := func() int { return logs.count(fetched(ip, "/client/next", "200")) }
			before := menus()
			for shots := 1; menus() == before; shots++ {
				if time.Since(start) > 45*time.Minute {
					t.Fatalf("not copied: %s", n.screendump(t, vm, vm+"-failed"))
				}
				time.Sleep(20 * time.Second)
				n.screendump(t, vm, fmt.Sprintf("%s-%02d", vm, min(shots, 12)))
				t.Logf("%s %s", time.Since(start).Round(time.Second), regexp.MustCompile(`"state":"\w+","percent":\d+,"text":"[^"]*"`).FindString(n.api(t, "GET", "/install/"+mac, "")))
			}
			t.Logf("files copied after %s", time.Since(start).Round(time.Second))
			n.installState(t, vm, mac, "done", 45*time.Minute)
			t.Logf("installed after %s", time.Since(start).Round(time.Second))
			time.Sleep(time.Minute)
			t.Log(n.screendump(t, vm, vm+"-desktop"))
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
timeout 600 7z x -y -o$o $d Windows/Panther Windows/System32/config Windows/System32/Sysprep Windows/Setup '$WINDOWS.~BT' '$Windows.~BT' >$o.log 2>&1; tail -4 $o.log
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
print(n, 'files looked at')
END
rm -rf $o $o.log
`
