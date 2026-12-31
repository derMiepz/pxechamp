//go:build e2e

package e2e

import (
	"cmp"
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var macs atomic.Int32

// client starts a VM for test t and returns its name and the address it got.
func (n *testnet) client(t *testing.T, uefi bool, memMiB int, extra ...string) (string, string) {
	return n.clientHW(t, uefi, memMiB, "virtio-net-pci", extra...)
}

// clientHW is client with another network card.
func (n *testnet) clientHW(t *testing.T, uefi bool, memMiB int, nic string, extra ...string) (string, string) {
	i := macs.Add(1)
	name := strings.ReplaceAll(t.Name(), "/", "-")
	mac := fmt.Sprintf("52:54:00:99:%02x:%02x", i/256, i%256)
	n.vm(t, name, mac, uefi, memMiB, nic, extra...)
	return name, n.waitLease(t, mac, 60*time.Second)
}

// server builds pxechamp, starts it in the server namespace on data and waits until it
// answers. It returns the log lines.
func (n *testnet) server(bin, data string) *logLines {
	os.MkdirAll(data, 0o755) // ours, not root's, so that the test can delete it
	logs := n.start(n.t, ns+"-server", "pxechamp", true, bin, "serve", "--interface", "eth0", "--data", data)
	logs.wait(n.t, "start of pxechamp", 30*time.Second, func(l string) bool { return strings.Contains(l, "msg=starting") })
	return logs
}

// setPassword sets the admin password of data, before the server starts; log in with
// api(t, "POST", "/login", `{"password":"password1"}`).
func (n *testnet) setPassword(t *testing.T, bin, data string) {
	passwd := exec.Command("sudo", bin, "passwd", "--stdin", "--data", data)
	passwd.Stdin = strings.NewReader("password1\n")
	if out, err := passwd.CombinedOutput(); err != nil {
		t.Fatalf("passwd: %v\n%s", err, out)
	}
}

// api calls the API of the server and returns the answer.
func (n *testnet) api(t *testing.T, method, path, body string) string {
	t.Helper()
	jar := map[bool]string{true: "-c", false: "-b"}[path == "/login"] // write or read the cookies
	out, err := exec.Command("sudo", "ip", "netns", "exec", ns+"-server", "curl", "-sS", "--fail-with-body", "-X", method,
		jar, n.path("cookies"), "--json", body, "http://10.99.0.2:7930/api"+path).CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v %s", method, path, err, out)
	}
	return string(out)
}

func build(t *testing.T, dir string) string {
	bin := filepath.Join(dir, "pxechamp")
	if out, err := exec.Command("go", "build", "-o", bin, "..").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return bin
}

// fetched matches the log line of a GET of path by ip that the server answered with status.
func fetched(ip, path, status string) func(string) bool {
	return func(l string) bool {
		return strings.Contains(l, "msg=http") && field(l, "ip") == ip && field(l, "path") == path && field(l, "status") == status
	}
}

// TestMenu boots a BIOS and a UEFI client through pxechamp into the menu with splash.
func TestMenu(t *testing.T) {
	n := newTestnet(t)
	// the server runs as root: its database files can't be removed by the TempDir cleanup
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", n.path("data")).Run() })
	logs := n.server(build(t, n.dir), n.path("data"))
	t.Run("clients", func(t *testing.T) { // waits for its parallel subtests
		for _, arch := range []string{"bios", "uefi"} {
			t.Run(arch, func(t *testing.T) {
				t.Parallel()
				start := time.Now()
				vm, ip := n.client(t, arch == "uefi", 512)
				logs.wait(t, "boot.ipxe", 120*time.Second, fetched(ip, "/boot.ipxe", "200"))
				logs.wait(t, "splash", 60*time.Second, fetched(ip, "/splash.png", "200"))
				t.Logf("splash after %s", time.Since(start).Round(time.Second))
				// A key stops the 5s countdown, so the dump shows the menu and not what follows it.
				time.Sleep(time.Second)
				n.sendkeys(t, vm, "x")
				png := n.screendump(t, vm, vm)
				if err := splashShown(png); err != nil {
					t.Errorf("%s: %v", png, err)
				}
				t.Log(png)
			})
		}
	})
	n.watch()
}

