//go:build e2e

package e2e

import (
	"encoding/json"
	"errors"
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

// quickInstallNet is a testnet with room for disks: they grow to some GB, too much for a /tmp in RAM.
func quickInstallNet(t *testing.T) *testnet {
	t.Setenv("TMPDIR", "/var/tmp")
	return newTestnet(t)
}

// quickInstall starts the server on a data directory of its own with the images of cacheDir, by a
// link each: they are too big to copy. Not one for the folder: the server deletes what is not picked.
func (n *testnet) quickInstall(t *testing.T) (*logLines, func(t *testing.T, method, path, body string) string) {
	bin, data, cached := build(t, n.dir), n.path("data"), filepath.Join(cacheDir, "entries/quick-install")
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", data).Run() })
	if _, err := os.Stat(filepath.Join(cached, "current/linux")); err != nil {
		// a new database takes the systems that are there as the picked ones
		sudo(t, "mkdir", "-p", filepath.Join(cached, "0"))
		sudo(t, "touch", filepath.Join(cached, "0/debian-13.qcow2"))
		sudo(t, "ln", "-sfn", "0", filepath.Join(cached, "current"))
	}
	if _, err := os.Stat(filepath.Join(cached, "current/modules.cpio")); err != nil { // from before the archive of the modules
		sudo(t, "chown", "-R", "--reference="+cacheDir, cached) // update runs as the owner of cacheDir
		sudo(t, bin, "update", "--data", cacheDir, "quick-install")
	}
	version, err := os.Readlink(filepath.Join(cached, "current"))
	files, err2 := filepath.Glob(filepath.Join(cached, "current", "*"))
	own := filepath.Join(data, "entries/quick-install")
	if err := errors.Join(err, err2, os.MkdirAll(filepath.Join(own, version), 0o755), os.Symlink(version, filepath.Join(own, "current"))); err != nil {
		t.Fatal(err)
	}
	n.linkImages(t, files)
	return n.loggedIn(bin, data)
}

// linkImages puts links to the files of cacheDir into the data directory, those that are gone again.
func (n *testnet) linkImages(t *testing.T, files []string) {
	for _, f := range files {
		if err := os.Symlink(f, filepath.Join(n.path("data"), "entries/quick-install/current", filepath.Base(f))); err != nil && !errors.Is(err, os.ErrExist) {
			t.Fatal(err)
		}
	}
}

// login is a user of an installed system.
type login struct{ user, password string }

// text is the screen of a BIOS machine in text mode, or what else is in its video memory.
func (n *testnet) text(t *testing.T, vm string) string {
	file := n.path(vm + ".text")
	exec.Command("sudo", "rm", "-f", file).Run()
	n.monitor(t, vm, "pmemsave 0xb8000 0x8000 \""+file+"\"") // quoted: 0x8000 /path would be a division
	b, _ := exec.Command("sudo", "cat", file).Output()
	var s strings.Builder
	for i := 0; i < len(b); i += 2 {
		if i%160 == 0 {
			s.WriteByte('\n')
		}
		if b[i] < ' ' || b[i] > '~' {
			b[i] = ' '
		}
		s.WriteByte(b[i])
	}
	return s.String()
}

func (n *testnet) waitText(t *testing.T, vm, want string, timeout time.Duration) string {
	t.Helper()
	re := regexp.MustCompile(want)
	for deadline := time.Now().Add(timeout); ; time.Sleep(time.Second) {
		s := n.text(t, vm)
		if m := re.FindString(s); m != "" {
			return m
		}
		if time.Now().After(deadline) {
			t.Fatalf("not on the screen: %s, %s\n%s", want, n.screendump(t, vm, vm+"-failed"), s)
		}
	}
}

// installState waits for a state of the installation, as the web UI sees it.
func (n *testnet) installState(t *testing.T, vm, mac, want string, timeout time.Duration) string {
	t.Helper()
	var got string
	for deadline := time.Now().Add(timeout); time.Now().Before(deadline); time.Sleep(time.Second) {
		if got = n.api(t, "GET", "/install/"+mac+"?offer=1", ""); strings.Contains(got, `"state":"`+want+`"`) {
			return got
		}
	}
	t.Fatalf("not %s: %s, screen: %s", want, got, n.screendump(t, vm, vm+"-failed"))
	return ""
}

// waitLogin waits until the installed system lets who in, and until cloud-init is done there.
func (n *testnet) waitLogin(t *testing.T, vm, ip string, who login) string {
	t.Helper()
	for deadline := time.Now().Add(300 * time.Second); ; time.Sleep(3 * time.Second) {
		got, err := n.ssh(ip, who, "cloud-init status --wait >/dev/null; "+strings.ReplaceAll(facts, "PASSWORD", who.password))
		if err == nil {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("no login: %v %s, screen: %s", err, got, n.screendump(t, vm, vm+"-nologin"))
		}
	}
}

const randomPassword = `[a-z]+-[a-z]+-[a-z]+-[1-9][0-9]`

// TestQuickInstall starts Quick install in the menu and installs to the login over SSH. BIOS: an
// empty SATA disk, nothing saved, so Enter is enough, and the password on the screen logs in; then a
// start without the server. UEFI: AlmaLinux on an empty NVMe disk, everything saved in the web UI, a
// fixed address and another time zone; then the same once more over it. Secure: UEFI with Secure Boot on
// and AlmaLinux on the disk, which Enter only must not erase. Both with a TPM: with one, the shim
// restarts the machine when the system has no boot entry.
func TestQuickInstall(t *testing.T) {
	n, install := newQuickInstall(t)
	for _, c := range [][2]string{{"bios", "debian-13"}, {"uefi", "almalinux-10"}, {"secure", "debian-13"}} {
		t.Run(c[0], func(t *testing.T) { install(t, c[1], c[0]) })
	}
	n.watch()
}

// TestQuickInstallAll installs all systems on BIOS with Enter only, to the login with the address on
// the login screen, and starts each once more without the server. Then two on UEFI, for their boot entry.
// It is for the full suite (about 35 minutes, 2 GB of RAM); -run TestQuickInstallAll/almalinux-10 takes one.
func TestQuickInstallAll(t *testing.T) {
	_, install := newQuickInstall(t)
	ids := []string{"debian-13", "debian-testing", "debian-sid", "ubuntu-server-26-04-lts", "almalinux-10", "almalinux-9", "rocky-linux-10", "rocky-linux-9"}
	for _, id := range ids {
		t.Run(id, func(t *testing.T) { install(t, id, "bios") })
	}
	for _, id := range ids {
		if id == "ubuntu-server-26-04-lts" || id == "rocky-linux-10" || named(id+"-uefi") { // the others only by name
			t.Run(id+"-uefi", func(t *testing.T) { install(t, id, "uefi") })
		}
		if named(id + "-secure") {
			t.Run(id+"-secure", func(t *testing.T) { install(t, id, "secure") })
		}
	}
}

// newQuickInstall starts a server and returns what installs a system on a machine with this firmware.
func newQuickInstall(t *testing.T) (*testnet, func(t *testing.T, id, arch string)) {
	// the test network has no internet: PXEChamp says its own time zone
	local, _ := os.Readlink("/etc/localtime")
	if _, local, _ = strings.Cut(local, "/zoneinfo/"); local != "Europe/Berlin" {
		t.Skipf("this test expects a machine in Europe/Berlin, not %s", local)
	}
	n := quickInstallNet(t)
	logs, api := n.quickInstall(t)
	return n, func(t *testing.T, id, arch string) {
		images, _ := filepath.Glob(filepath.Join(cacheDir, "entries/quick-install/current/*.qcow2"))
		n.linkImages(t, images) // the server has deleted those that were not picked the last time
		api(t, "PUT", "/entries/quick-install", `{"picked":["`+id+`"]}`)
		n.quickInstallOne(t, logs, api, id, arch, local)
	}
}

func (n *testnet) quickInstallOne(t *testing.T, logs *logLines, api func(t *testing.T, method, path, body string) string, id, arch, zone string) {
	defaults := `{"forget":true}`
	who, keymap := login{user: strings.Split(id, "-")[0]}, "us"
	if arch != "bios" {
		who, keymap = login{"champ", "password1"}, "de"
		defaults = `{"user":"champ","password":"password1","keymap":"de"}`
	}
	api(t, "PUT", "/install/defaults", defaults)
	disk := n.path(id + "-" + arch + ".disk")
	if err := exec.Command("truncate", "-s", "20G", disk).Run(); err != nil {
		t.Fatal(err)
	}
	defer exec.Command("sudo", "rm", "-f", disk).Run()
	hw := []string{"-device", "ahci,id=ahci", "-device", "ide-hd,drive=d,bus=ahci.0,bootindex=2"}
	if arch == "uefi" {
		hw = []string{"-device", "nvme,drive=d,serial=e2e,bootindex=2"}
	}
	if arch != "bios" {
		hw = append(append(hw, n.secureVM(t, strings.ReplaceAll(t.Name(), "/", "-"), arch == "secure")...), n.tpm(t)...)
	}
	if arch == "secure" {
		if out, err := exec.Command("qemu-img", "convert", "-O", "raw", filepath.Join(cacheDir, "entries/quick-install/current/almalinux-10.qcow2"), disk).CombinedOutput(); err != nil {
			t.Fatalf("AlmaLinux on the disk: %v %s", err, out)
		}
		sudo(t, "truncate", "-s", "20G", disk)
	}
	nic := "e1000e"
	if strings.HasPrefix(id, "ubuntu") { // its link is up at once, already in the initrd
		nic = "virtio-net-pci"
	}
	vm, ip := n.clientHW(t, arch != "bios", 2048, nic, append(hw, "-drive", "file="+disk+",format=raw,if=none,id=d,cache=unsafe",
		"-cpu", "host", "-smp", "2")...)
	defer func() {
		if t.Failed() {
			t.Logf("screen: %s", n.screendump(t, vm, vm+"-failed"))
		}
	}()
	mac, menu := fmt.Sprintf("52:54:00:99:00:%02x", macs.Load()), fetched(ip, "/client/next", "200")
	logs.wait(t, "menu", 180*time.Second, menu)
	api(t, "PUT", "/v1/machines/"+mac, `{"next":"quick-install"}`)
	n.monitor(t, vm, "system_reset")
	n.installState(t, vm, mac, "waiting", 180*time.Second)
	time.Sleep(6 * time.Second) // the driver of the disk may come later
	n.screendump(t, vm, vm+"-overview")
	hardware, rows := []string{`"CPU"`, `"RAM","value":"2 GB, 1 of 1 slots used"`, "QEMU", mac, `"BIOS"`}, "" // before any answer
	if arch != "bios" {
		hardware = append(hardware, `"Secure Boot","value":"`+map[string]string{"uefi": "off", "secure": "on"}[arch]+`"`, `"TPM","value":"2.0"`)
	}
	for range 15 {
		if rows = api(t, "GET", "/v1/machines/"+mac, ""); strings.Contains(rows, `"CPU"`) {
			break
		}
		time.Sleep(time.Second)
	}
	_, rows, _ = strings.Cut(rows, `"hardware":`)
	t.Logf("hardware: %s", rows)
	for _, want := range hardware {
		if !strings.Contains(rows, want) {
			t.Errorf("no %s in the hardware", want)
		}
	}
	answer := func(keys ...string) {
		n.sendkeys(t, vm, keys...)
		time.Sleep(2 * time.Second)
	}
	start, address := time.Now(), ip
	switch arch {
	case "bios":
		n.waitText(t, vm, "Password +"+randomPassword, 5*time.Second)
		answer("ret")
	case "uefi": // from Install up to the time zone, and then to the network: a fixed address, another one than that of the router
		if id != "almalinux-10" && !strings.HasPrefix(id, "ubuntu") { // TestQuickInstallAll. Without an answer from the DNS server below, apt of Ubuntu takes minutes
			answer("ret")
			break
		}
		answer("up", "up", "ret")
		n.screendump(t, vm, vm+"-zone")
		answer(append(typed("vienna"), "ret")...)
		zone = "Europe/Vienna"
		answer("up", "up", "up", "ret")
		n.screendump(t, vm, vm+"-network")
		answer("down", "ret")
		answer("left", "left", "left", "9", "ret") // before the /24
		address += "9"
		// the test network hands out none, and Ubuntu waits two minutes for a DNS server
		answer(append(typed("10.99.0.1"), "ret")...)
		answer("ret") // DNS: as proposed, the gateway
		n.screendump(t, vm, vm+"-changed")
		answer("ret")
	case "secure":
		for range 6 {
			answer("ret")
		}
		n.screendump(t, vm, vm+"-enter-only")
		if out, _ := exec.Command("sudo", "blkid", "-p", "-o", "value", "-s", "PTTYPE", disk).Output(); strings.TrimSpace(string(out)) != "gpt" {
			t.Fatalf("Enter only has erased the disk: %q", out)
		}
		n.installState(t, vm, mac, "waiting", 5*time.Second)
		if shows(255, 255, 255)(n.screendump(t, vm, vm+"-enter-only")) != nil { // not the overview: a busy computer lost one Enter
			answer("ret")
		}
		answer("down", "ret")
	}
	n.screendump(t, vm, vm+"-writing")
	n.installState(t, vm, mac, "done", 240*time.Second)
	t.Logf("installed after %s", time.Since(start).Round(time.Second))
	menus := logs.count(menu)
	if arch == "bios" {
		who.password = regexp.MustCompile(randomPassword).FindString(n.waitText(t, vm, "Password +"+randomPassword, 10*time.Second))
		n.screendump(t, vm, vm+"-password")
		time.Sleep(6 * time.Second)
		if logs.count(menu) != menus {
			t.Error("the machine did not wait for somebody to read the password")
		}
		n.sendkeys(t, vm, "ret")
	}
	logs.waitN(t, "restart", menus+1, 60*time.Second, menu)
	got := n.waitLogin(t, vm, address, who)
	t.Logf("login as %s after %s\n%s", who.user, time.Since(start).Round(time.Second), got)
	time.Sleep(3 * time.Second)
	n.screendump(t, vm, vm+"-login")
	if strings.HasPrefix(id, "debian") { // its image gets the keymaps from the internet
		keymap = map[string]string{"us": "", "de": "de"}[keymap]
	}
	status := "status: done"
	if strings.HasPrefix(id, "debian") || strings.HasPrefix(id, "ubuntu") { // no internet, so no qemu-guest-agent, which the others have
		status = "status: error"
	}
	for _, want := range []string{status, "root=yes", "grown=yes", "keymap=" + keymap + "\n", "zone=" + zone + "\n", "issue=IP: " + address + "\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("not %s", want)
		}
	}
	if secure := strings.Contains(got, "secureboot=1\n"); secure != (arch == "secure") {
		t.Errorf("Secure Boot on: %v", secure)
	}
	if strings.HasPrefix(id, "debian") && strings.Contains(got, "sda4") { // AlmaLinux had four partitions
		t.Error("the partitions of the old system are still there")
	}
	if arch != "bios" {
		bootEntry(t, got)
		if c := logs.count(menu); c != menus+1 {
			t.Errorf("the menu came %d times after the installation", c-menus)
		}
		if arch == "secure" || id != "almalinux-10" {
			return
		}
		// Next boot goes on, and the same once more leaves no second entry
		api(t, "PUT", "/v1/machines/"+mac, `{"next":"quick-install"}`)
		n.monitor(t, vm, "system_reset")
		n.installState(t, vm, mac, "waiting", 180*time.Second)
		time.Sleep(6 * time.Second)
		answer("down", "ret")
		n.installState(t, vm, mac, "done", 240*time.Second)
		logs.waitN(t, "restart", menus+3, 60*time.Second, menu)
		bootEntry(t, n.waitLogin(t, vm, ip, who))
		return
	}
	// the next start, without PXEChamp: cloud-init must find everything on the disk
	sudo(t, "ip", "-n", ns, "link", "set", "v-server", "down")
	defer sudo(t, "ip", "-n", ns, "link", "set", "v-server", "up")
	before, err := n.ssh(ip, who, identity)
	if err != nil {
		t.Fatal(before, err)
	}
	n.ssh(ip, who, "echo "+who.password+" | sudo -S systemctl reboot")
	start = time.Now()
	for time.Sleep(10 * time.Second); time.Since(start) < 300*time.Second; time.Sleep(3 * time.Second) {
		if got, err = n.ssh(ip, who, "cloud-init status --wait; systemd-analyze; "+identity); err == nil {
			break
		}
	}
	t.Logf("without the server, login after %s\n%s", time.Since(start).Round(time.Second), got)
	if !strings.HasSuffix(got, before) {
		t.Errorf("another machine for cloud-init, it was\n%s", before)
	}
}

