//go:build e2e

package e2e

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestUEFIShell starts the UEFI Shell with files of the custom folder: startup.nsh runs by itself,
// starts a program (the shell again) and copies a file to the EFI partition of an empty disk.
// Then exit goes back to the menu. The disk is fs2: fs1 belongs to our own iPXE, which the signed one started.
func TestUEFIShell(t *testing.T) {
	n := newTestnet(t)
	disk := n.path("disk")
	if err := os.WriteFile(disk, efiDisk(), 0o644); err != nil {
		t.Fatal(err)
	}

	logs, _ := n.withImages(t)
	dir := n.path("data/custom/uefi-shell")
	sudo(t, "mkdir", "-p", dir)
	sudo(t, "cp", "../entries/uefi-shell/shellx64.efi", filepath.Join(dir, "TOOL.efi"))
	const note = "hello from the custom folder"
	for name, text := range map[string]string{
		"gone.bin":    "",
		"note.txt":    note + "\r\n",
		"startup.nsh": "fs0:\r\nls\r\ntype note.txt\r\nTOOL.efi -nostartup -nomap -noversion -exit cp note.txt fs2:\\ran.txt\r\ncp note.txt fs2:\\copy.txt\r\nmap -r\r\n",
	} {
		if err := os.WriteFile(n.path(name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		sudo(t, "cp", n.path(name), dir)
	}
	const vm = "TestUEFIShell"
	_, ip := n.client(t, true, 1024, "-drive", "file="+disk+",format=raw,if=virtio")
	logs.wait(t, "splash", 180*time.Second, fetched(ip, "/splash.png", "200"))
	time.Sleep(time.Second)
	sudo(t, "rm", filepath.Join(dir, "gone.bin"))    // the menu has it already
	n.sendkeys(t, vm, "down", "down", "down", "ret") // local, start-system, netinfo, uefi-shell
	logs.wait(t, "gone.bin", 60*time.Second, fetched(ip, "/custom/uefi-shell/gone.bin", "404"))
	time.Sleep(time.Second)
	t.Logf("a file is missing: %s", n.screendump(t, vm, vm+"-missing"))
	for _, f := range []string{"/custom/uefi-shell/note.txt", "/custom/uefi-shell/startup.nsh", "/custom/uefi-shell/TOOL.efi", "/files/uefi-shell/shellx64.efi"} {
		logs.wait(t, f, 60*time.Second, fetched(ip, f, "200"))
	}
	time.Sleep(15 * time.Second)
	t.Logf("shell: %s", n.screendump(t, vm, vm))
	if b, err := os.ReadFile(disk); err != nil || bytes.Count(b, []byte(note)) != 2 {
		t.Errorf("want two copies on the disk, of startup.nsh and of the program: %v", err)
	}
	n.sendkeys(t, vm, append(typed("exit"), "ret")...)
	logs.waitN(t, "the menu again", 2, 20*time.Second, fetched(ip, "/splash.png", "200"))
	time.Sleep(time.Second)
	n.sendkeys(t, vm, "x")
	png := n.screendump(t, vm, vm+"-exit")
	if err := splashShown(png); err != nil {
		t.Errorf("%s: %v", png, err)
	}
	n.watch()
}

// efiDisk returns a disk with one empty EFI partition: an MBR with the type EF, and FAT16.
func efiDisk() []byte {
	const start, sectors, perFAT = 2048, 65536, 128
	disk := make([]byte, (start+sectors)*512)
	le := binary.LittleEndian
	disk[446+4] = 0xef
	le.PutUint32(disk[446+8:], start)
	le.PutUint32(disk[446+12:], sectors)
	copy(disk[510:], "\x55\xaa")
	fat := disk[start*512:]
	copy(fat, "\xeb\x3c\x90MSWIN4.1")
	le.PutUint16(fat[11:], 512) // bytes per sector
	fat[13] = 2                 // sectors per cluster
	le.PutUint16(fat[14:], 1)   // the boot sector
	fat[16] = 2                 // FATs
	le.PutUint16(fat[17:], 512) // files in the root folder
	fat[21] = 0xf8              // a hard disk
	le.PutUint16(fat[22:], perFAT)
	le.PutUint32(fat[28:], start)
	le.PutUint32(fat[32:], sectors)
	fat[38] = 0x29
	copy(fat[43:], "EFI        FAT16   ")
	copy(fat[510:], "\x55\xaa")
	for i := range 2 {
		copy(fat[(1+i*perFAT)*512:], "\xf8\xff\xff\xff")
	}
	return disk
}
