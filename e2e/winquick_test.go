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
			vm, ip := n.windowsSetup(t, logs, c.version, c.uefi, hardware(t)...)
			mac := fmt.Sprintf("52:54:00:99:00:%02x", macs.Load())
			t.Cleanup(func() { t.Log(logs.tail(20, func(l string) bool { return strings.Contains(l, "quick install") })) })
			offer := n.installState(t, vm, mac, "waiting", 2*time.Minute)
			t.Log(offer)
			image := regexp.MustCompile(`"id":"(` + c.image + `[^"]*)"`).FindStringSubmatch(offer)
			id := regexp.MustCompile(`"id":"(\w+)"`).FindStringSubmatch(offer)
			password := regexp.MustCompile(randomPassword).FindString(offer)
			if image == nil || id == nil || password == "" {
				t.Fatal("the offer lacks something")
			}
			start := time.Now()
			n.api(t, "PUT", "/install/"+mac, fmt.Sprintf(`{"id":"%s","confirm":true,"image":"%s","disk":"Disk 0","hostname":"winbox","user":"%s","password":"%s","timezone":"Europe/Vienna","keymap":"de"}`, id[1], image[1], c.user, password))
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
			if strings.Contains(string(out), "FOUND") {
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

// winSecrets looks into the largest partition of the disk $1 for the password $2.
const winSecrets = `
d=$(losetup -rPf --show "$1"); m=$(mktemp -d)
p=$(lsblk -bnro NAME,SIZE "$d" | sed 1d | sort -k2n | tail -1 | cut -d' ' -f1)
mount -t ntfs3 -o ro,force "/dev/$p" "$m" || mount -o ro "/dev/$p" "$m" || echo "no mount"
python3 -I - "$m" "$2" <<'END'
import base64, os, sys
root, pw = sys.argv[1:]
wide = pw.encode('utf-16-le')
hidden = [base64.b64encode((pw + s).encode('utf-16-le'))[:24] for s in ('Password', 'AdministratorPassword')]
needles = [pw.encode(), wide] + hidden + [h.decode().encode('utf-16-le') for h in hidden]
for top in ('Windows/Panther', 'Windows/System32/config', 'Windows/System32/Sysprep', 'Windows/Setup', '$WINDOWS.~BT'):
    for at, _, files in os.walk(os.path.join(root, top)):
        for f in files:
            p = os.path.join(at, f)
            if 'nattend' in f: print(p, os.path.getsize(p))
            try: b = open(p, 'rb').read()
            except OSError as e: print(p, e); continue
            for i, x in enumerate(needles):
                if x in b: print('FOUND', i, p)
END
umount "$m"; losetup -d "$d"; rmdir "$m"
`