// bootEntry checks the boot order in the facts of a system with UEFI: it has started from its own entry,
// the only one of an installed system, and that is behind the network and before the disk. (QEMU puts all
// entries of the network card first at each start.)
func bootEntry(t *testing.T, facts string) {
	t.Helper()
	_, s, _ := strings.Cut(facts, "\nbootcurrent=")
	current, s, _ := strings.Cut(s, " bootorder=")
	order, s, _ := strings.Cut(s, "\n")
	entries := map[string]string{}
	for l := range strings.Lines(s) {
		if id, name, ok := strings.Cut(l, " "); ok && strings.HasPrefix(id, "Boot") {
			entries[strings.ToLower(id[4:])] = name
		}
	}
	ids := strings.Fields(order)
	i := slices.Index(ids, strings.TrimSpace(current))
	network := i > 0 && strings.Contains(entries[ids[0]], "PXEv4")
	for _, id := range ids[:max(i, 0)] {
		network = network && strings.Contains(entries[id], "MAC:")
	}
	if !network || !strings.Contains(entries[ids[i]], `\EFI\`) || strings.Count(s, `\EFI\`) != 1 {
		t.Errorf("started from%s, boot order%s", current, order)
	}
}

// TestQuickInstallKey installs with an SSH key and a keyboard from the defaults, and logs in to the new
// system with the key: a password is refused there.
func TestQuickInstallKey(t *testing.T) {
	n := quickInstallNet(t)
	logs, api := n.quickInstall(t)
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", n.path("key")).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	pub, _ := os.ReadFile(n.path("key.pub"))
	api(t, "PUT", "/entries/quick-install", `{"picked":["debian-13"]}`)
	api(t, "PUT", "/install/defaults", `{"keymap":"de"}`)
	api(t, "POST", "/install/keys", `{"key":"`+strings.TrimSpace(string(pub))+`"}`)
	const vm, mac = "TestQuickInstallKey", "52:54:00:99:00:21"
	disk := n.path("disk")
	if err := exec.Command("truncate", "-s", "20G", disk).Run(); err != nil {
		t.Fatal(err)
	}
	n.vm(t, vm, mac, false, 2048, "virtio-net-pci", "-drive", "file="+disk+",format=raw,if=virtio,cache=unsafe", "-cpu", "host")
	ip := n.waitLease(t, mac, 60*time.Second)
	logs.wait(t, "menu", 120*time.Second, fetched(ip, "/client/next", "200"))
	api(t, "PUT", "/v1/machines/"+mac, `{"next":"quick-install"}`)
	n.monitor(t, vm, "system_reset")
	n.waitText(t, vm, "Keyboard +German", 180*time.Second)
	time.Sleep(5 * time.Second) // the driver of the disk may come later
	n.waitText(t, vm, "SSH keys +1 ", time.Second)
	n.screendump(t, vm, vm+"-overview")
	n.sendkeys(t, vm, "ret")
	n.installState(t, vm, mac, "done", 180*time.Second)
	who := login{"debian", regexp.MustCompile(randomPassword).FindString(n.waitText(t, vm, "Password +"+randomPassword, 10*time.Second))}
	time.Sleep(3 * time.Second) // what is typed at once does not count
	n.sendkeys(t, vm, "ret")
	logs.waitN(t, "restart", 3, 120*time.Second, fetched(ip, "/client/next", "200"))
	var out []byte
	var err error
	for start := time.Now(); time.Since(start) < 120*time.Second; time.Sleep(3 * time.Second) {
		if out, err = exec.Command("sudo", "ip", "netns", "exec", ns+"-router", "timeout", "120", "ssh", "-F", "none", "-i", n.path("key"),
			"-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null", "-o", "LogLevel=ERROR", "-o", "ConnectTimeout=3",
			"-o", "PasswordAuthentication=no", who.user+"@"+ip, "echo "+who.password+" | sudo -S id -u").CombinedOutput(); err == nil {
			break
		}
	}
	if err != nil || !strings.HasSuffix(string(out), "0\n") {
		t.Fatalf("login with the key: %v %s, screen %s", err, out, n.screendump(t, vm, vm+"-failed"))
	}
	if out, err := n.ssh(ip, who, "id"); err == nil {
		t.Errorf("SSH takes the password: %s", out)
	}
}

// TestQuickInstallDisks has two empty disks: Enter only erases none of them, only the picked one.
// Then a single disk with random data in the middle and no signature, as an encrypted one without a
// header: it is not empty, and Enter only does not erase it.
func TestQuickInstallDisks(t *testing.T) {
	n := quickInstallNet(t)
	logs, api := n.quickInstall(t)
	api(t, "PUT", "/entries/quick-install", `{"picked":["debian-13"]}`)
	const vm, mac = "TestQuickInstallDisks", "52:54:00:99:00:23"
	var hw []string
	for _, d := range []string{"one", "two"} {
		if err := exec.Command("truncate", "-s", "20G", n.path(d)).Run(); err != nil {
			t.Fatal(err)
		}
		hw = append(hw, "-drive", "file="+n.path(d)+",format=raw,if=none,id="+d+",cache=unsafe", "-device", "virtio-blk-pci,drive="+d+",serial="+d)
	}
	n.vm(t, vm, mac, false, 2048, "virtio-net-pci", append(hw, "-cpu", "host", "-smp", "2")...)
	ip := n.waitLease(t, mac, 60*time.Second)
	logs.wait(t, "menu", 120*time.Second, fetched(ip, "/client/next", "200"))
	api(t, "PUT", "/v1/machines/"+mac, `{"next":"quick-install"}`)
	n.monitor(t, vm, "system_reset")
	n.waitText(t, vm, "Pick one of 2", 180*time.Second)
	n.screendump(t, vm, vm+"-overview")
	keys := func(keys ...string) {
		for _, k := range keys {
			n.sendkeys(t, vm, k)
			time.Sleep(2 * time.Second)
		}
	}
	empty := func(d string) {
		t.Helper()
		if out, _ := exec.Command("sudo", "cmp", "-n", "1000000", n.path(d), "/dev/zero").CombinedOutput(); len(out) > 0 {
			t.Errorf("disk %s was written: %s", d, out)
		}
	}
	keys("ret", "ret", "ret", "ret", "ret")
	n.screendump(t, vm, vm+"-disks")
	empty("one")
	empty("two")
	n.waitText(t, vm, "Where to install", time.Second)
	keys("down", "down", "ret", "ret")
	n.installState(t, vm, mac, "done", 180*time.Second)
	empty("one")
	n.screendump(t, vm, vm+"-done")
	n.monitor(t, vm, "quit")

	t.Run("random", func(t *testing.T) {
		const vm, mac = "TestQuickInstallDisks-random", "52:54:00:99:00:24"
		disk := n.path("random")
		if out, err := exec.Command("sh", "-c", "truncate -s 20G $0 && dd if=/dev/urandom of=$0 bs=1M count=64 seek=10200 conv=notrunc", disk).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		n.vm(t, vm, mac, false, 2048, "virtio-net-pci", "-drive", "file="+disk+",format=raw,if=virtio,cache=unsafe", "-cpu", "host", "-smp", "2")
		ip := n.waitLease(t, mac, 60*time.Second)
		logs.wait(t, "menu", 120*time.Second, fetched(ip, "/client/next", "200"))
		api(t, "PUT", "/v1/machines/"+mac, `{"next":"quick-install"}`)
		n.monitor(t, vm, "system_reset")
		n.waitText(t, vm, "Data that Linux does not know", 180*time.Second)
		n.waitText(t, vm, "> Stop", 5*time.Second)
		n.screendump(t, vm, vm+"-overview")
		for range 6 {
			n.sendkeys(t, vm, "ret")
			time.Sleep(2 * time.Second)
		}
		n.installState(t, vm, mac, "waiting", 5*time.Second)
		if out, _ := exec.Command("sudo", "cmp", "-n", "1000000", disk, "/dev/zero").CombinedOutput(); len(out) > 0 {
			t.Errorf("the disk was written: %s", out)
		}
	})
}

// TestQuickInstallPreload looks at the image that loads behind the overview: once for the same system, a
// stop for another one, and a server that goes away meanwhile, which shows only after the start.
func TestQuickInstallPreload(t *testing.T) {
	n := quickInstallNet(t)
	logs, api := n.quickInstall(t)
	api(t, "PUT", "/entries/quick-install", `{"picked":["debian-13","ubuntu-server-26-04-lts"]}`)
	const vm, mac = "TestQuickInstallPreload", "52:54:00:99:00:25"
	disk := n.path("disk")
	if err := exec.Command("truncate", "-s", "20G", disk).Run(); err != nil {
		t.Fatal(err)
	}
	n.vm(t, vm, mac, false, 2048, "virtio-net-pci", "-drive", "file="+disk+",format=raw,if=virtio,cache=unsafe", "-cpu", "host", "-smp", "2")
	ip := n.waitLease(t, mac, 60*time.Second)
	menu := fetched(ip, "/client/next", "200")
	logs.wait(t, "menu", 120*time.Second, menu)
	api(t, "PUT", "/v1/machines/"+mac, `{"next":"quick-install"}`)
	n.monitor(t, vm, "system_reset")
	loads := func(image string, whole bool) func(string) bool { // that came to their end, or were stopped
		file := "/files/quick-install/" + image + ".qcow2"
		s, err := os.Stat(filepath.Join(cacheDir, "entries/quick-install/current", image+".qcow2"))
		if err != nil {
			t.Fatal(err)
		}
		return func(l string) bool {
			b := field(l, "bytes")
			return fetched(ip, file, "200")(l) && b != "0" && (b == fmt.Sprint(s.Size())) == whole
		}
	}
	system := func(keys ...string) { // from Install over Stop to the first line
		for _, k := range append([]string{"down", "down", "ret"}, keys...) {
			n.sendkeys(t, vm, k)
			time.Sleep(time.Second)
		}
	}
	link := func(state string) { sudo(t, "ip", "-n", ns, "link", "set", "v-server", state) }
	debian, ubuntu := loads("debian-13", true), loads("ubuntu-26.04", false)

	logs.wait(t, "Debian", 180*time.Second, debian)
	n.installState(t, vm, mac, "waiting", 5*time.Second)
	time.Sleep(5 * time.Second) // the driver of the disk may come later
	system("ret")
	n.waitText(t, vm, "> Install", 5*time.Second)
	sudo(t, "ip", "netns", "exec", ns+"-server", "tc", "qdisc", "add", "dev", "eth0", "root", "tbf", "rate", "100mbit", "burst", "1mb", "latency", "50ms")
	system("down", "ret")
	n.waitText(t, vm, "System +Ubuntu", 5*time.Second)
	if got := logs.count(debian); got != 1 {
		t.Errorf("Debian was loaded %d times", got)
	}
	system("down", "ret")
	n.waitText(t, vm, "System +Debian", 5*time.Second)
	logs.wait(t, "Ubuntu stopped", 5*time.Second, ubuntu)

	link("down")
	time.Sleep(70 * time.Second) // wget gives up after 60
	n.waitText(t, vm, "> Install", 5*time.Second)
	n.screendump(t, vm, vm+"-away")
	n.sendkeys(t, vm, "ret")
	n.waitText(t, vm, "Installation failed", 60*time.Second)
	n.screendump(t, vm, vm+"-failed")
	if out, _ := exec.Command("sudo", "cmp", "-n", "1000000", disk, "/dev/zero").CombinedOutput(); len(out) > 0 {
		t.Errorf("the disk was written: %s", out)
	}
	link("up")
	sudo(t, "ip", "netns", "exec", ns+"-server", "tc", "qdisc", "del", "dev", "eth0", "root")
	time.Sleep(3 * time.Second) // what is typed at once does not count
	n.sendkeys(t, vm, "ret")
	n.waitText(t, vm, "> Install", 60*time.Second)
	time.Sleep(3 * time.Second)
	n.sendkeys(t, vm, "ret")
	n.installState(t, vm, mac, "done", 180*time.Second)
	who := login{"debian", regexp.MustCompile(randomPassword).FindString(n.waitText(t, vm, "Password +"+randomPassword, 10*time.Second))}
	time.Sleep(3 * time.Second)
	n.sendkeys(t, vm, "ret")
	logs.waitN(t, "restart", 3, 120*time.Second, menu)
	t.Log(n.waitLogin(t, vm, ip, who))
}

// TestQuickInstallWeb installs from the web UI: the QR code at the machine leads to its page, a disk
// that was swapped after it was picked is not erased, and the second try ends with a login.
func TestQuickInstallWeb(t *testing.T) {
	n := quickInstallNet(t)
	logs, api := n.quickInstall(t)
	api(t, "PUT", "/entries/quick-install", `{"picked":["debian-13"]}`)
	const web = "https://pxechamp.a-long-name.home.example.com:8443/"
	api(t, "PUT", "/settings", `{"update_time":"04:00","menu_timeout":5,"web_address":"`+web+`"}`)
	const vm, mac = "TestQuickInstallWeb", "52:54:00:99:00:22"
	disk := n.path("disk")
	if err := exec.Command("truncate", "-s", "20G", disk).Run(); err != nil {
		t.Fatal(err)
	}
	n.vm(t, vm, mac, false, 2048, "virtio-net-pci", "-drive", "file="+disk+",format=raw,if=none,id=d,cache=unsafe",
		"-device", "virtio-blk-pci,drive=d,serial=E2E-1", "-cpu", "host", "-smp", "2")
	ip := n.waitLease(t, mac, 60*time.Second)
	menu := fetched(ip, "/client/next", "200")
	logs.wait(t, "menu", 120*time.Second, menu)
	api(t, "PUT", "/v1/machines/"+mac, `{"next":"quick-install"}`)
	n.monitor(t, vm, "system_reset")
	logs.waitN(t, "Quick install", 2, 120*time.Second, menu)
	picked := time.Now()
	reach := func(want string, timeout time.Duration) string {
		t.Helper()
		return n.installState(t, vm, mac, want, timeout)
	}
	// the answers, for the installer that waits now, with the random password
	who := login{user: "champ"}
	answers := func(offer string) string {
		_, id, _ := strings.Cut(offer, `"id":"`)
		id, _, _ = strings.Cut(id, `"`)
		who.password = regexp.MustCompile(randomPassword).FindString(offer)
		return `{"id":"` + id + `","confirm":true,"image":"debian-13","disk":"vda","hostname":"webbox","user":"champ","password":"` + who.password + `","timezone":"Europe/Vienna","keymap":"us"}`
	}
	reach("waiting", 180*time.Second)
	t.Logf("the installer came up %s after it was started", time.Since(picked).Round(time.Second))
	w := &watchVM{t: t, n: n, vm: vm, mac: mac, api: api}
	w.wait("its screen", 30*time.Second, func(s linuxScreen) bool { return s.Linux != nil })
	menus := logs.count(menu)
	api(t, "PUT", "/v1/machines/"+mac, `{"next":"quick-install"}`)
	api(t, "POST", "/v1/machines/"+mac+"/restart", "")
	asked := time.Now()
	logs.waitN(t, "restart from the web UI", menus+1, 18*time.Second, menu) // at once: its init is a script
	t.Logf("restarted from the web UI, back in the menu after %s", time.Since(asked).Round(100*time.Millisecond))
	logs.waitN(t, "the installer again", 2, 120*time.Second, fetched(ip, "/files/quick-install/install.sh", "200"))
	reach("waiting", 60*time.Second)
	time.Sleep(5 * time.Second) // the driver of the disk may come later
	offer := reach("waiting", time.Second)
	if !strings.Contains(offer, `"name":"vda","size":21474836480`) || !strings.Contains(offer, "E2E-1") {
		t.Errorf("the disk is not in %s", offer)
	}
	for start := time.Now(); ; time.Sleep(time.Second) { // on a busy host it is late
		out, err := exec.Command("zbarimg", "-q", "--raw", n.screendump(t, vm, vm+"-code")).Output()
		if string(out) == web+"install/"+mac+"\n" {
			break
		}
		if time.Since(start) > 30*time.Second {
			t.Errorf("QR code: %v %q", err, out)
			break
		}
	}
	api(t, "PUT", "/install/"+mac, answers(offer))
	n.monitor(t, vm, "block_resize d 21G")
	if got := reach("failed", 90*time.Second); !strings.Contains(got, "Nothing was erased") {
		t.Error(got)
	}
	n.screendump(t, vm, vm+"-swapped")
	if out, _ := exec.Command("sudo", "cmp", "-n", "1000000", disk, "/dev/zero").CombinedOutput(); len(out) > 0 {
		t.Errorf("the disk was written: %s", out)
	}
	time.Sleep(2 * time.Second) // what is typed at once does not count
	n.sendkeys(t, vm, "ret")
	offer = reach("waiting", 60*time.Second)
	menus = logs.count(menu)
	api(t, "PUT", "/install/"+mac, answers(offer))
	if got := reach("done", 180*time.Second); !strings.Contains(got, `"password":"`+who.password+`"`) {
		t.Errorf("no password at the end: %s", got)
	}
	n.screendump(t, vm, vm+"-done")
	logs.waitN(t, "restart", menus+1, 60*time.Second, menu)
	got := n.waitLogin(t, vm, ip, who)
	t.Log(got)
	for _, want := range []string{"webbox", "status: error", // no internet, no qemu-guest-agent
		"root=yes", "grown=yes", "zone=Europe/Vienna\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("not %s, screen: %s", want, n.screendump(t, vm, vm+"-login"))
		}
	}
}

