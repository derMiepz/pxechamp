//go:build dev

package server

import (
	"fmt"
	"net/http"
	"time"
)

// fakeMakers start the MACs of the fake clients: Proxmox, Lenovo, Intel, Realtek, none (locally
// administered), a long name, QEMU.
var fakeMakers = [fakeClients]string{"bc:24:11", "00:12:fe", "00:1b:21", "00:e0:4c", "02:fa:ce", "00:14:a4", "52:54:00"}

// fakeMAC is the MAC of fake client i.
func fakeMAC(i int) string { return fmt.Sprintf("%s:fa:ce:%02x", fakeMakers[i], i) }

// fakeRow are more machines, for the search and Select.
var fakeRow = []string{"lab-1", "lab-2", "lab-3", "lab-4", "lab-5", "lab-6", "lab-7", "lab-8", "office-1", "office-2", "office-3", "office-4", "reception", "workshop"}

func fakeRowMAC(i int) string { return fmt.Sprintf("00:12:fe:fa:cf:%02x", i) }

const (
	fakeClients = 7
	clonezilla  = "Clonezilla 3.3.0-33"
)

func (app *webApp) countFakeClients() int {
	app.clients.mu.Lock()
	defer app.clients.mu.Unlock()
	n := 0
	for i := range fakeClients {
		if app.clients.byMAC[fakeMAC(i)] != nil {
			n++
		}
	}
	for i := range fakeRow {
		if app.clients.byMAC[fakeRowMAC(i)] != nil {
			n++
		}
	}
	return n
}

func (app *webApp) dropFakeClients() {
	app.clients.mu.Lock()
	defer app.clients.mu.Unlock()
	for i := range fakeClients {
		app.clients.drop(fakeMAC(i))
	}
	for i := range fakeRow {
		app.clients.drop(fakeRowMAC(i))
	}
}

// addFakeClients puts one machine per state of the clients page into the list; the last one
// boots right now, step by step.
func (app *webApp) addFakeClients() {
	app.dropFakeClients()
	cs, now := app.clients, time.Now()
	cs.mu.Lock()
	defer cs.mu.Unlock()
	const local = "Boot from local disk"
	for i, f := range []struct {
		client
		ago time.Duration
	}{
		{client{Hostname: "proxmox-test", IP: "192.168.1.71", Arch: "efi", LastEntry: "Debian Trixie 13.8", LastResult: "loaded"}, 25 * time.Minute},
		{client{Hostname: "old-thinkpad", profile: profile{Name: "Laptop in the attic", Notes: "Battery is dead", MACs: []string{"00:12:fe:fa:ce:99"}}, Model: "Lenovo ThinkPad T430", Serial: "R9FAKE01", IP: "192.168.1.80", Arch: "bios", LastEntry: clonezilla, LastResult: "broken", LastReason: "initrd.img: 12.4 MiB of 78.0 MiB"}, 3 * time.Hour},
		{client{Hostname: "nas", Model: "HPE ProLiant MicroServer Gen10 Plus", Serial: "CZFAKE0002", IP: "192.168.1.20", Arch: "efi", LastEntry: local, Next: "netinfo", profile: fakeProfile(now), hwTest: &hwTest{State: "running", At: now, Minutes: 480, Seconds: 9900, Temp: 71, Hottest: 78,
			Failures: []string{}, Warnings: []string{"The disk has bad sectors, so back it up: sda."}, Disks: []hwDisk{{"warn", "sda", "WDC WD40EFRX-68N3", "36 °C, 12 bad sectors, 31044 h"}, {"ok", "nvme0n1", "Samsung SSD 980 1", "41 °C, 3 % used, 8120 h"}}}}, 50 * time.Hour},
		{client{Model: "Dell OptiPlex 7050", Serial: "FAKE003", IP: "192.168.1.33", Arch: "bios", LastEntry: clonezilla, LastResult: "skipped", LastReason: "Clonezilla is not downloaded yet", Next: "uefi-shell", profile: profile{Tests: fakeTests(now)}, hwTest: &hwTest{State: "failed", At: now.Add(-20 * time.Hour), Minutes: 20, Seconds: 1203,
			Failures: []string{"The test found 3 errors: wrong data from the RAM or the CPU."}, Warnings: []string{}, Disks: []hwDisk{{"", "sda", "QEMU HARDDISK", ""}}}}, 20 * time.Hour},
		{client{Arch: "efi"}, 5 * time.Minute},
		{client{Hostname: "a-very-long-hostname-somebody-gave-this-machine-years-ago.example.org", Model: "Lenovo ThinkCentre M720q", Serial: "PCFAKE04", IP: "192.168.200.200", Arch: "efi", LastEntry: local}, 40 * 24 * time.Hour},
		{client{Hostname: "booting-now", Model: "Gigabyte B450M DS3H", IP: "192.0.2.7", Arch: "efi"}, 0},
	} {
		c := f.client
		c.MAC, c.LastSeen = fakeMAC(i), now.Add(-f.ago).Unix()
		if c.LastEntry != "" {
			c.LastAt = c.LastSeen
		}
		cs.byMAC[c.MAC] = &c
		if c.LastEntry != local && i < fakeClients-1 {
			fakeLog(cs, &c)
		}
		cs.changed(c.MAC)
	}
	for i, name := range fakeRow {
		c := &client{Hostname: name, Model: "Lenovo ThinkCentre M720q", IP: fmt.Sprintf("192.168.1.%d", 101+i), Arch: "efi", LastEntry: local, MAC: fakeRowMAC(i)}
		c.LastSeen = now.Add(-time.Duration(i+2) * 6 * time.Hour).Unix()
		c.LastAt = c.LastSeen
		cs.byMAC[c.MAC] = c
		cs.changed(c.MAC)
	}
	go app.fakeBoot(fakeMAC(fakeClients - 1))
}

