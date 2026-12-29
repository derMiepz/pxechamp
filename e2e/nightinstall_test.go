//go:build e2e

package e2e

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// answers is how an installer runs by itself: its answer file at answersURL, or a script for the shell of
// the live system. Each ends with a restart into a system that has /etc/night and takes our key as root.
type answers struct{ args, file, script string }

const (
	answersURL = "http://10.99.0.2:7930/files/night/answers"
	proxyURL   = "http://10.99.0.1:3128"
	nightPass  = "night-night-42"
	debianArgs = "auto=true priority=critical hostname=night domain=test netcfg/no_default_route=true netcfg/get_nameservers=10.99.0.1 url="
	// for the installers that run commands in the new system; %s is the key
	letIn = "mkdir -p /root/.ssh; echo '%s' >/root/.ssh/authorized_keys; chmod 700 /root/.ssh; chmod 600 /root/.ssh/authorized_keys; touch /etc/night"
)

func answersFor(image, key string) (a answers, ok bool) {
	in := fmt.Sprintf(letIn, key)
	family, version, _ := strings.Cut(image, "-")
	switch family {
	case "fedora", "almalinux", "rockylinux":
		return answers{args: "inst.ks=" + answersURL, file: kickstart(image, in)}, true
	case "debian":
		return answers{args: debianArgs + answersURL, file: preseed(in)}, true
	case "kali": // as Debian, from its own mirrors. SSH is off there at first
		file := regexp.MustCompile(`(?m)^d-i mirror/(country|http/hostname|http/directory) .*\n`).ReplaceAllString(preseed(in+"; systemctl enable ssh"), "")
		return answers{args: debianArgs + answersURL, file: strings.Replace(file, "multiselect standard, ssh-server", "multiselect\nd-i pkgsel/include string openssh-server\nd-i passwd/root-login boolean true", 1)}, true
	case "ubuntu":
		return answers{args: "autoinstall cloud-config-url=" + answersURL, file: autoinstall(key)}, true
	case "opensuse":
		if version == "leap" {
			return answers{args: "inst.auto=" + answersURL + " proxy=" + proxyURL, file: agama(key)}, true
		}
		return answers{args: "autoyast=" + answersURL + " proxy=" + proxyURL, file: autoyast(in)}, true
	case "archlinux":
		return answers{script: archScript(in)}, true
	}
	return a, false
}

func kickstart(image, in string) string {
	const proxy = " --proxy=" + proxyURL + "\n"
	family, version, _ := strings.Cut(image, "-")
	base := map[string]string{"almalinux": "https://repo.almalinux.org/almalinux/", "rockylinux": "https://dl.rockylinux.org/pub/rocky/"}[family] + version
	source := "url --url=" + base + "/BaseOS/x86_64/os/" + proxy + "repo --name=AppStream --baseurl=" + base + "/AppStream/x86_64/os/" + proxy
	if family == "fedora" {
		release, _ := os.Readlink(cacheDir + "/entries/fedora/current")
		release = "releases/" + release
		if version == "rawhide" {
			release = "development/rawhide"
		}
		source = "url --url=https://download.fedoraproject.org/pub/fedora/linux/" + release + "/Everything/x86_64/os/" + proxy
	}
	return "graphical\nreboot\nlang en_US.UTF-8\nkeyboard us\ntimezone Europe/Berlin --utc\nnetwork --bootproto=dhcp --hostname=night\n" + source +
		"rootpw --plaintext " + nightPass + "\nfirewall --enabled --ssh\nservices --enabled=sshd\nfirstboot --disable\n" +
		"zerombr\nclearpart --all --initlabel\nautopart --type=plain\nbootloader\n%packages\n@core\nopenssh-server\n%end\n%post\n" + in + "\nrestorecon -R /root/.ssh\n%end\n"
}

func preseed(in string) string {
	return `d-i debian-installer/locale string en_US.UTF-8
d-i keyboard-configuration/xkb-keymap select us
d-i mirror/country string manual
d-i mirror/http/hostname string deb.debian.org
d-i mirror/http/directory string /debian
d-i mirror/http/proxy string ` + proxyURL + `
d-i passwd/make-user boolean false
d-i passwd/root-password password ` + nightPass + `
d-i passwd/root-password-again password ` + nightPass + `
d-i clock-setup/utc boolean true
d-i clock-setup/ntp boolean false
d-i time/zone string Europe/Berlin
d-i partman-auto/disk string /dev/vda
d-i partman-auto/method string regular
d-i partman-auto/choose_recipe select atomic
d-i partman-partitioning/confirm_write_new_label boolean true
d-i partman/choose_partition select finish
d-i partman/confirm boolean true
d-i partman/confirm_nooverwrite boolean true
tasksel tasksel/first multiselect standard, ssh-server
d-i pkgsel/upgrade select none
popularity-contest popularity-contest/participate boolean false
d-i grub-installer/only_debian boolean true
d-i grub-installer/bootdev string /dev/vda
d-i preseed/late_command string in-target sh -c "` + in + `"
d-i finish-install/reboot_in_progress note
`
}