// TestQuickInstallWhole writes Home Assistant OS to a disk, which asks only for that one, at its screen: not with
// BIOS or Secure Boot, and with UEFI by the keys of the web UI, one of two disks, to its page in the browser, also
// after the next start through the menu.
func TestQuickInstallWhole(t *testing.T) {
	image := filepath.Join(cacheDir, "disk/homeassistant.img.xz")
	if _, err := os.Stat(image); err != nil {
		t.Skip(err) // haos_generic-x86-64-VERSION.img.xz of github.com/home-assistant/operating-system
	}
	n := quickInstallNet(t)
	logs, api := n.quickInstall(t)
	if err := os.Symlink(image, n.path("data/entries/quick-install/current/homeassistant.img.xz")); err != nil {
		t.Fatal(err)
	}
	api(t, "PUT", "/entries/home-assistant", `{"enabled":true}`)
	for _, arch := range []string{"bios", "secure", "uefi"} {
		t.Run(arch, func(t *testing.T) {
			disk := n.path(arch + ".disk")
			if err := exec.Command("truncate", "-s", "32G", disk).Run(); err != nil {
				t.Fatal(err)
			}
			defer exec.Command("sudo", "rm", "-f", disk).Run()
			hw := []string{"-device", "nvme,drive=d,serial=e2e,bootindex=2", "-drive", "file=" + disk + ",format=raw,if=none,id=d,cache=unsafe", "-cpu", "host", "-smp", "2"}
			if arch != "bios" {
				hw = append(hw, n.secureVM(t, "whole-"+arch, arch == "secure")...)
			}
			if arch == "uefi" {
				os.WriteFile(disk, []byte("not empty"), 0o644)
				os.Truncate(disk, 32<<30)
				other := n.path("other.disk")
				os.WriteFile(other, nil, 0o644)
				os.Truncate(other, 4<<30)
				hw = append(hw, "-device", "nvme,drive=o,serial=other", "-drive", "file="+other+",format=raw,if=none,id=o")
			}
			vm, ip := n.clientHW(t, arch != "bios", 4096, "e1000e", hw...)
			mac, menu := fmt.Sprintf("52:54:00:99:00:%02x", macs.Load()), fetched(ip, "/client/next", "200")
			logs.wait(t, "menu", 180*time.Second, menu)
			api(t, "PUT", "/v1/machines/"+mac, `{"next":"home-assistant"}`)
			n.monitor(t, vm, "system_reset")
			n.installState(t, vm, mac, "waiting", 180*time.Second)
			time.Sleep(6 * time.Second) // the driver of the disk may come later
			n.screendump(t, vm, vm+"-overview")
			start, menus := time.Now(), logs.count(menu)
			if arch != "uefi" {
				n.sendkeys(t, vm, "ret")
				got := n.installState(t, vm, mac, "failed", 30*time.Second)
				if want := map[string]string{"bios": "needs UEFI", "secure": "Secure Boot"}[arch]; !strings.Contains(got, want) {
					t.Errorf("not %s: %s", want, got)
				}
				n.screendump(t, vm, vm+"-refused")
				return
			}
			w := &watchVM{t: t, n: n, vm: vm, mac: mac, api: api}
			if w.shows("Pick one of 2", 30*time.Second); regexp.MustCompile("Quick install|web UI|█").MatchString(w.screen().String()) {
				t.Error(w.screen())
			}
			w.press("\r")
			if !w.shows("Where to install Home Assistant OS", 20*time.Second) {
				t.Fatal(w.screen())
			}
			list := w.screen().String() // Back, then the disks: the one of 34 GB
			w.press("\x1b[B")
			if strings.Index(list, "34 GB") > strings.Index(list, "4 GB  QEMU") && strings.Contains(list[:strings.Index(list, "34 GB")], " 4 GB") {
				w.press("\x1b[B")
			}
			w.press("\r")
			if !w.shows("Data that Linux does not know", 20*time.Second) || !w.shows("(34 GB)", time.Second) {
				t.Fatal(w.screen())
			}
			n.screendump(t, vm, vm+"-question")
			w.press("\x1b[B")
			w.press("\r")
			start = time.Now()
			n.installState(t, vm, mac, "writing", 120*time.Second)
			n.screendump(t, vm, vm+"-writing")
			n.installState(t, vm, mac, "done", 400*time.Second)
			if !w.shows("open http://homeassistant.local", 8*time.Second) {
				t.Error(w.screen())
			}
			n.screendump(t, vm, vm+"-done")
			t.Logf("installed after %s", time.Since(start).Round(time.Second))
			page := func() {
				t.Helper()
				for {
					out, err := exec.Command("sudo", "ip", "netns", "exec", ns+"-router", "curl", "-sSL", "-m", "5", "http://"+ip).CombinedOutput()
					if err == nil && strings.Contains(string(out), "Home Assistant") {
						break
					}
					if time.Since(start) > 15*time.Minute {
						t.Fatalf("no page: %v %s, screen: %s", err, out, n.screendump(t, vm, vm+"-nopage"))
					}
					time.Sleep(3 * time.Second)
				}
				t.Logf("its page after %s, screen: %s", time.Since(start).Round(time.Second), n.screendump(t, vm, vm+"-page"))
			}
			page()
			if vars, _ := os.ReadFile(n.path("whole-uefi.vars")); !strings.Contains(string(vars), "h\x00o\x00m\x00e\x00a\x00s\x00s\x00i\x00s\x00t\x00a\x00n\x00t\x00") {
				t.Error("no boot entry")
			}
			time.Sleep(30 * time.Second) // it writes at its first start
			start = time.Now()
			n.monitor(t, vm, "system_reset")
			logs.waitN(t, "the menu, before the disk", menus+2, 120*time.Second, menu)
			time.Sleep(20 * time.Second) // until the network is gone
			page()
		})
	}
}