func fakeTests(now time.Time) []*hwTest {
	test := func(days int, state string, hottest int, warnings ...string) *hwTest {
		return &hwTest{State: state, At: now.AddDate(0, 0, -days), Minutes: 20, Seconds: 1200, Hottest: hottest, Failures: []string{}, Warnings: append([]string{}, warnings...), Disks: []hwDisk{{"", "sda", "QEMU HARDDISK", ""}}}
	}
	return []*hwTest{test(12, "warnings", 81, "The CPU got too hot and slowed itself down: check the cooling."), test(90, "passed", 72)}
}

func fakeProfile(now time.Time) profile {
	ago := func(days int) int64 { return now.AddDate(0, 0, -days).Unix() }
	return profile{
		Boots:     []bootedImage{{"Quick install", "installed", ago(3)}, {"Debian Trixie 13.8 · Rescue mode", "loaded", ago(9)}, {clonezilla, "broken", ago(30)}},
		Installed: &installedOS{System: "Debian 13", Hostname: "nas", At: ago(3)},
		Disks:     &knownDisks{ago(1), []installDisk{{"nvme0n1", 1000204886016, "Samsung SSD 980 1TB nvme", "S649FAKE1", []string{"nvme0n1p1 512M vfat", "nvme0n1p2 931G ext4 root"}, []string{"002538B9115B01AA"}}, {"sda", 4000787030016, "WDC WD40EFRX-68N sata", "WD-FAKE2", nil, nil}}},
		Hardware: &hardware{ago(1), []hardwareRow{{"CPU", "Intel(R) Xeon(R) E-2224 CPU @ 3.40GHz, 4 cores, 4 threads"}, {"RAM", "32 GB, 2 of 4 slots used"},
			{"RAM slots", "PROC 1 DIMM 1: 16 GB DDR4 2666 MT/s, HPE 879507-B21"}, {"RAM slots", "PROC 1 DIMM 2: empty"}, {"RAM slots", "PROC 1 DIMM 3: 16 GB DDR4 2666 MT/s, HPE 879507-B21"}, {"RAM slots", "PROC 1 DIMM 4: empty"},
			{"Disks", "nvme0n1: 1.0 TB Samsung SSD 980 1TB"}, {"Disks", "sda: 4.0 TB WDC WD40EFRX-68N32N0, hard disk"}, {"Graphics", "Matrox Electronics Systems Ltd. MGA G200eH3"},
			{"Network", "eno1: 00:1b:21:fa:ce:02 Intel Corporation I350 Gigabit Network Connection"}, {"Mainboard", "HPE ProLiant MicroServer Gen10 Plus"}, {"BIOS", "U48, 2024-02-01"}, {"Secure Boot", "off"}, {"TPM", "2.0"}}},
	}
}

