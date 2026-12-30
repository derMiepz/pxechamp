//go:build e2e

package e2e

import (
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestISO puts real ISOs (the folder PXECHAMP_ISOS) into DATA/custom/isos and boots them, each with as much RAM as
// PXEChamp says it needs. One machine at a time. What is on the screen at the end is for somebody to
// look at: e2e/out/TestISO-NAME-CARD-FIRMWARE.png.
//
//	PXECHAMP_ISOS=/var/tmp/pxechamp-isos go test -tags e2e -run 'TestISO/(arch|rocky)/e1000e/uefi' ./e2e
func TestISO(t *testing.T) {
	isos, _ := filepath.Glob(filepath.Join(os.Getenv("PXECHAMP_ISOS"), "*.iso"))
	if os.Getenv("PXECHAMP_ISOS") == "" || len(isos) == 0 {
		t.Skip("no ISOs: set PXECHAMP_ISOS to their folder")
	}
	n := newTestnet(t)
	data := n.path("data")
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", data).Run() })
	if err := os.MkdirAll(filepath.Join(data, "custom/isos"), 0o755); err != nil {
		t.Fatal(err)
	}
	isos = slices.DeleteFunc(isos, func(iso string) bool { return !runs(strings.TrimSuffix(filepath.Base(iso), ".iso")) })
	for _, iso := range isos {
		if err := os.Symlink(iso, filepath.Join(data, "custom/isos", filepath.Base(iso))); err != nil {
			t.Fatal(err)
		}
	}
	logs := n.server(build(t, n.dir), data)
	says := map[string]string{}
	for _, iso := range isos {
		file := filepath.Base(iso)
		says[file] = logs.wait(t, "a look into "+file, 5*time.Minute, func(l string) bool { return strings.Contains(l, "msg=iso ") && field(l, "file") == file })
		t.Log(says[file])
	}
	menu, err := exec.Command("sudo", "ip", "netns", "exec", ns+"-server", "curl", "-sf", "http://10.99.0.2:7930/boot.ipxe").Output()
	if err != nil {
		t.Fatalf("GET boot.ipxe: %v", err)
	}
	for _, iso := range isos {
		name := strings.TrimSuffix(filepath.Base(iso), ".iso")
		ram := regexp.MustCompile(`needs about (\d+) GB`).FindStringSubmatch(says[name+".iso"])
		gb := 2
		if ram != nil {
			gb, _ = strconv.Atoi(ram[1])
		} else if !strings.Contains(says[name+".iso"], "Starts like a CD") {
			continue // it says that it can not start
		}
		for _, card := range []string{"virtio-net-pci", "e1000e"} {
			for _, arch := range []string{"bios", "uefi"} {
				if !strings.Contains(says[name+".iso"], strings.ToUpper(arch)) {
					continue
				}
				t.Run(name+"/"+card+"/"+arch, func(t *testing.T) { n.bootISO(t, logs, string(menu), name, card, arch == "uefi", gb) })
			}
		}
	}
}

func (n *testnet) bootISO(t *testing.T, logs *logLines, menu, name, card string, uefi bool, gb int) {
	platform := map[bool]string{true: "efi", false: "pcbios"}[uefi]
	items := menuItems(menu, platform)
	at := slices.IndexFunc(items, func(i string) bool {
		return regexp.MustCompile("^iso-" + regexp.QuoteMeta(name) + "-[0-9a-f]{4}$").MatchString(i)
	})
	if at < 0 {
		t.Fatalf("%s is not in the %s menu: %v", name, platform, items)
	}
	_, section, windows := strings.Cut(menu, "\n:"+items[at]+"/setup\n") // a Windows has a submenu
	if !windows {
		_, section, _ = strings.Cut(menu, "\n:"+items[at]+"\n")
	}
	section, _, _ = strings.Cut(section, "\n:")
	files := regexp.MustCompile(`(?m)^(?:kernel|initrd) .*?http://10\.99\.0\.2(/files/\S+)`).FindAllStringSubmatch(section, -1)
	if !uefi && strings.Contains(section, "sanboot") { // a CD: what is there for UEFI is not loaded
		files = nil
	}
	start := time.Now()
	vm, ip := n.clientHW(t, uefi, gb<<10, card, "-cpu", "host", "-smp", "4")
	mine := func(l string) bool { return field(l, "ip") == ip && strings.Contains(l, "/files/") }
	t.Cleanup(func() {
		t.Logf("%d GB, screen %s\n%s", gb, n.screendump(t, vm, vm), logs.tail(12, mine))
	})
	logs.wait(t, "splash", 180*time.Second, fetched(ip, "/splash.png", "200"))
	time.Sleep(time.Second)
	n.sendkeys(t, vm, append(slices.Repeat([]string{"down"}, at-slices.Index(items, "local")), "ret")...)
	if windows {
		time.Sleep(time.Second)
		n.sendkeys(t, vm, "ret")
	}
	for _, f := range files { // iPXE under BIOS loads at 6-8 MB/s
		logs.wait(t, f[1], 10*time.Minute, fetched(ip, f[1], "200"))
	}
	// the system is there when it loads nothing any more and its screen has settled
	for loaded, since := -1, time.Now(); time.Since(since) < 40*time.Second; time.Sleep(2 * time.Second) {
		if now := logs.count(mine); now != loaded {
			loaded, since = now, time.Now()
		}
		if time.Since(start) > 15*time.Minute {
			t.Fatal("it loads for ever")
		}
	}
	still := 90 * time.Second
	if strings.Contains(strings.ToLower(name), "esxi") { // it shows the same line for minutes before its installer
		still = 5 * time.Minute
	}
	last, err := decode(n.screendump(t, vm, vm))
	for since, end := time.Now(), time.Now().Add(still+5*time.Minute); err == nil && time.Since(since) < still && time.Now().Before(end); time.Sleep(2 * time.Second) { // a memory test never stands still
		var img image.Image
		if img, err = decode(n.screendump(t, vm, vm)); err == nil && differ(img, last) {
			last, since = img, time.Now()
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("settled after %s", time.Since(start).Round(time.Second))
}