func autoinstall(key string) string {
	hash, _ := exec.Command("openssl", "passwd", "-6", nightPass).Output()
	return `#cloud-config
autoinstall:
  version: 1
  identity: {hostname: night, username: night, password: "` + strings.TrimSpace(string(hash)) + `"}
  ssh: {install-server: true}
  proxy: ` + proxyURL + `
  refresh-installer: {update: false}
  updates: security
  storage: {layout: {name: direct}}
  late-commands:
    - mkdir -p /target/root/.ssh
    - echo '` + key + `' >/target/root/.ssh/authorized_keys
    - chmod 700 /target/root/.ssh
    - touch /target/etc/night
  shutdown: reboot
`
}

func autoyast(in string) string {
	return `<?xml version="1.0"?>
<!DOCTYPE profile>
<profile xmlns="http://www.suse.com/1.0/yast2ns" xmlns:config="http://www.suse.com/1.0/configns">
<general><mode><confirm config:type="boolean">false</confirm></mode></general>
<networking><keep_install_network config:type="boolean">true</keep_install_network></networking>
<partitioning config:type="list"><drive><device>/dev/vda</device><initialize config:type="boolean">true</initialize><use>all</use></drive></partitioning>
<firewall><enable_firewall config:type="boolean">false</enable_firewall></firewall>
<services-manager><services><enable config:type="list"><service>sshd</service></enable></services></services-manager>
<software><products config:type="list"><product>openSUSE</product></products><patterns config:type="list"><pattern>base</pattern></patterns><packages config:type="list"><package>openssh</package></packages></software>
<users config:type="list"><user><username>root</username><user_password>` + nightPass + `</user_password><encrypted config:type="boolean">false</encrypted></user></users>
<scripts><chroot-scripts config:type="list"><script><chrooted config:type="boolean">true</chrooted><source><![CDATA[
` + in + `
]]></source></script></chroot-scripts></scripts>
</profile>
`
}

func agama(key string) string {
	return fmt.Sprintf(`{"product":{"id":"openSUSE_Leap"},"root":{"password":%q,"hashedPassword":false,"sshPublicKey":%q},
"software":{"packages":["openssh-server"]},
"scripts":{"post":[{"name":"night","chroot":true,"content":"#!/bin/sh\nsystemctl enable sshd\ntouch /etc/night\n"}],
"init":[{"name":"open","content":"#!/bin/sh\nfirewall-cmd --permanent --add-service=ssh\nfirewall-cmd --reload\n"}]}}
`, nightPass, key)
}

func archScript(in string) string {
	return `set -ex
export http_proxy=` + proxyURL + ` https_proxy=` + proxyURL + `
sfdisk /dev/vda <<E
label: gpt
size=1M, type=21686148-6449-6E6F-744E-656564454649
size=512M, type=U
type=L
E
udevadm settle
mkfs.fat -F32 /dev/vda2; mkfs.ext4 -qF /dev/vda3
mount /dev/vda3 /mnt; mount --mkdir /dev/vda2 /mnt/boot/efi
echo 'Server = https://geo.mirror.pkgbuild.com/$repo/os/$arch' >/etc/pacman.d/mirrorlist
pacman-key --init; pacman-key --populate # pacman-init waits for a time server
pacstrap -K /mnt base linux grub efibootmgr openssh
genfstab -U /mnt >>/mnt/etc/fstab
printf '[Match]\nName=en* eth*\n[Network]\nDHCP=yes\n' >/mnt/etc/systemd/network/lan.network
arch-chroot /mnt sh -ec "systemctl enable systemd-networkd sshd
if [ -d /sys/firmware/efi ]; then grub-install --target=x86_64-efi --efi-directory=/boot/efi; else grub-install /dev/vda; fi
grub-mkconfig -o /boot/grub/grub.cfg"
cat >/mnt/root/in.sh <<'E'
` + in + `
E
arch-chroot /mnt sh /root/in.sh
umount -R /mnt; systemctl reboot
`
}

