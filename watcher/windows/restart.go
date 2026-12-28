//go:build windows

package main

import (
	"os/exec"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const efiGlobal = "{8BE4DF61-93CA-11D2-AA0D-00E098032B8C}"

var (
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	ntdll    = windows.NewLazySystemDLL("ntdll.dll")
)

// bootNext makes the firmware start next what it has started now: the network. It returns what decides after the
// restart, as boot_next in watcher.c. BIOS knows no such thing.
func bootNext() string {
	privilege(22) // SeSystemEnvironmentPrivilege
	name := func(s string) uintptr { return uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(s))) }
	var entry uint16
	at := uintptr(unsafe.Pointer(&entry))
	if n, _, _ := kernel32.NewProc("GetFirmwareEnvironmentVariableW").Call(name("BootCurrent"), name(efiGlobal), at, 2); n != 2 {
		return "order"
	}
	if ok, _, _ := kernel32.NewProc("SetFirmwareEnvironmentVariableW").Call(name("BootNext"), name(efiGlobal), at, 2); ok == 0 {
		return "order"
	}
	return "network"
}

func privilege(n uintptr) {
	var had uint8
	ntdll.NewProc("RtlAdjustPrivilege").Call(n, 1, 0, uintptr(unsafe.Pointer(&had)))
}

// restart restarts the machine at once, also while setup.exe runs: the kernel writes what is in its cache and asks no program.
func restart() {
	time.Sleep(500 * time.Millisecond) // the answer is on its way
	privilege(19)                      // SeShutdownPrivilege
	ntdll.NewProc("NtShutdownSystem").Call(1)
	exec.Command("wpeutil", "reboot").Run()
}