type bootCase struct {
	id         string
	bios, uefi []string
	screen     func(string) error // waits for the installer screen this checks
	splash     bool               // stays on the splash (iPXE only)
	memMiB     int                // of the client, when 3072 is not enough
	sanboot    bool               // its .iso is read in ranges
	disk       bool               // has an empty disk
}

// bootCases are the entries TestBoot boots, with the files each arch has to fetch whole
// (or, for sanboot, in ranges).
var bootCases = []bootCase{
	{id: "debian-trixie", bios: debianFiles, uefi: debianFiles, screen: installerShown},
	{id: "debian-bookworm", bios: debianFiles, uefi: debianFiles, screen: installerShown},
	{id: "debian-forky", bios: debianFiles, uefi: debianFiles, screen: installerShown},
	{id: "debian-sid", bios: debianFiles, uefi: debianFiles, screen: installerShown},
	{id: "fedora", bios: anacondaFiles, uefi: anacondaFiles, screen: anacondaShown},
	{id: "fedora-rawhide", bios: anacondaFiles, uefi: anacondaFiles, screen: anacondaShown},
	{id: "almalinux-10", bios: anacondaFiles, uefi: anacondaFiles, screen: anacondaShown},
	{id: "almalinux-9", bios: anacondaFiles, uefi: anacondaFiles, screen: anacondaShown},
	{id: "almalinux-8", bios: anacondaFiles, uefi: anacondaFiles, screen: anacondaShown},
	{id: "oraclelinux-10", bios: oracleFiles, uefi: oracleFiles, screen: anacondaShown, memMiB: 4096},
	{id: "rockylinux-10", bios: anacondaFiles, uefi: anacondaFiles, screen: anacondaShown},
	{id: "rockylinux-9", bios: anacondaFiles, uefi: anacondaFiles, screen: anacondaShown},
	{id: "rockylinux-8", bios: anacondaFiles, uefi: anacondaFiles, screen: anacondaShown},
	{id: "proxmox", bios: proxmoxFiles, uefi: proxmoxFiles, screen: proxmoxShown, memMiB: 8192}, // the ISO sits in RAM up to three times while the kernel starts
	{id: "proxmox-datacenter-manager", bios: proxmoxFiles, uefi: proxmoxFiles, screen: proxmoxShown, memMiB: 8192},
	{id: "proxmox-mail-gateway", bios: proxmoxFiles, uefi: proxmoxFiles, screen: proxmoxShown, memMiB: 8192},
	{id: "proxmox-backup-server", bios: proxmoxFiles, uefi: proxmoxFiles, screen: proxmoxShown, memMiB: 8192},
	{id: "freebsd", bios: []string{"freebsd.iso"}, uefi: []string{"freebsd.iso"}, sanboot: true, screen: freebsdShown},
	{id: "freedos", bios: []string{"freedos.iso"}, sanboot: true, memMiB: 512},
	{id: "tinkeros", bios: []string{"memdisk", "tinkeros.iso"}, screen: shows(85, 255, 255), memMiB: 2048},
	{id: "opnsense", bios: []string{"opnsense.iso"}, uefi: []string{"opnsense.iso"}, sanboot: true},   // its login has no colours to look for
	{id: "truenas", bios: truenasFiles, uefi: truenasFiles, screen: shows(85, 85, 255), memMiB: 8192}, // the title of its menu
	{id: "opensuse-leap", bios: leapFiles, uefi: leapFiles, screen: shows(99, 187, 178)},              // the desktop of its live system, Agama itself needs the internet
	{id: "opensuse-tumbleweed", bios: tumbleweedFiles, uefi: tumbleweedFiles},                         // YaST itself needs the internet
	{id: "systemrescue", bios: sysresccdFiles, uefi: sysresccdFiles},
	{id: "systemrescue-zfs", bios: sysresccdFiles, uefi: sysresccdFiles},
	{id: "clonezilla", bios: clonezillaFiles, uefi: clonezillaFiles},
	{id: "grml", bios: grmlFiles, uefi: grmlFiles},
	{id: "gparted", bios: clonezillaFiles, uefi: clonezillaFiles, screen: shows(170, 0, 0)},         // the question for the keyboard
	{id: "rescuezilla", bios: rescuezillaFiles, uefi: rescuezillaFiles, screen: shows(52, 82, 120)}, // its banner
	{id: "kali", bios: debianFiles, uefi: debianFiles, screen: kaliShown},
	{id: "parrot", bios: parrotFiles, uefi: parrotFiles, screen: parrotShown, memMiB: 10240},
	{id: "tails", bios: tailsFiles, uefi: tailsFiles, screen: shows(53, 132, 228), memMiB: 8192},                          // the buttons of its welcome screen
	{id: "shredos", bios: []string{"boot/bzImage"}, uefi: []string{"boot/bzImage"}, screen: shows(0, 0, 170), disk: true}, // the list of nwipe
	{id: "memtest", bios: []string{"memtest"}, uefi: []string{"memtest"}, screen: memtestShown},
	{id: "archlinux", bios: archFiles, uefi: archFiles, screen: shows(170, 0, 0)}, // the prompt of root
	{id: "alpine", bios: alpineFiles, uefi: alpineFiles},                          // the live system itself needs the internet
	{id: "nixos", bios: []string{"bzImage", "initrd"}, uefi: []string{"bzImage", "initrd"}},
	{id: "cachyos", bios: cachyFiles, uefi: cachyFiles},
	{id: "manjaro", bios: manjaroFiles, uefi: manjaroFiles, memMiB: 8192},
	{id: "omarchy", bios: omarchyFiles, uefi: omarchyFiles, memMiB: 10240},
	{id: "kde-neon", bios: kdeneonFiles, uefi: kdeneonFiles, memMiB: 6144},
	{id: "nobara", bios: nobaraFiles, uefi: nobaraFiles, memMiB: 12288},
	{id: "gentoo", bios: gentooFiles, uefi: gentooFiles, memMiB: 4096},
	{id: "void", bios: voidFiles, uefi: voidFiles, memMiB: 6144},
	{id: "openbsd", bios: []string{"openbsd.iso"}, uefi: []string{"openbsd.iso"}, sanboot: true, memMiB: 2048},
	{id: "slackware", bios: slackwareFiles, uefi: slackwareFiles, memMiB: 2048},
	{id: "endeavouros", bios: archFiles, uefi: archFiles, memMiB: 6144},
	{id: "ubuntu-server-26.04", bios: ubuntuFiles, uefi: ubuntuFiles, screen: shows(233, 84, 32)}, // the bar on top
	{id: "ubuntu-server-24.04", bios: ubuntuFiles, uefi: ubuntuFiles, screen: shows(233, 84, 32), memMiB: 4608},
	{id: "ubuntu-server-22.04", bios: ubuntuFiles, uefi: ubuntuFiles, screen: shows(233, 84, 32)},
	{id: "ubuntu-server", bios: ubuntuFiles, uefi: ubuntuFiles, screen: shows(233, 84, 32)},
	{id: "ubuntu-desktop-26.04", bios: ubuntuFiles, uefi: ubuntuFiles, screen: shows(233, 84, 32), memMiB: 8192}, // the logo in the installer
	{id: "ubuntu-desktop", bios: ubuntuFiles, uefi: ubuntuFiles, screen: shows(233, 84, 32), memMiB: 8192},
	{id: "mint", bios: mintFiles, uefi: mintFiles, screen: shows(249, 196, 112), memMiB: 5120}, // the file manager in the panel
	{id: "netbootxyz", bios: []string{"netboot.xyz.iso"}, uefi: []string{"netboot.xyz-snp.efi"}, sanboot: true},
	{id: "netinfo", splash: true},
	{id: "quick-install"}, // see TestQuickInstall
}