// TestQuickInstallScripts installs with post-install scripts from the web UI: the lists of two cloud-configs
// add up with ours, of a single value the first one counts, and neither broken YAML nor a script that
// fails keeps the others or the login away. They get the variables, and nothing of
// those stays. Then from the keyboard, with those that are always on.
func TestQuickInstallScripts(t *testing.T) {
	n := quickInstallNet(t)
	logs, api := n.quickInstall(t)
	api(t, "PUT", "/entries/quick-install", `{"picked":["debian-13","almalinux-10"]}`)
	for _, s := range []struct{ name, kind, text string }{
		{"broken", "cloud-init", "#cloud-config\npackages: [x\n"},
		{"one", "cloud-init", "#cloud-config\n# ä\nusers: [{name: second}]\npackages: [tmux]\ntimezone: Asia/Tokyo\nwrite_files:\n  - {path: /etc/one, content: one}\nbootcmd:\n  - echo $DISTRO >/boot-vars\nruncmd:\n  - echo run1 $(id -un) >>/ran\n  - echo $PKG_MANAGER >/run-vars\n"},
		{"fails", "script", "#!/bin/sh\necho fails >>/ran\necho to the log\nexit 3\n"},
		{"two", "cloud-init", "#cloud-config\npackages: [git]\ntimezone: America/New_York\nwrite_files:\n  - {path: /etc/two, content: two}\nruncmd:\n  - echo run2 >>/ran\n"},
		{"works", "script", "#!/bin/sh\necho wörtlich $(cat /etc/one) $(cat /etc/two) >>/ran\necho $DISTRO $DISTRO_VERSION $PKG_MANAGER $INSTALL_USER $INSTALL_HOSTNAME $PXECHAMP_URL >/vars\n"},
		{"left out", "script", "#!/bin/sh\necho left out >>/ran\n"},
	} {
		api(t, "POST", "/install/scripts", fmt.Sprintf(`{"name":%q,"type":%q,"text":%q,"always":%v}`, s.name, s.kind, s.text, s.name != "left out"))
	}
	var saved struct {
		Scripts []struct {
			ID     string
			Always bool
		}
	}
	if err := json.Unmarshal([]byte(api(t, "GET", "/install/defaults", "")), &saved); err != nil {
		t.Fatal(err)
	}
	var ticked []string
	for _, s := range saved.Scripts {
		if s.Always {
			ticked = append(ticked, s.ID)
		}
	}
	ids, _ := json.Marshal(ticked)
	const want = "ran=fails wörtlich one two run1 root run2\nsecond=yes\nzone=Asia/Tokyo\n"
	for i, c := range []struct {
		name, image, vendor string
		keyboard            bool
	}{{"debian", "debian-13", "PXEChamp", false}, {"almalinux", "almalinux-10", "QEMU", false}, {"keyboard", "almalinux-10", "PXEChamp", true}} { // the keyboard: the system installed last
		t.Run(c.name, func(t *testing.T) {
			vm, mac, disk := "TestQuickInstallScripts-"+c.name, fmt.Sprintf("52:54:00:99:00:3%d", i), n.path(c.name)
			if err := exec.Command("truncate", "-s", "20G", disk).Run(); err != nil {
				t.Fatal(err)
			}
			defer exec.Command("sudo", "rm", "-f", disk).Run()
			n.vm(t, vm, mac, false, 2048, "virtio-net-pci", "-drive", "file="+disk+",format=raw,if=virtio,cache=unsafe", "-cpu", "host", "-smp", "2",
				"-smbios", "type=1,manufacturer="+c.vendor+",product=e2e")
			ip := n.waitLease(t, mac, 60*time.Second)
			menu := fetched(ip, "/client/next", "200")
			logs.wait(t, "menu", 120*time.Second, menu)
			api(t, "PUT", "/v1/machines/"+mac, `{"next":"quick-install"}`)
			n.monitor(t, vm, "system_reset")
			n.installState(t, vm, mac, "waiting", 180*time.Second)
			time.Sleep(5 * time.Second) // the driver of the disk may come later
			n.waitText(t, vm, "Scripts +5: broken, one, fails, two", 5*time.Second)
			n.screendump(t, vm, vm+"-overview")
			if c.keyboard { // another installer was first and got the scripts: this one says so, and gets them after a restart
				curl := func(form string) string {
					out, _ := exec.Command("sudo", "ip", "netns", "exec", ns+"-server", "curl", "-sS", "-d", "token=abcdefghijklmnopqrstuv&"+form, "http://10.99.0.2:7930/client/install").CombinedOutput()
					return string(out)
				}
				if got := curl("new=1&mac=" + mac); strings.Contains(got, "script=I") || !strings.Contains(got, "\nscript=one\n") {
					t.Errorf("the scripts before the start: %s", got)
				}
				curl("keyboard=1")
				if got := curl("start=debian-13"); strings.Count(got, "\nscript=I") != 5 {
					t.Errorf("no scripts: %s", got)
				}
				n.sendkeys(t, vm, "ret")
				n.waitText(t, vm, "did not hand out the post-install scripts", 20*time.Second)
				n.screendump(t, vm, vm+"-refused")
				api(t, "PUT", "/v1/machines/"+mac, `{"next":"quick-install"}`)
				n.sendkeys(t, vm, "ret") // Restart the machine
				n.installState(t, vm, mac, "waiting", 180*time.Second)
				time.Sleep(5 * time.Second)
			}
			menus, who := logs.count(menu), login{"champ", "password1"}
			if c.keyboard {
				n.sendkeys(t, vm, "ret")
				n.installState(t, vm, mac, "done", 240*time.Second)
				who.password = regexp.MustCompile(randomPassword).FindString(n.waitText(t, vm, "Password +"+randomPassword, 10*time.Second))
				who.user = strings.Fields(n.waitText(t, vm, "User +[a-z]+", time.Second))[1] // that of the system installed last
				time.Sleep(3 * time.Second)                                                  // what is typed at once does not count
				n.sendkeys(t, vm, "ret")
			} else {
				_, id, _ := strings.Cut(n.installState(t, vm, mac, "waiting", time.Second), `"id":"`)
				id, _, _ = strings.Cut(id, `"`)
				api(t, "PUT", "/install/"+mac, `{"id":"`+id+`","confirm":true,"image":"`+c.image+`","disk":"vda","hostname":"own","user":"champ","password":"password1","timezone":"Europe/Vienna","keymap":"us","scripts":`+string(ids)+`}`)
				n.installState(t, vm, mac, "done", 240*time.Second)
			}
			logs.waitN(t, "restart", menus+1, 60*time.Second, menu)
			got := n.waitLogin(t, vm, ip, who)
			distro, version, _ := strings.Cut(c.image, "-")
			manager := map[string]string{"debian": "apt", "almalinux": "dnf"}[distro]
			vars := fmt.Sprintf("%s %s %s %s %s %s $(hostname) http://10.99.0.2:7930", distro, manager, distro, version, manager, who.user)
			own, err := n.ssh(ip, who, "echo ran=$(cat /ran); echo second=$(id second >/dev/null 2>&1 && echo yes); echo zone=$(readlink /etc/localtime | sed 's|.*/zoneinfo/||'); "+
				"echo vars=$(cat /boot-vars /run-vars /vars); [ \"$(echo $(cat /boot-vars /run-vars /vars))\" = \""+vars+"\" ] && [ ! -e /etc/systemd/system/cloud-.service.d ] && echo vars=right; "+
				"echo "+who.password+" | sudo -S sh -c 'cloud-init status --long; grep \"to the log\" /var/log/cloud-init-output.log; sed -n \"/cloud_final_modules/,\\$ p\" /etc/cloud/cloud.cfg; cat /var/lib/cloud/instance/scripts/runcmd /var/lib/cloud/instance/cloud-config.txt; grep -i warn /var/log/cloud-init.log' 2>&1")
			t.Logf("%v\n%s\n%s", err, got, own)
			if !strings.HasPrefix(own, want) || !strings.Contains(got, "root=yes") || !strings.Contains(own, "\nto the log\n") || !strings.Contains(own, "\nvars=right\n") || !regexp.MustCompile(`packages:\n- tmux\n- git\n`).MatchString(own) {
				t.Errorf("not %q", want)
			}
			var m struct {
				Boots []struct {
					Result string
					Log    int64
				}
				Installed struct {
					Scripts struct {
						State  string
						Failed []string
					}
				}
			}
			for end := time.Now().Add(60 * time.Second); m.Installed.Scripts.State != "failed" && time.Now().Before(end); time.Sleep(time.Second) {
				json.Unmarshal([]byte(api(t, "GET", "/v1/machines/"+mac, "")), &m)
			}
			if s := m.Installed.Scripts; s.State != "failed" || strings.Join(s.Failed, ",") != "packages,fails" { // there is no internet
				t.Errorf("the report: %+v", s)
			}
			output := ""
			for _, b := range m.Boots {
				if b.Result == "scripts" {
					output = api(t, "GET", fmt.Sprintf("/v1/machines/%s/logs/%d", mac, b.Log), "")
				}
			}
			if !strings.Contains(output, `"text":"to the log"`) {
				t.Errorf("the output of the scripts: %s", output)
			}
			left, _ := n.ssh(ip, who, "echo "+who.password+" | sudo -S sh -c 'sleep 3; ls -d /run/pxechamp* /etc/systemd/system/cloud-.service.d 2>/dev/null; systemctl list-units --all --no-legend pxechamp*; echo end' 2>/dev/null")
			if strings.TrimSpace(left) != "end" {
				t.Errorf("left in the new system: %s", left)
			}
		})
	}
}

