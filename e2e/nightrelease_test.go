//go:build e2e

package e2e

import (
	"os"
	"os/exec"
	"strings"
	"time"
)

// erase lets ShredOS erase the virtual disk with its keys at the machine, and looks at every byte.
func (r *night) erase() {
	if _, ok := r.ready(5 * time.Minute); !ok {
		return
	}
	disk := r.n.path("vm.disk")
	if out, err := exec.Command("sudo", "sh", "-c", `yes full | head -c 64M | cmp - "$1"`, "sh", disk).CombinedOutput(); err != nil {
		r.set("before", "FAIL the disk is not full of our bytes: %s", out)
		return
	}
	r.set("before", "ok, 64 MiB full of our bytes")
	r.n.sendkeys(r.t, r.vm, "spc")
	time.Sleep(2 * time.Second)
	r.n.screendump(r.t, r.vm, "picked")
	r.n.sendkeys(r.t, r.vm, "shift-s")
	for start := time.Now(); time.Since(start) < 8*time.Minute; time.Sleep(5 * time.Second) {
		r.n.screendump(r.t, r.vm, "erasing")
		if out, err := exec.Command("sudo", "sh", "-c", `cmp -n "$(stat -c %s "$1")" "$1" /dev/zero`, "sh", disk).CombinedOutput(); err == nil {
			r.set("erased", "ok, every byte is zero after %s", time.Since(start).Round(time.Second))
			return
		} else {
			r.t.Logf("%s", out)
		}
	}
	r.n.screendump(r.t, r.vm, "failed")
	r.set("erased", "FAIL not every byte is zero")
}

// zfsSystem makes a pool with a small system: a kernel and an initramfs that only says that it runs.
const zfsSystem = `set -ex
zpool create -f -o compatibility=openzfs-2.1-linux -O mountpoint=none -R /mnt night /dev/vda
zfs create -o mountpoint=none night/ROOT
zfs create -o mountpoint=/ -o canmount=noauto night/ROOT/small
zfs mount night/ROOT/small || true
zpool set bootfs=night/ROOT/small night
zfs set org.zfsbootmenu:commandline="console=ttyS0 panic=0" night/ROOT
mkdir -p /mnt/boot /mnt/etc /tmp/i/bin
printf 'NAME=night\nID=night\n' >/mnt/etc/os-release
curl -fsS -o /mnt/boot/vmlinuz-6.0.0-night http://10.99.0.2:7930/files/systemrescue-zfs/sysresccd/boot/x86_64/vmlinuz
cp /bin/bash /tmp/i/bin/bash
for f in $(ldd /bin/bash | grep -o '/[^ ]*'); do mkdir -p /tmp/i$(dirname $f); cp -L $f /tmp/i$f; done
printf '#!/bin/bash\nwhile :; do echo NIGHT-STARTED $((40+2)); read -t 5; done\n' >/tmp/i/init
chmod +x /tmp/i/init
(cd /tmp/i; find . | cpio -o -H newc | gzip) >/mnt/boot/initramfs-6.0.0-night.img
sync; zpool export night
echo POOL-READY
`

// zfs lets SystemRescue make the disk, then ZFSBootMenu has to find the system there and start it.
func (r *night) zfs() {
	if _, ok := r.ready(5 * time.Minute); !ok {
		return
	}
	time.Sleep(5 * time.Second)
	out := r.guest("cat >/tmp/zfs.sh <<'NIGHT'\n" + zfsSystem + "NIGHT\ntimeout 50 bash /tmp/zfs.sh 2>&1")
	r.t.Logf("%s", out)
	if !strings.Contains(out, "\nPOOL-READY") {
		r.set("pool", "FAIL SystemRescue did not make the pool, see the log")
		return
	}
	r.set("pool", "ok")
	r.api(r.t, "PUT", "/v1/machines/"+r.mac, `{"next":"`+choice(get(r.t, "/boot.ipxe"), "zfsbootmenu")+`"}`)
	r.n.monitor(r.t, r.vm, "system_reset")
	for start := time.Now(); time.Since(start) < 5*time.Minute; time.Sleep(3 * time.Second) {
		b, _ := exec.Command("sudo", "cat", r.n.path("serial")).Output()
		if strings.Contains(string(b), "NIGHT-STARTED 42") {
			r.set("system", "ok, ZFSBootMenu started it after %s", time.Since(start).Round(time.Second))
			return
		}
		r.n.screendump(r.t, r.vm, "zfsbootmenu")
	}
	r.n.screendump(r.t, r.vm, "failed")
	b, _ := exec.Command("sudo", "cat", r.n.path("serial")).Output()
	os.WriteFile(folder("serial.txt"), b, 0o644)
	r.set("system", "FAIL ZFSBootMenu did not start the system on the disk")
}