var (
	debianFiles      = []string{"debian-installer/amd64/linux", "debian-installer/amd64/initrd.gz"}
	anacondaFiles    = []string{"vmlinuz", "initrd.img", "install.img"}
	oracleFiles      = []string{"images/pxeboot/vmlinuz", "images/pxeboot/initrd.img", "images/install.img"}
	leapFiles        = []string{"boot/x86_64/loader/linux", "boot/x86_64/loader/initrd", "LiveOS/squashfs.img"}
	tumbleweedFiles  = []string{"linux", "initrd"}
	sysresccdFiles   = []string{"sysresccd/boot/x86_64/vmlinuz", "sysresccd/boot/x86_64/sysresccd.img"}
	clonezillaFiles  = []string{"live/vmlinuz", "live/initrd.img"}
	grmlFiles        = []string{"boot/grmlfullamd64/vmlinuz", "boot/grmlfullamd64/initrd.img", "live/grml-full-amd64/grml-full-amd64.squashfs"}
	rescuezillaFiles = []string{"casper/vmlinuz", "casper/initrd.lz"}
	ubuntuFiles      = []string{"casper/vmlinuz", "casper/initrd", "medium.iso"}
	mintFiles        = []string{"casper/vmlinuz", "casper/initrd.lz", "medium.iso"}
	proxmoxFiles     = []string{"boot/linux26", "boot/initrd.img", "proxmox.iso"}
	archFiles        = []string{"arch/boot/x86_64/vmlinuz-linux", "arch/boot/x86_64/initramfs-linux.img", "arch/x86_64/airootfs.sfs"}
	parrotFiles      = append([]string{"live/filesystem.squashfs"}, clonezillaFiles...)
	truenasFiles     = []string{"vmlinuz", "initrd.img", "truenas.iso"}
	alpineFiles      = []string{"boot/vmlinuz-lts", "boot/initramfs-lts"}
	tailsFiles       = []string{"live/vmlinuz", "live/initrd.img", "tails.iso"}
	manjaroFiles     = []string{"boot/vmlinuz-x86_64", "boot/initramfs-x86_64.img", "manjaro/x86_64/rootfs.sfs"}
	omarchyFiles     = []string{"arch/boot/x86_64/vmlinuz-linux-omarchy", "arch/boot/x86_64/initramfs-linux-omarchy.img", "arch/x86_64/airootfs.sfs", "arch/x86_64/omarchy-root.sfs"}
	kdeneonFiles     = []string{"casper/vmlinuz", "casper/initrd", "medium.iso"}
	nobaraFiles      = []string{"images/pxeboot/vmlinuz", "images/pxeboot/initrd.img", "LiveOS/squashfs.img"}
	gentooFiles      = []string{"boot/gentoo", "boot/gentoo.igz", "image.squashfs"}
	voidFiles        = []string{"boot/vmlinuz", "boot/initrd", "LiveOS/squashfs.img"}
	slackwareFiles   = []string{"bzImage", "initrd.img"}
	cachyFiles       = []string{"arch/boot/x86_64/vmlinuz-linux-cachyos", "arch/boot/x86_64/initramfs-linux-cachyos.img"}
)

