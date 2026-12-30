//go:build e2e

package e2e

import (
	"archive/zip"
	"cmp"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The tests do not download Windows: they skip without a version of the entry in winDir, as
// "pxechamp update --data DIR ENTRY" makes it in DIR/entries/ENTRY.
const (
	winDir     = "/var/tmp/pxechamp-win/entries"
	server2025 = "windows-server-2025/26100.32230"
	server2022 = "windows-server-2022/20348.587"
	server2019 = "windows-server-2019/17763.3650"
	win11      = "windows-11-pro/26300.10251"
	win10      = "windows-10-pro/19045.3803"
)

// TestWindows boots the setup of Windows Server 2025 up to the list of images, on the UEFI
// client as its next boot. The last screens are in e2e/out.
func TestWindows(t *testing.T) {
	n, logs := newWindows(t, server2025)
	t.Run("clients", func(t *testing.T) {
		for _, arch := range []string{"bios", "uefi"} {
			t.Run(arch, func(t *testing.T) {
				t.Parallel()
				vm, _ := n.windowsSetup(t, logs, server2025, arch == "uefi")
				n.toImages(t, vm)
				if out := n.api(t, "GET", "/v1/machines", ""); !strings.Contains(out, `"last":{"label":"Windows Server 2025 26100.32230 · Setup"`) || !strings.Contains(out, `"result":"loaded"`) {
					t.Errorf("clients: %s", out)
				}
			})
		}
	})
	n.watch()
}

// TestWindows10 does so with Windows 10 Pro.
func TestWindows10(t *testing.T) {
	n, logs := newWindows(t, win10)
	os.CopyFS(n.path("data/drivers"), os.DirFS(winDrivers)) // its setup knows no /InstallDrivers
	for _, arch := range []string{"bios", "uefi"} {
		t.Run(arch, func(t *testing.T) {
			vm, _ := n.windowsSetup(t, logs, win10, arch == "uefi")
			n.toImagesOld(t, vm, "alt-i") // "I don't have a product key"
		})
	}
}

// TestWindowsOldServers does so with Windows Server 2022 and 2019.
func TestWindowsOldServers(t *testing.T) {
	for name, version := range map[string]string{"2022": server2022, "2019": server2019} { // short: the path of a socket has at most 107 characters
		for _, arch := range []string{"bios", "uefi"} {
			t.Run(name+"-"+arch, func(t *testing.T) {
				n, logs := newWindows(t, version)
				vm, _ := n.windowsSetup(t, logs, version, arch == "uefi")
				n.toImagesOld(t, vm)
			})
		}
	}
}

// toImagesOld clicks through the setup from before Windows 11 24H2; keys answer what it asks in between.
func (n *testnet) toImagesOld(t *testing.T, vm string, keys ...string) {
	n.sendkeys(t, vm, "alt-n")
	time.Sleep(5 * time.Second)
	n.sendkeys(t, vm, "alt-i")
	n.waitScreen(t, vm, 180*time.Second, whiteShown)
	if len(keys) > 0 {
		time.Sleep(5 * time.Second)
		t.Log(n.screendump(t, vm, vm+"-3-question"))
		n.sendkeys(t, vm, keys...)
		n.waitScreen(t, vm, 60*time.Second, oldListShown)
	}
	t.Log(n.screendump(t, vm, vm+"-4-images"))
}

// TestWindowsISO does so with ISOs in the folder PXECHAMP_ISOS, their names win*.iso, as somebody drops them in.
//
//	PXECHAMP_ISOS=/var/tmp/pxechamp-isos go test -tags e2e -run 'TestWindowsISO/win10/bios' ./e2e
func TestWindowsISO(t *testing.T) {
	isos, _ := filepath.Glob(filepath.Join(os.Getenv("PXECHAMP_ISOS"), "win*.iso"))
	if os.Getenv("PXECHAMP_ISOS") == "" || len(isos) == 0 {
		t.Skip("no ISOs: set PXECHAMP_ISOS to their folder")
	}
	for _, iso := range isos {
		t.Run(strings.TrimSuffix(filepath.Base(iso), ".iso"), func(t *testing.T) {
			n, logs, id, says := newWindowsISO(t, iso)
			for _, arch := range []string{"bios", "uefi"} {
				if !strings.Contains(says, strings.ToUpper(arch)) {
					continue
				}
				t.Run(arch, func(t *testing.T) {
					var pc, keys []string
					if strings.Contains(says, "TPM") {
						pc, keys = n.pc11(t, false), []string{"tab", "ret"} // "I don't have a product key"
					}
					vm, _ := n.windowsSetup(t, logs, id, arch == "uefi", pc...)
					if strings.Contains(says, "Windows 11") || strings.Contains(says, "2025") {
						n.toImages(t, vm, keys...)
						return
					}
					n.toImagesOld(t, vm)
				})
			}
		})
	}
}

// TestWindows10Install installs Windows 10 Pro until the questions of the first run, with a disk and a network card of VirtIO.
func TestWindows10Install(t *testing.T) {
	t.Setenv("TMPDIR", "/var/tmp")
	n, logs := newWindows(t, win10)
	vm, ip := n.windowsSetup(t, logs, win10, true, n.virtio(t, n.sataDisk(t), virtioSCSI)...)
	n.toImagesOld(t, vm)                                              // with the answer file for the drivers nobody asks for a key, or whether it is an upgrade
	n.click(t, vm, "5-picked", slices.Repeat([]string{"down"}, 5)...) // Pro
	n.click(t, vm, "6-license", "alt-n")
	n.click(t, vm, "7-disk", "alt-a", "alt-n")
	n.copied(t, logs, vm, ip, "alt-n")
}

// TestWindowsISOInstall installs a Windows Server before 2025, win2019.iso in PXECHAMP_ISOS, until it wants a
// password for the administrator.
func TestWindowsISOInstall(t *testing.T) {
	n, logs, vm, ip := newWindows2019(t)
	n.installOld(t, logs, vm, ip, 2) // Standard with a desktop
}

// TestWindowsISOReplaced puts win2022.iso in the place of win2019.iso while a machine copies its files: the setup
// stops with an error and never goes on with files of the other one.
func TestWindowsISOReplaced(t *testing.T) {
	other := filepath.Join(os.Getenv("PXECHAMP_ISOS"), "win2022.iso")
	if _, err := os.Stat(other); err != nil {
		t.Skip(err)
	}
	n, logs, vm, ip := newWindows2019(t)
	n.toDiskOld(t, vm, 2)
	menus := func() int { return logs.count(fetched(ip, "/client/next", "200")) }
	before := menus()
	n.sendkeys(t, vm, "alt-n")
	time.Sleep(time.Minute)
	t.Log(n.screendump(t, vm, vm+"-9-copies"))
	os.Symlink(other, n.path("new.iso"))
	if err := os.Rename(n.path("new.iso"), n.path("data/custom/isos/win2019.iso")); err != nil {
		t.Fatal(err)
	}
	logs.wait(t, "the other ISO", time.Minute, func(l string) bool { return strings.Contains(l, `name="Windows Server 2022"`) })
	time.Sleep(2 * time.Minute)
	window := func(name string) image.Image { // without the bar below, which gleams
		img, err := readPNG(n.screendump(t, vm, vm+name))
		if err != nil {
			t.Fatal(err)
		}
		return img.(interface {
			SubImage(image.Rectangle) image.Image
		}).SubImage(image.Rect(0, 0, img.Bounds().Dx(), img.Bounds().Dy()*7/8))
	}
	first := window("-10-stopped")
	time.Sleep(time.Minute)
	if differ(first, window("-10-stopped")) || menus() != before {
		t.Error("the setup went on")
	}
}

// newWindows2019 starts the setup of win2019.iso on a machine with an empty disk, up to its list of images.
func newWindows2019(t *testing.T) (n *testnet, logs *logLines, vm, ip string) {
	iso := filepath.Join(os.Getenv("PXECHAMP_ISOS"), "win2019.iso")
	if _, err := os.Stat(iso); err != nil || os.Getenv("PXECHAMP_ISOS") == "" {
		t.Skip("no win2019.iso: set PXECHAMP_ISOS to its folder")
	}
	t.Setenv("TMPDIR", "/var/tmp")
	n, logs, id, _ := newWindowsISO(t, iso)
	vm, ip = n.windowsSetup(t, logs, id, true, n.sataDisk(t)...)
	n.toImagesOld(t, vm)
	return n, logs, vm, ip
}

// installOld is install for a setup from before Windows 11 24H2.
func (n *testnet) installOld(t *testing.T, logs *logLines, vm, ip string, line int) {
	n.toDiskOld(t, vm, line)
	n.copied(t, logs, vm, ip, "alt-n")
}

// toDiskOld picks the image in the given line of its list, which starts on line 1, and goes on to the disk.
func (n *testnet) toDiskOld(t *testing.T, vm string, line int) {
	n.click(t, vm, "5-picked", slices.Repeat([]string{"down"}, line-1)...)
	n.click(t, vm, "6-license", "alt-n")
	n.click(t, vm, "7-type", "alt-a", "alt-n")
	n.click(t, vm, "8-disk", "alt-c")
}

// newWindowsISO starts pxechamp with an ISO of Windows, and returns its id and what PXEChamp says about it.
func newWindowsISO(t *testing.T, iso string) (n *testnet, logs *logLines, id, says string) {
	if _, err := os.Stat(iso); err != nil {
		t.Skip(err)
	}
	n = newTestnet(t)
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", n.path("data")).Run() })
	if err := os.MkdirAll(n.path("data/custom/isos"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.Symlink(iso, n.path("data/custom/isos/"+filepath.Base(iso)))
	bin := build(t, n.dir)
	n.setPassword(t, bin, n.path("data"))
	logs = n.server(bin, n.path("data"))
	logs.wait(t, "the share", 5*time.Minute, func(l string) bool { return strings.Contains(l, "listen=10.99.0.2:445") })
	says = logs.tail(1, func(l string) bool { return strings.Contains(l, "msg=iso ") })
	t.Log(says)
	n.api(t, "POST", "/login", `{"password":"password1"}`)
	items := menuItems(get(t, "/boot.ipxe"), "efi")
	at := slices.IndexFunc(items, func(i string) bool { return strings.HasPrefix(i, "iso-") })
	if at < 0 {
		t.Fatalf("not in the menu: %v", items)
	}
	return n, logs, items[at], says
}

// sataDisk returns the QEMU arguments of an empty disk of 64 GiB.
func (n *testnet) sataDisk(t *testing.T) []string {
	disk := n.path("disk.img")
	os.WriteFile(disk, nil, 0o644)
	if err := os.Truncate(disk, 64<<30); err != nil { // sparse
		t.Fatal(err)
	}
	return []string{"-machine", "q35", "-drive", "if=none,id=d0,format=raw,discard=unmap,file=" + disk, "-device", "ide-hd,drive=d0,bus=ide.0,bootindex=2"}
}

// The disks of VirtIO that Proxmox offers.
const (
	virtioSCSI = "virtio-scsi-pci -device scsi-hd,drive=d0,bootindex=2"
	virtioBlk  = "virtio-blk-pci,drive=d0,bootindex=2"
)

// virtio puts another disk in the place of the last QEMU argument, gives the next VM a VirtIO network card, and PXEChamp
// the drivers of the catalog.
func (n *testnet) virtio(t *testing.T, args []string, disk string) []string {
	if err := os.CopyFS(n.path("data/drivers"), os.DirFS(winCatalog)); err != nil {
		t.Fatal(err)
	}
	n.windowsNIC = "virtio-net-pci"
	return append(args[:len(args)-1], strings.Fields(disk)...)
}

// pveDir has three files of Proxmox VE 9, from the packages pve-edk2-firmware-ovmf and qemu-server of download.proxmox.com:
// OVMF_CODE_4M.secboot.fd, OVMF_VARS_4M.ms.fd and pve-q35-4.0.cfg.
const pveDir = "/var/tmp/pxechamp-pve"

// proxmox returns the QEMU arguments of the machine that the wizard of Proxmox VE 9 makes for a Windows, as `qm showcmd` has
// them, with disk and network card on VirtIO: for Windows 11 and Server 2025 q35, UEFI with Secure Boot on and a TPM 2.0,
// for older ones i440FX and BIOS. The disk is disk.img. PXEChamp gets the drivers of the catalog.
// untouched: disk and network card as the wizard has them, IDE and Intel E1000.
func (n *testnet) proxmox(t *testing.T, uefi, untouched bool) []string {
	disk := n.path("disk.img")
	n.virtio(t, n.sataDisk(t), virtioSCSI)
	n.windowsNIC = "virtio-net-pci,bus=pci.0,addr=0x12,rx_queue_size=1024,tx_queue_size=256,host_mtu=1500,host_tunnel=off"
	args := []string{"-cpu", "qemu64,+aes,+popcnt,+pni,+sse4.1,+sse4.2,+ssse3,enforce,hv_ipi,hv_relaxed,hv_reset,hv_runtime,hv_spinlocks=0x1fff,hv_stimer,hv_synic,hv_time,hv_vapic,hv_vpindex,+kvm_pv_eoi,+kvm_pv_unhalt",
		"-smp", "4,sockets=1,cores=4,maxcpus=4", "-rtc", "driftfix=slew,base=localtime", "-global", "kvm-pit.lost_tick_policy=discard",
		"-boot", "menu=on,strict=on,reboot-timeout=1000"}
	if uefi {
		vars, err := os.ReadFile(filepath.Join(pveDir, "OVMF_VARS_4M.ms.fd"))
		if err != nil {
			t.Skip(err)
		}
		if err := os.WriteFile(n.path("pve.vars"), vars, 0o644); err != nil {
			t.Fatal(err)
		}
		args = append(append(args, n.tpm(t)[:4]...), "-device", "tpm-tis,tpmdev=tpm0", "-machine", "q35,hpet=off", "-readconfig", filepath.Join(pveDir, "pve-q35-4.0.cfg"),
			"-global", "ICH9-LPC.disable_s3=1", "-global", "ICH9-LPC.disable_s4=1", "-device", "usb-tablet,bus=ehci.0,port=1",
			"-drive", "if=pflash,unit=0,format=raw,readonly=on,file="+filepath.Join(pveDir, "OVMF_CODE_4M.secboot.fd"),
			"-drive", "if=pflash,unit=1,format=raw,file="+n.path("pve.vars"))
	} else {
		args = append(args, "-machine", "pc,hpet=off", "-global", "PIIX4_PM.disable_s3=1", "-global", "PIIX4_PM.disable_s4=1",
			"-device", "pci-bridge,id=pci.3,chassis_nr=3,bus=pci.0,addr=0x5", "-device", "piix3-usb-uhci,id=uhci,bus=pci.0,addr=0x1.0x2", "-device", "usb-tablet,bus=uhci.0,port=1")
	}
	args = append(args, "-device", "vmgenid,guid=auto", "-device", "virtio-balloon-pci,bus=pci.0,addr=0x3,free-page-reporting=on",
		"-drive", "if=none,id=d0,format=raw,cache=none,aio=io_uring,discard=unmap,file="+disk)
	if untouched {
		n.windowsNIC = "e1000,bus=pci.0,addr=0x12"
		return append(args, "-device", "ide-hd,bus=ide.0,unit=0,drive=d0,bootindex=2")
	}
	return append(args, "-object", "iothread,id=io0", "-device", "virtio-scsi-pci,id=virtioscsi0,bus=pci.3,addr=0x1,iothread=io0",
		"-device", "scsi-hd,bus=virtioscsi0.0,channel=0,scsi-id=0,lun=0,drive=d0,bootindex=2,write-cache=on")
}

// TestWindowsProxmox reaches the editions of Windows 11 on a machine that somebody has clicked together in Proxmox without a
// change, but for the VirtIO RNG that the firmware needs for the network.
func TestWindowsProxmox(t *testing.T) {
	n, logs := newWindows(t, win11)
	vm, _ := n.windowsSetup(t, logs, win11, true, n.proxmox(t, true, true)...)
	n.toImages(t, vm, "tab", "ret") // "I don't have a product key"
	n.watch()
}

// TestWindows11 is the same for Windows 11 Pro, on a PC that meets its requirements.
func TestWindows11(t *testing.T) {
	n, logs := newWindows(t, win11)
	vm, _ := n.windowsSetup(t, logs, win11, true, n.pc11(t, false)...)
	n.toImages(t, vm, "tab", "ret") // "I don't have a product key"
	n.watch()
}

// winDrivers has a folder with the VirtIO drivers of network card and disk for Windows 11, from virtio-win.iso.
const winDrivers = "/var/tmp/pxechamp-drivers"

// winCatalog has what PXEChamp downloads from the Microsoft Update Catalog with a Windows.
const winCatalog = winDir + "/../drivers"

// TestWindowsDrivers is TestWindows11 with a card that Windows has no driver for, but the page for drivers.
func TestWindowsDrivers(t *testing.T) {
	if _, err := os.Stat(winDrivers); err != nil {
		t.Skip(err)
	}
	n, logs := newWindows(t, win11)
	// as somebody drops it on the page
	f, err := os.Create(n.path("net card.zip"))
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	if err := errors.Join(z.AddFS(os.DirFS(winDrivers)), z.Close(), f.Close()); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("sudo", "ip", "netns", "exec", ns+"-server", "curl", "-sS", "--fail-with-body", "-b", n.path("cookies"),
		"-H", "Content-Type: application/octet-stream", "--data-binary", "@"+f.Name(), "http://10.99.0.2:7930/api/drivers/net%20card.zip").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	n.api(t, "POST", "/drivers/net%20card.zip/unpack", "{}")
	t.Log(n.api(t, "GET", "/drivers", ""))
	n.windowsNIC = "virtio-net-pci"
	vm, _ := n.windowsSetup(t, logs, win11, true, n.pc11(t, false)...)
	n.toImages(t, vm, "tab", "ret")
	n.watch()
}

// TestWindowsSecureBoot does both with Secure Boot on, first with the signed iPXE, then with the key
// enrolled and our own.
func TestWindowsSecureBoot(t *testing.T) {
	for version, keys := range map[string][]string{win11: {"tab", "ret"}, server2025: nil} {
		for _, own := range []bool{false, true} {
			t.Run(fmt.Sprintf("%.10s-%v", version, own), func(t *testing.T) {
				n, logs := newWindows(t, version)
				vm, _ := n.windowsSecure(t, logs, version, own)
				n.toImages(t, vm, keys...)
			})
		}
	}
}

// windowsSecure is windowsSetup with Secure Boot on; own: enrolls the key first, so our own iPXE starts it.
func (n *testnet) windowsSecure(t *testing.T, logs *logLines, version string, own bool) (vm, ip string) {
	n.beforeWindows = func(vm, ip string) {
		if own {
			n.sendkeys(t, vm, "end", "ret") // the last item
			time.Sleep(time.Second)
			n.sendkeys(t, vm, "e")
			logs.wait(t, "MokManager", 30*time.Second, fetched(ip, "/client/mmx64.efi", "200"))
			time.Sleep(3 * time.Second)
			n.enroll(t, vm, false)
			logs.waitN(t, "menu", 2, 180*time.Second, fetched(ip, "/client/next", "200"))
		}
	}
	vm, ip = n.windowsSetup(t, logs, version, true, n.pc11(t, true)...)
	if got := logs.count(func(l string) bool { return strings.Contains(l, "msg=tftp file=snponly.efi ") }) > 0; got != own {
		t.Errorf("our own iPXE started: %v, want %v", got, own)
	}
	return vm, ip
}

// TestWindowsInstall clicks through a whole installation on an empty SATA disk, with the share
// on another port, until Windows wants a password for the administrator.
func TestWindowsInstall(t *testing.T) {
	t.Setenv("TMPDIR", "/var/tmp") // the disk grows to 16 GB, too much for a /tmp in RAM
	n, logs := newWindows(t, server2025)
	n.api(t, "PUT", "/settings", `{"update_time":"04:00","menu_timeout":5,"windows_port":10445}`)
	logs.wait(t, "share on 10445", 10*time.Second, func(l string) bool { return strings.Contains(l, "listen=10.99.0.2:10445") })
	vm, ip := n.windowsSetup(t, logs, server2025, true, n.sataDisk(t)...)
	n.toImages(t, vm)
	n.install(t, logs, vm, ip, 2) // Standard with a desktop
}

// TestWindows11Install does so with Windows 11 Pro and Secure Boot on, until the questions of the
// first run.
func TestWindows11Install(t *testing.T) {
	t.Setenv("TMPDIR", "/var/tmp")
	n, logs := newWindows(t, win11)
	vm, ip := n.windowsSecure(t, logs, win11, true)
	n.toImages(t, vm, "tab", "ret")
	n.install(t, logs, vm, ip, 6) // Pro
}

// install picks the image in the given line, from 1, and goes on until the first-run screen of
// Windows.
func (n *testnet) install(t *testing.T, logs *logLines, vm, ip string, line int) {
	n.pick(t, vm, line)
	n.click(t, vm, "5-license", "alt-n")
	n.click(t, vm, "6-disk", "alt-a")
	n.click(t, vm, "7-ready", "alt-n")
	n.copied(t, logs, vm, ip, "alt-i")
}

// copied presses the key that begins the installation and waits for the first-run screen of Windows.
func (n *testnet) copied(t *testing.T, logs *logLines, vm, ip, key string) {
	menus := func() int { return logs.count(fetched(ip, "/client/next", "200")) }
	before, start := menus(), time.Now()
	n.sendkeys(t, vm, key)
	n.moving(t, vm, "second boot", 45*time.Minute, func() bool { return menus() > before })
	t.Logf("files copied after %s", time.Since(start).Round(time.Second))
	n.still(t, vm, time.Minute)
	t.Logf("first-run screen after %s: %s", time.Since(start).Round(time.Second), n.screendump(t, vm, vm+"-8-first-run"))
	n.watch()
}

// pc11 returns the QEMU arguments of a PC for Windows 11: UEFI with Secure Boot on or off, a TPM 2.0
// and an empty NVMe disk of 64 GiB.
func (n *testnet) pc11(t *testing.T, secureBoot bool) []string {
	disk := n.path("pc11.img")
	os.WriteFile(disk, nil, 0o644)
	os.Truncate(disk, 64<<30) // sparse
	return append(append(n.secureVM(t, "pc11", secureBoot), n.tpm(t)...),
		"-drive", "if=none,id=d0,format=raw,discard=unmap,file="+disk, "-device", "nvme,serial=pxechamp,drive=d0,bootindex=2")
}

// tpm returns the QEMU arguments of a TPM 2.0 for the next VM. Its name is short: the path of a socket
// has at most 107 characters.
func (n *testnet) tpm(t *testing.T) []string {
	state := n.path(fmt.Sprintf("tpm%d", len(n.vms)))
	sock := state + ".sock"
	os.Mkdir(state, 0o755)
	n.start(t, ns, "swtpm", false, "swtpm", "socket", "--tpm2", "--tpmstate", "dir="+state, "--ctrl", "type=unixio,path="+sock)
	for range 50 {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	return []string{"-chardev", "socket,id=tpm,path=" + sock, "-tpmdev", "emulator,id=tpm0,chardev=tpm", "-device", "tpm-crb,tpmdev=tpm0"}
}

// newWindows starts pxechamp with a version from winDir installed.
func newWindows(t *testing.T, version string) (*testnet, *logLines) {
	if _, err := os.Stat(filepath.Join(winDir, version)); err != nil {
		t.Skip(err)
	}
	entry, v, _ := strings.Cut(version, "/")
	n := newTestnet(t)
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", n.path("data")).Run() })
	dir := n.path("data/entries/" + entry)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.Symlink(filepath.Join(winDir, version), filepath.Join(dir, v))
	os.Symlink(v, dir+"/current")
	bin := build(t, n.dir)
	n.setPassword(t, bin, n.path("data"))
	logs := n.server(bin, n.path("data"))
	logs.wait(t, "the share", 10*time.Second, func(l string) bool { return strings.Contains(l, "listen=10.99.0.2:445") })
	n.api(t, "POST", "/login", `{"password":"password1"}`)
	return n, logs
}

// windowsSetup starts a client and waits until Windows Setup runs from the
// share: picked in the menu under BIOS, as its next boot under UEFI. It returns the client and
// its address.
func (n *testnet) windowsSetup(t *testing.T, logs *logLines, version string, uefi bool, extra ...string) (string, string) {
	id, _, _ := strings.Cut(version, "/")
	start := time.Now()
	vm, ip := n.clientHW(t, uefi, 4096, cmp.Or(n.windowsNIC, "e1000e"), append([]string{"-cpu", "host", "-smp", "4"}, extra...)...)
	logs.wait(t, "splash", 180*time.Second, fetched(ip, "/splash.png", "200"))
	time.Sleep(time.Second)
	if n.beforeWindows != nil {
		n.beforeWindows(vm, ip)
	}
	if uefi {
		mac, _, _ := strings.Cut(n.api(t, "GET", "/v1/machines", ""), `","hostname":"","ip":"`+ip+`"`)
		n.api(t, "PUT", "/v1/machines/"+mac[len(mac)-len("52:54:00:99:00:01"):], `{"next":"`+id+`"}`)
		n.monitor(t, vm, "system_reset")
	} else {
		items := menuItems(get(t, "/boot.ipxe"), "pcbios")
		n.sendkeys(t, vm, append(slices.Repeat([]string{"down"}, slices.Index(items, id)-slices.Index(items, "local")), "ret")...)
		time.Sleep(time.Second)
		n.sendkeys(t, vm, "ret") // Setup is marked in the submenu
	}
	logs.wait(t, "boot.wim", 300*time.Second, func(l string) bool { // that of an ISO has another folder in between
		return field(l, "ip") == ip && strings.HasPrefix(field(l, "path"), "/files/"+id+"/") && strings.HasSuffix(l, "/sources/boot.wim status=200 bytes="+field(l, "bytes"))
	})
	t.Logf("boot.wim sent after %s", time.Since(start).Round(time.Second))
	logs.wait(t, "connection to the share", 300*time.Second, func(l string) bool {
		return strings.Contains(l, `msg="windows share"`) && field(l, "client") == ip
	})
	n.waitScreen(t, vm, 180*time.Second, setupShown)
	t.Logf("setup shown after %s", time.Since(start).Round(time.Second))
	n.still(t, vm, 10*time.Second)
	return vm, ip
}

// toImages clicks from the first page of setup to the list of images; keys answer what it asks
// in between.
func (n *testnet) toImages(t *testing.T, vm string, keys ...string) {
	n.click(t, vm, "1-keyboard", "ret")
	n.click(t, vm, "2-option", "ret")
	n.click(t, vm, "3-wait", "alt-a", "alt-n") // "getting a few things ready"
	if len(keys) > 0 {
		time.Sleep(20 * time.Second)
		n.click(t, vm, "3-question", keys...)
	}
	n.waitScreen(t, vm, 180*time.Second, listShown)
	t.Log(n.screendump(t, vm, vm+"-4-images"))
}

// pick goes down in the list of images until the given line is marked; setup starts on line 1.
// It looks after each key: the first one only gives the list the focus.
func (n *testnet) pick(t *testing.T, vm string, line int) {
	t.Helper()
	first, height, err := marked(n.screendump(t, vm, vm))
	for keys := 0; err == nil && keys <= line; keys++ {
		var y int
		if y, _, err = marked(n.screendump(t, vm, vm+"-4-picked")); y == first+(line-1)*height {
			t.Logf("line %d marked after %d keys", line, keys)
			return
		}
		n.sendkeys(t, vm, "down")
		time.Sleep(time.Second)
	}
	t.Fatalf("line %d of the images is not marked: %v", line, err)
}

// setupShown: the white window of setup covers the middle of the screen.
func setupShown(file string) error {
	img, err := readPNG(file)
	if err != nil {
		return err
	}
	bright := func(x, y int) uint8 { return color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y }
	size := img.Bounds().Max
	if bright(size.X/2, size.Y/2) >= 250 {
		return nil
	}
	for y := size.Y / 8; y < size.Y/3; y++ { // before 11 24H2: a dark window with a light title bar
		light := 0
		for x := range size.X {
			if bright(x, y) > 160 {
				light++
			}
		}
		if light > size.X*2/5 {
			return nil
		}
	}
	return errors.New("no setup window")
}

// listShown: setup shows a list, with its selected line in blue.
func listShown(file string) error {
	_, _, err := marked(file)
	return err
}

// whiteShown: the pages of the setup before Windows 11 24H2 are white after the first two: the list, or the
// licence when there is only one edition.
func whiteShown(file string) error {
	img, err := readPNG(file)
	if err != nil {
		return err
	}
	if c := img.Bounds().Max.Div(2); color.GrayModel.Convert(img.At(c.X, c.Y)).(color.Gray).Y < 250 {
		return errors.New("no white page")
	}
	return nil
}

// oldListShown: its list, with the selected line in navy.
func oldListShown(file string) error {
	img, err := readPNG(file)
	if err != nil {
		return err
	}
	for y := range img.Bounds().Dy() {
		navy := 0
		for x := range img.Bounds().Dx() {
			if r, g, b, _ := img.At(x, y).RGBA(); r>>8 < 10 && g>>8 < 10 && b>>8 > 100 && b>>8 < 150 {
				navy++
			}
		}
		if navy > img.Bounds().Dx()/4 {
			return nil
		}
	}
	return errors.New("no list")
}

// marked returns the middle and the height of the blue line in a list of setup.
func marked(file string) (middle, height int, err error) {
	img, err := readPNG(file)
	if err != nil {
		return 0, 0, err
	}
	bottom := 0
	for y := range img.Bounds().Dy() {
		blue := 0
		for x := range img.Bounds().Dx() {
			if r, g, b, _ := img.At(x, y).RGBA(); r>>8 < 10 && g>>11 == 120>>3 && b>>11 >= 210>>3 && b>>11 <= 216>>3 { // BIOS has 16 bits per pixel
				blue++
			}
		}
		if blue > img.Bounds().Dx()/4 { // not the frame of a button
			bottom, height = y+1, height+1
		}
	}
	if height < 10 {
		return 0, 0, fmt.Errorf("no list: %d blue rows", height)
	}
	return bottom - height/2, height, nil
}

func readPNG(file string) (image.Image, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return png.Decode(f)
}

// screen returns the screen of vm as a PNG, also kept in e2e/out.
func (n *testnet) screen(t *testing.T, vm string) string {
	b, err := os.ReadFile(n.screendump(t, vm, vm))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// still waits until the screen of vm has not changed for d, at most 45 minutes. A blinking
// cursor is no change, and a black background does not count: that is the firmware, Windows on
// its way up, or a screen switched off.
func (n *testnet) still(t *testing.T, vm string, d time.Duration) {
	t.Helper()
	var last image.Image = image.Black
	since := time.Now()
	for start := time.Now(); time.Since(since) < d; time.Sleep(2 * time.Second) {
		img, err := readPNG(n.screendump(t, vm, vm))
		if err != nil {
			t.Fatal(err)
		}
		if r, g, b, _ := img.At(img.Bounds().Dx()-1, 0).RGBA(); r+g+b == 0 || differ(img, last) {
			last, since = img, time.Now()
		}
		if time.Since(start) > 45*time.Minute {
			t.Fatalf("the screen still changes after %s", time.Since(start).Round(time.Second))
		}
	}
}

// differ: more than 100 pixels of img are not the same in other.
func differ(img, other image.Image) bool {
	pixels := 0
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			if color.RGBAModel.Convert(img.At(x, y)) != color.RGBAModel.Convert(other.At(x, y)) {
				pixels++
			}
		}
	}
	return pixels > 100
}

// moving waits until done. It fails after timeout, and earlier when the screen of vm stands
// still for 3 minutes: then setup waits for somebody.
func (n *testnet) moving(t *testing.T, vm, what string, timeout time.Duration, done func() bool) {
	t.Helper()
	start, changed, last := time.Now(), time.Now(), ""
	for !done() {
		if s := n.screen(t, vm); s != last {
			last, changed = s, time.Now()
		}
		if time.Since(changed) > 3*time.Minute || time.Since(start) > timeout {
			t.Fatalf("no %s after %s, screen unchanged for %s", what, time.Since(start).Round(time.Second), time.Since(changed).Round(time.Second))
		}
		time.Sleep(3 * time.Second)
	}
}

// click sends keys and waits until the screen has changed and then stands still, at most
// 3 minutes. It saves the screen as e2e/out/VM-NAME.png.
func (n *testnet) click(t *testing.T, vm, name string, keys ...string) {
	t.Helper()
	before := n.screen(t, vm)
	n.sendkeys(t, vm, keys...)
	last, same := before, 0
	for start := time.Now(); same < 3; time.Sleep(2 * time.Second) {
		if time.Since(start) > 3*time.Minute {
			t.Fatalf("%s: no new screen after %v", name, keys)
		}
		s := n.screen(t, vm)
		if s == before || s != last {
			same = 0
		} else {
			same++
		}
		last = s
	}
	t.Log(n.screendump(t, vm, vm+"-"+name))
}

func get(t *testing.T, path string) string {
	t.Helper()
	out, err := exec.Command("sudo", "ip", "netns", "exec", ns+"-server", "curl", "-sf", "http://10.99.0.2:7930"+path).Output()
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	return string(out)
}