// ours is what only a network boot has: none of it may be in an installed system.
var ours = regexp.MustCompile(`(?i)pxechamp|10\.99\.0\.|inst\.|nomodeset|rootfstype=ramfs|fetch=|root=live|FILES\n/`)

// install runs a whole installation: it ends, the system starts twice from the disk, and nothing of the
// network boot is left in it.
func (r *night) install(a answers) {
	stop := r.viewer()
	defer stop()
	start := time.Now()
	if !r.started() {
		return
	}
	if a.script != "" {
		if _, ok := r.ready(8 * time.Minute); !ok {
			return
		}
		r.guest("cat >/tmp/night.sh <<'NIGHT'\n" + a.script + "\nNIGHT\nsetsid sh -c 'sh /tmp/night.sh || echo SCRIPT-FAILED' >/tmp/night.log 2>&1 </dev/null &")
	}
	in := func(limit time.Duration) string {
		script, still, seen := "", time.Now(), []byte(nil)
		for wait := time.Now(); time.Since(wait) < limit; time.Sleep(10 * time.Second) {
			if a.script != "" {
				if s := r.guest("tail -n 25 /tmp/night.log"); s != "" && s != script {
					script = s
					r.t.Logf("script: %s", s)
				}
				if strings.Contains(script, "\nSCRIPT-FAILED") {
					break
				}
			}
			if s := r.installed("[ -e /etc/night ] && cat /proc/sys/kernel/random/boot_id"); s != "" {
				return strings.TrimSpace(s)
			}
			now, _ := os.ReadFile(r.n.screendump(r.t, r.vm, "installing"))
			if !bytes.Equal(now, seen) {
				seen, still = now, time.Now()
			} else if a.script == "" && time.Since(still) > 20*time.Minute { // it asks something, or hangs
				r.set("screen", "FAIL it stands still for 20 minutes, see failed.png")
				break
			}
		}
		r.n.screendump(r.t, r.vm, "failed")
		r.t.Logf("journal of the installer: %s", r.guest("if [ -f /var/log/syslog ]; then tail -n 80 /var/log/syslog; else journalctl -b --no-pager | grep -v audit | tail -n 150; fi"))
		r.t.Logf("screen: %s\nend of the script: %s", r.screen(), script)
		return ""
	}
	first := in(time.Duration(r.c.Limit)*time.Second - time.Since(start) - 8*time.Minute)
	if first == "" {
		r.set("installed", "FAIL no login in the new system, see failed.png")
		return
	}
	r.set("installed", "ok, after %s", time.Since(start).Round(time.Second))
	// without the recovery entry of GRUB: Ubuntu has nomodeset there by itself
	found := r.installed("cat /proc/cmdline; cat /etc/kernel/cmdline /etc/default/grub 2>/dev/null; cat /etc/default/grub.d/* 2>/dev/null; grep -h ^options /boot/loader/entries/*.conf 2>/dev/null; " +
		"grep -hE '^\\s*linux' /boot/grub*/grub.cfg 2>/dev/null | grep -v recovery; echo; echo FILES; ls -d /pxe* 2>/dev/null; grep -rIl pxechamp /etc /boot /usr/lib/dracut /usr/lib/systemd 2>/dev/null; true")
	os.WriteFile(folder("installed.txt"), []byte(found), 0o644)
	// Agama and YaST may keep the proxy, an argument of this test
	if m := ours.FindString(strings.ReplaceAll(found, "proxy="+proxyURL, "")); m != "" {
		r.set("traces", "FAIL %q in the installed system, see installed.txt", m)
	} else {
		line, _, _ := strings.Cut(found, "\n")
		r.set("traces", "ok, nothing of us. Its kernel line: %s", line)
	}
	r.n.screendump(r.t, r.vm, "first-start")
	r.installed("systemctl reboot; true")
	time.Sleep(20 * time.Second)
	if second := in(5 * time.Minute); second == "" || second == first {
		r.set("second start", "FAIL no login, see failed.png")
		return
	}
	r.set("second start", "ok")
	r.n.screendump(r.t, r.vm, "second-start")
}

// putAnswers writes the answer file to where the server serves it.
func (r *night) putAnswers(data string, a answers) {
	plugin(r.t, data, "night", "script: imgfetch {{.URL}}/answers\n", map[string]string{"answers": a.file})
}
