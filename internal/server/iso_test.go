package server

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

// fakeKernel has the header of a Linux for PCs, for BIOS only.
func fakeKernel(version string) string {
	b := make([]byte, 0x300)
	copy(b[0x202:], "HdrS")
	binary.LittleEndian.PutUint16(b[0x20e:], 0x80)
	copy(b[0x280:], version+" (somebody@somewhere)")
	return string(b)
}

// fakeInitramfs is as those of today: the microcode, then the rest compressed.
func fakeInitramfs(names ...string) string {
	var files []cpioFile
	for i, n := range names {
		files = append(files, cpioFile{n, 0o100644, i + 1, []byte("text")})
	}
	z, _ := zstd.NewWriter(nil)
	return string(cpio(cpioFile{"kernel/x86/microcode/x.bin", 0o100644, 1, []byte("x")})) + strings.Repeat("\x00", 512) + string(z.EncodeAll(cpio(files...), nil))
}

func liveFiles(initramfs string) map[string]string {
	return map[string]string{"live/vmlinuz": fakeKernel("6.12.1"), "live/initrd.img": initramfs, "live/filesystem.squashfs": strings.Repeat("x", 5000)}
}

func TestInitramfs(t *testing.T) {
	plain := string(cpio(cpioFile{"./usr/lib/modules/6.1/modules.builtin", 0o100644, 1, []byte("kernel/drivers/net/virtio_net.ko\n")}, cpioFile{"a/e1000e.ko.xz", 0o100644, 2, nil}))
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	w.Write([]byte(plain))
	w.Close()
	want := []string{"usr/lib/modules/6.1/modules.builtin", "kernel/drivers/net/virtio_net.ko", "a/e1000e.ko.xz"}
	for name, data := range map[string]string{"plain": plain, "gzip": z.String(), "two": plain + "\x00\x00\x00\x00" + z.String()} {
		got, err := initramfsFiles(strings.NewReader(data))
		if name == "two" {
			got = got[len(want):]
		}
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	for _, bad := range []string{"what is this", plain[:200], "070701" + strings.Repeat("f", 200), z.String()[:60]} {
		if _, err := initramfsFiles(strings.NewReader(bad)); err == nil {
			t.Errorf("%.10q: no error", bad)
		}
	}
}

func FuzzInitramfs(f *testing.F) {
	f.Add([]byte(fakeInitramfs("a", "b/modules.builtin")))
	f.Fuzz(func(t *testing.T, b []byte) { initramfsFiles(bytes.NewReader(b)) })
}

var cards = []string{"lib/e1000e.ko", "lib/igc.ko", "lib/r8169.ko.zst"}

// TestISORules has a made-up ISO for each rule.
func TestISORules(t *testing.T) {
	grub := func(args string) string {
		return "menuentry 'A system' {\nlinux /live/vmlinuz " + args + "\ninitrd /live/initrd.img\n}"
	}
	used := map[string]bool{}
	for _, c := range []struct {
		rule, args string
		initramfs  []string
		files      []string
		want       string // the kernel arguments, or the problem
		initrd     string // what is loaded beside the initramfs
	}{
		{"truenas", "boot=live toram=filesystem.squashfs quiet", append(cards, "lib/live/boot/9990-mount-http.sh"), []string{"TrueNAS.update"},
			"fetch={{.URL}}/medium.iso systemd.mount-extra=/run/live/medium:/cdrom:none:bind,ro systemd.mask=mount-cd.service boot=live quiet", ""},
		{"live-boot", "boot=live findiso= a", append(cards, "lib/live/boot/9990-mount-http.sh"), nil, "fetch={{.URL}}/live/filesystem.squashfs boot=live a", ""},
		{"live-boot in RAM", "boot=live live-media=removable a", []string{"lib/live/boot/9990-mount-http.sh"}, nil,
			"live-media=/medium.iso live-media-offset=0 initramfs_options=size=75% boot=live a", "medium.iso /medium.iso"},
		{"archiso", "archisobasedir=arch archisosearchuuid=1 a", append(cards, "hooks/archiso_pxe_http"), []string{"arch/x86_64/airootfs.sfs"},
			"ip=dhcp BOOTIF=01-${netX/mac:hexhyp} archiso_http_srv={{.URL}}/ pxechamp.fetch=arch/x86_64/airootfs.sfs copytoram=n archisobasedir=arch a", "iso-fetch /hooks/archiso_pxe_http"},
		{"miso", "misobasedir=manjaro misolabel=M a", append(cards, "hooks/miso_pxe_http"), []string{"manjaro/x86_64/livefs.sfs", "manjaro/x86_64/rootfs.sfs"},
			"ip=dhcp BOOTIF=01-${netX/mac:hexhyp} miso_http_srv={{.URL}}/ pxechamp.fetch=manjaro/x86_64/livefs.sfs,manjaro/x86_64/rootfs.sfs misobasedir=manjaro a", "iso-fetch /hooks/miso_pxe_http"},
		{"casper", "boot=casper uuid=1 iso-scan/filename= a --", append(cards, "scripts/casper-premount/20iso_scan"), []string{"casper/x"},
			"ip=dhcp fetch={{.URL}}/medium.iso fsck.mode=skip boot=casper a", "casper-fetch /scripts/casper-premount/20iso_scan"},
		{"anaconda", "inst.stage2=hd:LABEL=x rd.live.check a", append(cards, "hooks/parse-anaconda-net.sh"), []string{"images/install.img"}, "ip=dhcp inst.repo={{.URL}}/ a", ""},
		{"agama", "a", append(cards, "hooks/parse-livenet.sh"), []string{"LiveOS/squashfs.img", "install/repodata/x"},
			"root=live:{{.URL}}/LiveOS/squashfs.img ip=dhcp rd.neednet=1 inst.install_url={{.URL}}/install a", ""},
		{"dracut-live", "root=live:CDLABEL=x a", append(cards, "hooks/parse-livenet.sh"), []string{"LiveOS/squashfs.img"}, "root=live:{{.URL}}/LiveOS/squashfs.img ip=dhcp rd.neednet=1 a", ""},
		{"dracut in RAM", "root=live:CDLABEL=x a", nil, []string{"LiveOS/squashfs.img"}, "root=live:/squashfs.img a", "LiveOS/squashfs.img /squashfs.img"},
		{"alpine", "a", []string{"lib/virtio_net.ko"}, []string{".alpine-release", "boot/modloop-lts"},
			"ip=dhcp BOOTIF=01-${netX/mac:hexhyp} modloop={{.URL}}/boot/modloop-lts alpine_repo={{.URL}}/apks a", ""},
		{"proxmox", "ro a", nil, []string{".pve-cd-id.txt"}, "root=/dev/../proxmox.iso ro a", "medium.iso /proxmox.iso"},
		{"coreos", "coreos.liveiso=x a", cards, []string{"images/pxeboot/rootfs.img"}, "coreos.live.rootfs_url={{.URL}}/images/pxeboot/rootfs.img ip=dhcp rd.neednet=1 a", ""},
		{"flatcar", "a", nil, []string{"flatcar/cpio.gz"}, "a", ""},
		{"tinycore", "cde a", nil, []string{"boot/corepure64.gz", "cde/optional/x.tcz", "cde/optional/x.tcz.md5.txt"}, "a", "cde/optional/x.tcz /tmp/builtin/optional/x.tcz mkdir=2"},
		{"tinycore", "a", nil, []string{"boot/core.gz"}, "a", ""},
		{"debian-installer", "a", cards, []string{"install.amd/x"}, "Can't start over the network: this installer needs a disk or a USB stick.", ""},
		{"nixos", "a", cards, []string{"nix-store.squashfs"}, "Can't start over the network: this system needs a disk or a USB stick.", ""},
		{"", "a", cards, nil, "Can't start over the network: PXEChamp does not know how this system loads itself over the network.", ""},
		{"", "archisobasedir=arch", []string{"hooks/archiso_pxe_http"}, []string{"arch/x86_64/airootfs.sfs"}, "Can't start over the network: it has no network drivers.", ""},
		{"", "archisobasedir=arch", cards, []string{"arch/x86_64/airootfs.sfs"}, "Can't start over the network: its start system (initramfs) can't load anything over the network.", ""},
		{"", "archisobasedir=arch || shell", append(cards, "hooks/archiso_pxe_http"), []string{"arch/x86_64/airootfs.sfs"},
			"Can't start over the network: the kernel arguments hold ||, &&, ;, # or {{, which would break the boot menu.", ""},
		{"", "archisobasedir=arch '${x}'", append(cards, "hooks/archiso_pxe_http"), []string{"arch/x86_64/airootfs.sfs"},
			"Can't start over the network: the kernel arguments in its boot menu hold a variable.", ""},
	} {
		files := liveFiles(fakeInitramfs(c.initramfs...))
		files["boot/grub/grub.cfg"] = grub(c.args)
		for _, f := range c.files {
			files[f] = "text"
		}
		info := isoInfo{}
		info.inspect(isoOf(files), "x.iso", 1<<30)
		used[c.rule] = true
		if info.Boot == nil {
			if info.Problem != c.want {
				t.Errorf("%s %s: %s", c.rule, c.args, info.Problem)
			}
			continue
		}
		initrd := ""
		if len(info.Boot.Initrd) > 1 {
			initrd = info.Boot.Initrd[1].File + " " + info.Boot.Initrd[1].As
		}
		if info.Rule != c.rule || info.Boot.Cmdline != c.want || initrd != c.initrd || !slices.Equal(info.Arch, []string{"bios"}) || info.RAM < 2 {
			t.Errorf("%s: %+v\n%q %q", c.rule, info, info.Boot.Cmdline, initrd)
		}
		if only := len(info.Warnings) > 0; only != slices.Contains([]string{"alpine", "coreos"}, c.rule) {
			t.Errorf("%s: warnings %q", c.rule, info.Warnings)
		}
		checkScript(t, info)
	}
	for _, r := range isoRules {
		if !used[r.name] {
			t.Errorf("no test for the rule %s", r.name)
		}
	}
}

func TestISONames(t *testing.T) {
	for _, c := range []struct{ file, info, name, same string }{
		{"ubuntu-26.04.1-desktop-amd64.iso", "Ubuntu 26.04.1 LTS \"Resolute Raccoon\" - Release amd64 (20260826)", "Ubuntu 26.04.1 LTS", "ubuntu-desktop"},
		{"debian-live-13.8.0-amd64-xfce.iso", "Official Debian GNU/Linux Live 13.8.0 xfce 2026-11-21T09:15:44Z", "Debian Live 13.8.0 xfce", "debian-trixie"},
		{"archlinux-2026.12.01-x86_64.iso", "", "Arch Linux 2026.12.01", "archlinux"},
		{"void-live-x86_64-20250202-xfce.iso", "", "Void Linux 20250202", "void"},
		{"solus-live-x86_64-20250202-xfce.iso", "", "solus live 20250202 xfce", ""},
		{"a || shell ${x}.iso", "", "a shell x", ""},
		{"ü.iso", "Bad || name 1.0", "Bad name 1.0", ""},
		{"ü.iso", "", "ISO", ""},
		{"memtest_64.iso", "", "Memtest86+", "memtest"},
		{"Fedora-Workstation-Live-45-1.4.x86_64.iso", "", "Fedora 45", "fedora"},
	} {
		files := map[string]string{"x": ""}
		if c.info != "" {
			files[".disk/info"] = c.info
		}
		if name, same := isoTitle(isoOf(files), c.file, nil); name != c.name || same != c.same {
			t.Errorf("%s: %q %q", c.file, name, same)
		}
	}
	entries, err := loadEntries("")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range isoSystems {
		if s.id != "" && !slices.ContainsFunc(entries, func(e *Entry) bool { return e.ID == s.id }) {
			t.Errorf("no entry %s", s.id)
		}
	}
}

// TestRealISORules looks into real ISOs. It is there to be read, with -v.
func TestRealISORules(t *testing.T) {
	for _, name := range realISOs(t) {
		f, err := os.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		i := inspectISO(f, filepath.Base(name))
		f.Close()
		t.Logf("%s: %q same=%s rule=%s shim=%s %.1fs\n   %s %q", filepath.Base(name), i.Name, i.Same, i.Rule, i.Shim, time.Since(start).Seconds(), i.verdict(), i.Warnings)
		if i.CD != nil {
			t.Logf("      %+v", *i.CD)
		}
		if i.Boot != nil {
			t.Logf("      %s %v\n      %s", i.Boot.Kernel, i.Boot.Initrd, i.Boot.Cmdline)
			checkScript(t, i)
		}
	}
}

// TestISOForARM: Gentoo packs its kernel, Fedora Workstation has a boot file for PCs beside it.
func TestISOForARM(t *testing.T) {
	kernel := make([]byte, 0x300)
	copy(kernel, "MZ")
	copy(kernel[56:], "ARMd\x40\x00\x00\x00")
	packed := &bytes.Buffer{}
	w := gzip.NewWriter(packed)
	w.Write(kernel)
	w.Close()
	pe := bytes.Clone(kernel)
	pe[0x3c] = 0x40
	copy(pe[0x40:], "PE\x00\x00\x64\xaa")
	for name, kernel := range map[string]string{"plain": string(pe), "packed": packed.String() + strings.Repeat("\x00", 0x300)} {
		files := liveFiles("")
		files["live/vmlinuz"] = kernel
		files["boot/grub/grub.cfg"] = "menuentry 'A system' {\nlinux /live/vmlinuz boot=live\ninitrd /live/initrd.img\n}"
		info := isoInfo{}
		if info.inspect(isoOf(files), "x.iso", 1<<30); info.Problem != noARM || !info.known || info.starts() {
			t.Errorf("%s: %+v", name, info)
		}
		// one ISO for both, ARM first in its menu: the system for PCs starts, under its name
		files["live/pc"] = liveFiles("")["live/vmlinuz"]
		files["boot/grub/grub.cfg"] += "\nmenuentry 'PC system' {\nlinux /live/pc boot=live\ninitrd /live/initrd.img\n}"
		both, alone := isoInfo{}, isoInfo{}
		both.inspect(isoOf(files), "x.iso", 1<<30)
		files["boot/grub/grub.cfg"] = "menuentry 'PC system' {\nlinux /live/pc boot=live\ninitrd /live/initrd.img\n}"
		alone.inspect(isoOf(files), "x.iso", 1<<30)
		if both.Problem != "" || !both.starts() || both.Name != alone.Name || both.Rule != alone.Rule {
			t.Errorf("%s, for both: %+v, alone %+v", name, both, alone)
		}
	}
}
