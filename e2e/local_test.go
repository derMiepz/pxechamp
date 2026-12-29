//go:build e2e

package e2e

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestLocalBoot leaves the menu alone, with the network first in the boot order and a disk
// second: after the timeout the disk has to boot. A program on it writes "disk" to the
// debug port of QEMU.
func TestLocalBoot(t *testing.T) {
	n := newTestnet(t)
	t.Cleanup(func() { sudo(t, "rm", "-rf", n.path("data")) })
	logs := n.server(build(t, n.dir), n.path("data"))
	esp := filepath.Join(n.path("esp"), "EFI", "BOOT")
	os.MkdirAll(esp, 0o755)
	for file, body := range map[string][]byte{n.path("mbr"): mbr(), filepath.Join(esp, "BOOTX64.EFI"): efiApp()} {
		if err := os.WriteFile(file, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("clients", func(t *testing.T) {
		for arch, disk := range map[string]string{"bios": n.path("mbr"), "uefi": "fat:" + n.path("esp")} {
			t.Run(arch, func(t *testing.T) {
				t.Parallel()
				out := n.path(arch + ".debug")
				vm, ip := n.client(t, arch == "uefi", 512,
					"-drive", "if=none,id=disk,format=raw,readonly=on,file="+disk, "-device", "virtio-blk-pci,drive=disk,bootindex=2",
					"-debugcon", "file:"+out, "-global", "isa-debugcon.iobase=0xe9")
				logs.wait(t, "splash", 120*time.Second, fetched(ip, "/splash.png", "200"))
				for range 240 { // OVMF tries PXE over IPv6 and HTTP boot before the disk
					if b, _ := os.ReadFile(out); string(b) == "disk" {
						return
					}
					time.Sleep(time.Second)
				}
				t.Errorf("the disk did not boot: %s", n.screendump(t, vm, vm))
			})
		}
	})
}

// TestLocalBootCard: with BIOS, the iPXE of a network card without the command console, like that of QEMU itself and
// of Fedora, loads ours. When ours ends the disk has to boot: after the countdown, and after an image that did not
// start. The card of Debian shows our menu itself; PXECHAMP_E2E_ROM is the file of another one for e1000e.
func TestLocalBootCard(t *testing.T) {
	n := newTestnet(t)
	data := n.path("data")
	t.Cleanup(func() { sudo(t, "rm", "-rf", data) })
	brokenPlugin(t, data)
	logs, api := n.loggedIn(build(t, n.dir), data)
	api(t, "PUT", "/entries/broken", `{"enabled":true}`)
	if err := os.WriteFile(n.path("mbr"), mbr(), 0o644); err != nil {
		t.Fatal(err)
	}
	nic := "e1000e"
	if rom := os.Getenv("PXECHAMP_E2E_ROM"); rom != "" {
		nic += ",romfile=" + rom
	}
	ours := func(l string) bool { return strings.Contains(l, "msg=tftp file=undionly.kpxe ") }
	for _, first := range []string{"countdown", "failed"} {
		t.Run(first, func(t *testing.T) {
			out, sent := n.path(first+".debug"), logs.count(ours)
			vm, ip := n.clientHW(t, false, 512, nic,
				"-drive", "if=none,id=disk,format=raw,readonly=on,file="+n.path("mbr"), "-device", "virtio-blk-pci,drive=disk,bootindex=2",
				"-debugcon", "file:"+out, "-global", "isa-debugcon.iobase=0xe9")
			logs.wait(t, "menu", 120*time.Second, fetched(ip, "/client/next", "200"))
			if logs.count(ours) == sent {
				t.Skip("the iPXE of this card shows our menu itself")
			}
			if first == "failed" {
				api(t, "PUT", fmt.Sprintf("/v1/machines/52:54:00:99:00:%02x", macs.Load()), `{"next":"broken"}`)
				n.monitor(t, vm, "system_reset")
				logs.wait(t, "failed", 120*time.Second, fetched(ip, "/client/failed", "200"))
				time.Sleep(2 * time.Second)
				n.sendkeys(t, vm, "ret") // back to the menu
			}
			for start := time.Now(); time.Since(start) < 60*time.Second; time.Sleep(time.Second) {
				if b, _ := os.ReadFile(out); string(b) == "disk" {
					return
				}
			}
			t.Errorf("the disk did not boot: %s", n.screendump(t, vm, vm))
		})
	}
}

// say is x86 code that writes "disk" to port 0xe9 and halts; it runs in 16 and 64 bit mode.
func say() []byte {
	var code []byte
	for _, c := range "disk" {
		code = append(code, 0xb0, byte(c), 0xe6, 0xe9) // mov al, c; out 0xe9, al
	}
	return append(code, 0xf4, 0xeb, 0xfd) // hlt; jmp back to it
}

// mbr is a boot sector that runs say.
func mbr() []byte {
	b := make([]byte, 1<<20)
	copy(b, say())
	b[510], b[511] = 0x55, 0xaa
	return b
}

// efiApp is the smallest UEFI program that runs say: headers and one section.
func efiApp() []byte {
	const page, headers = 0x1000, 0x200
	le := binary.LittleEndian
	b := []byte("MZ")
	b = append(b, make([]byte, 58)...)
	b = le.AppendUint32(b, 64) // where the PE header is
	b = append(b, "PE\x00\x00"...)
	var w bytes.Buffer
	binary.Write(&w, le, struct { // file header
		Machine, Sections             uint16
		Time, Symbols, SymbolCount    uint32
		OptionalSize, Characteristics uint16
	}{Machine: 0x8664, Sections: 1, OptionalSize: 240, Characteristics: 0x22})
	binary.Write(&w, le, struct { // optional header, PE32+
		Magic, Linker                    uint16
		Code, Data, BSS, Entry, CodeBase uint32
		ImageBase                        uint64
		SectionAlign, FileAlign          uint32
		Versions                         [4]uint32
		ImageSize, HeaderSize, Checksum  uint32
		Subsystem, DLL                   uint16
		StackHeap                        [4]uint64
		LoaderFlags, Directories         uint32
		Directory                        [16]uint64
	}{Magic: 0x20b, Code: headers, Entry: page, CodeBase: page, SectionAlign: page, FileAlign: headers,
		ImageSize: 2 * page, HeaderSize: headers, Subsystem: 10, Directories: 16})
	binary.Write(&w, le, struct { // section
		Name                                     [8]byte
		VirtualSize, Address, RawSize, RawOffset uint32
		Relocs, Lines, Counts, Characteristics   uint32
	}{Name: [8]byte{'.', 't', 'e', 'x', 't'}, VirtualSize: page, Address: page, RawSize: headers, RawOffset: headers, Characteristics: 0x60000020})
	b = append(b, w.Bytes()...)
	b = append(b, make([]byte, headers-len(b))...)
	b = append(b, say()...)
	return append(b, make([]byte, 2*headers-len(b))...)
}