// TestBoot picks each entry in the menu of a BIOS and a UEFI client and checks that the
// client fetches its kernel and initrd. One entry alone: -run TestBoot/systemrescue.
func TestBoot(t *testing.T) {
	var ids []string
	for _, c := range bootCases {
		if runs(c.id) && c.bios != nil {
			ids = append(ids, c.id)
		}
	}
	bin := build(t, t.TempDir())
	// Downloads need the internet: they run here in the root namespace, the server
	// namespace has no way out.
	if len(ids) > 0 {
		start := time.Now()
		// as root: the server (root) owns the database in cacheDir; update turns the entries on there
		out, err := exec.Command("sudo", append([]string{bin, "update", "--data", cacheDir}, ids...)...).CombinedOutput()
		t.Logf("pxechamp update in %s:\n%s", time.Since(start).Round(time.Second), out)
		if err != nil {
			t.Logf("pxechamp update: %v (entries with an installed version still boot)", err)
		}
	}
	n := newTestnet(t)
	logs := n.server(bin, cacheDir)
	menu, err := exec.Command("sudo", "ip", "netns", "exec", ns+"-server", "curl", "-sf", "http://10.99.0.2:7930/boot.ipxe").Output()
	if err != nil {
		t.Fatalf("GET boot.ipxe: %v", err)
	}
	for _, c := range bootCases {
		t.Run(c.id, func(t *testing.T) {
			for _, arch := range []string{"bios", "uefi"} {
				t.Run(arch, func(t *testing.T) {
					t.Parallel()
					files := map[string][]string{"bios": c.bios, "uefi": c.uefi}[arch]
					if files == nil && c.bios != nil {
						t.Skip("only with BIOS")
					}
					platform := map[string]string{"bios": "pcbios", "uefi": "efi"}[arch]
					items := menuItems(string(menu), platform)
					down := slices.Index(items, c.id) - slices.Index(items, "local")
					if slices.Index(items, c.id) < 0 {
						t.Fatalf("%s is not in the %s menu: %v", c.id, platform, items)
					}
					start := time.Now()
					extra := []string{"-cpu", "host"} // openSUSE Leap, AlmaLinux and Rocky Linux do not start on the default of QEMU, a CPU of x86-64-v1
					if c.disk {
						disk := n.path(c.id + "-" + arch + ".disk")
						if err := os.WriteFile(disk, make([]byte, 1<<20), 0o644); err != nil {
							t.Fatal(err)
						}
						extra = append(extra, "-drive", "file="+disk+",format=raw,if=virtio")
					}
					vm, ip := n.client(t, arch == "uefi", cmp.Or(c.memMiB, 3072), extra...)
					t.Cleanup(func() { // before the VM goes, which client() registered first
						if t.Failed() {
							t.Logf("on failure: %s\nlast server lines for %s:\n%s", n.screendump(t, vm, fmt.Sprintf("%s-failed-%d", vm, os.Getpid())), ip,
								logs.tail(20, func(l string) bool { return field(l, "ip") == ip || strings.Contains(l, "level=ERROR") }))
						}
					})
					logs.wait(t, "splash", 180*time.Second, fetched(ip, "/splash.png", "200"))
					time.Sleep(time.Second)
					n.sendkeys(t, vm, append(slices.Repeat([]string{"down"}, down), "ret")...)
					if choice(string(menu), c.id) != c.id {
						logs.wait(t, "the pick", 20*time.Second, fetched(ip, "/client/picked", "200"))
						time.Sleep(time.Second)
						n.sendkeys(t, vm, "ret") // the default
					}
					for _, f := range files {
						path := "/files/" + c.id + "/" + f
						if c.sanboot && strings.HasSuffix(f, ".iso") {
							logs.wait(t, path, 120*time.Second, fetched(ip, path, "206"))
							continue
						}
						st, err := os.Stat(filepath.Join(cacheDir, "entries", c.id, "current", f))
						if err != nil {
							t.Fatal(err)
						}
						// iPXE under BIOS loads at 6-8 MB/s, a busy host halves that: the ISO needs minutes
						l := logs.wait(t, path, 300*time.Second+time.Duration(st.Size()>>22)*time.Second, fetched(ip, path, "200"))
						if got := field(l, "bytes"); got != fmt.Sprint(st.Size()) {
							t.Fatalf("%s: sent %s of %d bytes", path, got, st.Size())
						}
					}
					if files != nil {
						t.Logf("%s fetched after %s", strings.Join(files, ", "), time.Since(start).Round(time.Second))
					}
					if c.screen != nil {
						png := n.waitScreen(t, vm, 300*time.Second, c.screen)
						t.Logf("installer screen after %s: %s", time.Since(start).Round(time.Second), png)
						return
					}
					time.Sleep(5 * time.Second)
					png := n.screendump(t, vm, vm)
					if c.splash {
						if err := splashShown(png); err != nil {
							t.Errorf("%s: %v", png, err)
						}
					}
					t.Log(png)
				})
			}
		})
	}
	n.watch()
}