// facts tells how the installed system is; sudo asks for the password.
const facts = `. /etc/os-release; echo "$PRETTY_NAME, $(uname -r), $(hostname)"; cloud-init status --long; ` +
	`[ "$(echo PASSWORD | sudo -S id -u 2>/dev/null)" = 0 ] && echo root=yes; ` +
	`[ "$(df --output=size -B1G / | tail -n 1)" -ge 15 ] && echo grown=yes; df -h /; ip -br address; lsblk; id; ` +
	`echo secureboot=$(od -An -tu1 -j4 /sys/firmware/efi/efivars/SecureBoot-* 2>/dev/null | tr -d ' '); echo zone=$(readlink /etc/localtime | sed 's|.*/zoneinfo/||'); echo keymap=$(sed -n 's/^\(XKBLAYOUT\|KEYMAP\)="*\([a-z]*\).*/\2/p' /etc/default/keyboard /etc/vconsole.conf 2>/dev/null | head -n 1); ` +
	`if cd /sys/firmware/efi/efivars 2>/dev/null; then echo bootcurrent=$(od -An -tx2 -j4 BootCurrent-*) bootorder= $(od -An -tx2 -v -j4 BootOrder-*); ` +
	`for f in Boot[0-9]*; do echo "$(echo $f | cut -c 1-8) $(tr -cd '\040-\176' <$f)"; done; fi; ` +
	`echo "issue=$(script -qec '/usr/sbin/agetty --show-issue' /dev/null | grep IP: | tr -d '\r')"; getenforce 2>/dev/null; systemctl --failed --no-legend; systemd-analyze; echo PASSWORD | sudo -S journalctl -b -p warning --no-pager 2>/dev/null | tail -n 25`

const identity = `cloud-init query instance_id; cat /etc/ssh/ssh_host_ed25519_key.pub`

// ssh runs a command on the installed system, with the password.
func (n *testnet) ssh(ip string, who login, command string) (string, error) {
	askpass := n.path("askpass")
	os.WriteFile(askpass, []byte("#!/bin/sh\necho "+who.password+"\n"), 0o755)
	out, err := exec.Command("sudo", "ip", "netns", "exec", ns+"-router", "env", "SSH_ASKPASS="+askpass, "SSH_ASKPASS_REQUIRE=force",
		"timeout", "200", "ssh", "-F", "none", "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null", "-o", "LogLevel=ERROR",
		"-o", "ConnectTimeout=3", "-o", "PubkeyAuthentication=no", who.user+"@"+ip, command).CombinedOutput()
	return string(out), err
}