// fakeLog is the log of the boot c had last.
func fakeLog(cs *clients, c *client) {
	arch, file := "UEFI", "snponly.efi"
	if c.Arch == "bios" {
		arch, file = "BIOS", "undionly.kpxe"
	}
	cs.note(c, "DHCP", arch+" firmware asked for a boot file: "+file, false)
	cs.note(c, "TFTP", file+" sent, 276 KiB in 180ms", false)
	if c.LastEntry != "" { // else Secure Boot stopped it here
		cs.note(c, "DHCP", "iPXE asked for a boot file: boot.ipxe", false)
		cs.note(c, "MENU", "Menu loaded", false)
	}
	switch c.LastResult {
	case "skipped":
		cs.note(c, "MENU", "Next boot skipped: "+c.LastEntry+" is not downloaded yet", true)
		cs.note(c, "MENU", "Menu choice: Boot from local disk", false)
	case "loaded", "broken":
		cs.note(c, "MENU", "Menu choice: "+c.LastEntry, false)
		cs.note(c, "HTTP", "vmlinuz sent, 11.6 MiB in 400ms", false)
		if c.LastResult == "broken" {
			cs.note(c, "HTTP", "initrd.img stopped at 12.4 MiB of 78.0 MiB", true)
		} else {
			cs.note(c, "HTTP", "initrd.img sent, 78.0 MiB in 1.2s", false)
		}
	}
	for i, l := range c.log {
		l.At = time.Unix(c.LastSeen, 0).Add(time.Duration(i-len(c.log)) * 2 * time.Second)
	}
}

// fakeBoot is what the clients page sees of a real boot.
func (app *webApp) fakeBoot(mac string) {
	cs := app.clients
	step := func(f func(c *client)) {
		time.Sleep(2500 * time.Millisecond)
		cs.mu.Lock()
		defer cs.mu.Unlock()
		if c := cs.byMAC[mac]; c != nil {
			f(c)
		}
	}
	step(func(c *client) {
		cs.uses(c, "192.0.2.7")
		cs.note(c, "DHCP", "UEFI firmware asked for a boot file: snponly.efi", false)
	})
	cs.sending("192.0.2.7", "TFTP", "snponly.efi", 276<<10, false)(276 << 10)
	step(func(c *client) {
		cs.note(c, "DHCP", "iPXE asked for a boot file: boot.ipxe", false)
		cs.note(c, "MENU", "Menu loaded", false)
	})
	step(func(c *client) {
		cs.note(c, "MENU", "Menu choice: SystemRescue 13.04", false)
		cs.starts(c, target{label: "SystemRescue 13.04", files: []string{"fake/vmlinuz", "fake/sysresccd.img"}})
	})
	for file, size := range map[string]int64{"fake/vmlinuz": 14 << 20, "fake/sysresccd.img": 61 << 20} {
		done := cs.sending("192.0.2.7", "HTTP", file, size, false)
		time.Sleep(2 * time.Second)
		done(size)
		cs.served("192.0.2.7", file, size, size)
	}
}

func (app *webApp) registerDevClients(api *http.ServeMux) {
	do := func(f func()) http.HandlerFunc {
		return app.auth.protect(func(w http.ResponseWriter, r *http.Request) {
			f()
			w.WriteHeader(http.StatusNoContent)
		})
	}
	api.HandleFunc("POST /api/dev/clients", do(app.addFakeClients))
	api.HandleFunc("DELETE /api/dev/clients", do(app.dropFakeClients))
}