// runs tells whether the -run pattern selects TestBoot/ID.
func runs(id string) bool {
	parts := strings.Split(flag.Lookup("test.run").Value.String(), "/")
	if len(parts) < 2 {
		return true
	}
	ok, _ := regexp.MatchString(parts[1], id)
	return ok
}

// onlyOn matches an item for some machines: on this platform (&&), or on all others (||).
var onlyOn = regexp.MustCompile(`^iseq \$\{(?:platform|mode)\} (\w+) (&&|\|\|) (item .*?)(?: \|\|)?$`)

// menuItems returns the ids of the items that boot.ipxe lists on platform with Secure Boot off, in order.
func menuItems(menu, platform string) []string {
	var ids []string
	for _, l := range strings.Split(menu, "\n") {
		if m := onlyOn.FindStringSubmatch(l); m != nil {
			if (m[1] == platform) != (m[2] == "&&") {
				continue
			}
			l = m[3]
		}
		if f := strings.Fields(l); len(f) > 1 && f[0] == "item" && !strings.HasPrefix(f[1], "--") {
			ids = append(ids, f[1])
		}
	}
	return ids
}

// waitScreen takes screendumps of vm until check passes and returns the last one.
func (n *testnet) waitScreen(t *testing.T, vm string, timeout time.Duration, check func(string) error) string {
	var err error
	for deadline := time.Now().Add(timeout); time.Now().Before(deadline); time.Sleep(2 * time.Second) {
		png := n.screendump(t, vm, vm)
		if err = check(png); err == nil {
			return png
		}
	}
	t.Fatalf("%s within %s: %v", vm, timeout, err)
	return ""
}

func decode(file string) (image.Image, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return png.Decode(f)
}

// splashShown checks two corners against the gradient of Midnight, the default splash
// (splash/splash.svg), which the menu draws on; the screen after the menu (a boot, "No bootable device") has no splash.
func splashShown(file string) error {
	img, err := decode(file)
	if err != nil {
		return err
	}
	if b := img.Bounds(); b.Dx() != 1024 || b.Dy() != 768 {
		return fmt.Errorf("screen is %dx%d, the menu is 1024x768", b.Dx(), b.Dy())
	}
	for _, p := range []image.Point{{4, 4}, {1019, 763}} {
		r, g, b, _ := img.At(p.X, p.Y).RGBA()
		t := (p.X + p.Y) * 255 / (1024 + 768)
		want := [3]int{16 + t/8, 22 + t/6, 36 + t/4}
		for i, got := range []uint32{r >> 8, g >> 8, b >> 8} {
			if d := int(got) - want[i]; d < -16 || d > 16 {
				return fmt.Errorf("pixel %v is %d,%d,%d, the splash has %v there", p, r>>8, g>>8, b>>8, want)
			}
		}
	}
	return nil
}

// installerShown checks for the Debian installer (newt): a grey dialog on blue.
func installerShown(file string) error {
	img, err := decode(file)
	if err != nil {
		return err
	}
	b := img.Bounds()
	var blue, grey, total int
	for y := b.Min.Y; y < b.Max.Y; y += 4 {
		for x := b.Min.X; x < b.Max.X; x += 4 {
			r, g, bl, _ := img.At(x, y).RGBA()
			r, g, bl = r>>8, g>>8, bl>>8
			switch {
			case bl >= 128 && r < 64 && g < 64:
				blue++
			case r >= 140 && r <= 200 && g == r && bl == r:
				grey++
			}
			total++
		}
	}
	if blue < total/20 || grey < total/3 {
		return fmt.Errorf("%d blue and %d grey of %d pixels, not the installer", blue, grey, total)
	}
	return nil
}

// freebsdShown checks for bsdinstall: a small grey dialog on blue, another blue in BIOS and UEFI.
func freebsdShown(file string) error {
	img, err := decode(file)
	if err != nil {
		return err
	}
	b := img.Bounds()
	var blue, grey, total int
	for y := b.Min.Y; y < b.Max.Y; y += 4 {
		for x := b.Min.X; x < b.Max.X; x += 4 {
			r, g, bl, _ := img.At(x, y).RGBA()
			r, g, bl = r>>8, g>>8, bl>>8
			switch {
			case bl >= 128 && r < 64 && g < 128:
				blue++
			case r >= 140 && g == r && bl == r:
				grey++
			}
			total++
		}
	}
	if blue < total*3/4 || grey < total/50 { // less blue: drawn in the wrong mode
		return fmt.Errorf("%d blue and %d grey of %d pixels, not the installer", blue, grey, total)
	}
	return nil
}

// proxmoxShown checks for the graphical Proxmox VE installer: the orange of its logo
// in a dark banner over a white page.
func proxmoxShown(file string) error {
	img, err := decode(file)
	if err != nil {
		return err
	}
	b := img.Bounds()
	var orange, white, total int
	for y := b.Min.Y; y < b.Max.Y; y += 4 {
		for x := b.Min.X; x < b.Max.X; x += 4 {
			r, g, bl, _ := img.At(x, y).RGBA()
			r, g, bl = r>>8, g>>8, bl>>8
			switch {
			case r >= 200 && g >= 80 && g <= 140 && bl < 60:
				orange++
			case r >= 240 && g >= 240 && bl >= 240:
				white++
			}
			total++
		}
	}
	if orange < total/400 || white < total/2 {
		return fmt.Errorf("%d orange and %d white of %d pixels, not the installer", orange, white, total)
	}
	return nil
}

// anacondaShown checks for the first page of anaconda, almost white next to a coloured bar.
func anacondaShown(file string) error {
	img, err := decode(file)
	if err != nil {
		return err
	}
	b := img.Bounds()
	var white, total int
	for y := b.Min.Y; y < b.Max.Y; y += 4 {
		for x := b.Min.X; x < b.Max.X; x += 4 {
			if r, g, bl, _ := img.At(x, y).RGBA(); min(r, g, bl)>>8 >= 225 {
				white++
			}
			total++
		}
	}
	if white < total/2 {
		return fmt.Errorf("%d white of %d pixels, not the installer", white, total)
	}
	return nil
}

// kaliShown looks for the graphical installer: its white page.
func kaliShown(file string) error { return shows(255, 255, 255)(file) }

// parrotShown looks for the picture of the login screen or of the desktop:
// Parrot does not always log in by itself.
func parrotShown(file string) error {
	if shows(0, 180, 255)(file) == nil {
		return nil
	}
	return shows(52, 248, 248)(file)
}

// memtestShown checks that Memtest86+ tests: its 80x25 text screen is blue, and the bar of
// the "Test 59% ####" line (row 2, from column 39) has begun, which is empty until then.
func memtestShown(file string) error {
	img, err := decode(file)
	if err != nil {
		return err
	}
	b := img.Bounds()
	cw := b.Dx() / 80 // 9 in BIOS text mode, 8 in a UEFI framebuffer with a black border
	top := (b.Dy() - 25*16) / 2
	var blue, bar int
	for y := top; y < b.Dy()-top; y++ {
		for x := range 80 * cw {
			r, g, bl, _ := img.At(x, y).RGBA()
			r, g, bl = r>>8, g>>8, bl>>8
			switch {
			case bl >= 128 && r < 64 && g < 64:
				blue++
			case r >= 140 && y >= top+2*16 && y < top+3*16 && x >= 39*cw && x < 44*cw:
				bar++
			}
		}
	}
	if blue < 80*cw*25*16/2 || bar < 5*20 {
		return fmt.Errorf("%d blue pixels, %d in the test bar, memtest does not test", blue, bar)
	}
	return nil
}

// field returns the value of key=value in a slog text line.
func field(line, key string) string {
	for f := range strings.FieldsSeq(line) {
		if v, ok := strings.CutPrefix(f, key+"="); ok {
			return v
		}
	}
	return ""
}
