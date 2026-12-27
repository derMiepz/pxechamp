//go:build windows

package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"regexp"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	queryProperty = 0x2d1400 // IOCTL_STORAGE_QUERY_PROPERTY
	getGeometry   = 0x700a0  // IOCTL_DISK_GET_DRIVE_GEOMETRY_EX
	getLayout     = 0x70050  // IOCTL_DISK_GET_DRIVE_LAYOUT_EX
	busUSB        = 7
)

var (
	le      = binary.LittleEndian
	nvmeEnd = regexp.MustCompile(` *_[0-9A-F]{8}\.$`) // what Windows puts behind the serial number of an NVMe disk
)

// disks lists the disks as readDisks in install.go takes them: "Disk N|bytes|model|serial number", and a line with a
// tab for each partition. N is the DiskID of an answer file. Without USB: Windows does not install itself there.
func disks() string {
	var out strings.Builder
	for n := range 64 {
		name, _ := windows.UTF16PtrFromString(fmt.Sprintf(`\\.\PhysicalDrive%d`, n))
		h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
		if err != nil {
			continue
		}
		out.WriteString(disk(h, n))
		windows.CloseHandle(h)
	}
	return out.String()
}

func disk(h windows.Handle, n int) string {
	ask := func(code uint32, in []byte) []byte {
		b, got, at := make([]byte, 32<<10), uint32(0), (*byte)(nil)
		if len(in) > 0 {
			at = &in[0]
		}
		if windows.DeviceIoControl(h, code, at, uint32(len(in)), &b[0], uint32(len(b)), &got, nil) != nil {
			return nil
		}
		return b[:got]
	}
	about, geometry := ask(queryProperty, make([]byte, 12)), ask(getGeometry, nil)
	if len(about) < 32 || len(geometry) < 32 || le.Uint32(about[28:]) == busUSB {
		return ""
	}
	text := func(at int) string {
		from := int(le.Uint32(about[at:]))
		if from == 0 || from >= len(about) {
			return ""
		}
		s, _, _ := bytes.Cut(about[from:], []byte{0})
		return clean(string(s))
	}
	out := fmt.Sprintf("Disk %d|%d|%s|%s\n", n, le.Uint64(geometry[24:]), strings.TrimSpace(text(12)+" "+text(16)), nvmeEnd.ReplaceAllString(text(24), ""))
	layout, parts := ask(getLayout, nil), 0
	for at := 48; len(layout) >= at+144 && parts < int(le.Uint32(layout[4:])); at += 144 {
		p, kind := layout[at:at+144], ""
		parts++
		switch le.Uint32(p) {
		case 0: // MBR
			if p[32] == 0 {
				continue
			}
			kind = map[byte]string{0x07: "NTFS", 0x0b: "FAT32", 0x0c: "FAT32", 0x82: "Linux swap", 0x83: "Linux"}[p[32]]
		case 1:
			kind = clean(windows.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(&p[72])), 36)))
		}
		out += strings.TrimRight(fmt.Sprintf("\tPartition %d %s %s", le.Uint32(p[24:]), size(le.Uint64(p[16:])), kind), " ") + "\n"
	}
	if !strings.Contains(out, "\t") {
		b, got := make([]byte, 1<<20), uint32(0)
		err := windows.ReadFile(h, b, &got, nil)
		if len(b[:got]) > 512 {
			clear(b[440:446]) // Windows gives an empty disk a signature
			clear(b[510:512])
		}
		if err != nil || len(bytes.Trim(b[:got], "\x00")) > 0 {
			out += "\tunknown data\n"
		}
	}
	return out
}

func clean(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < ' ' || r == '|' || r == 0x7f {
			return -1
		}
		return r
	}, s))
}

func size(n uint64) string {
	if n >= 1e9 {
		return fmt.Sprintf("%d GB", (n+5e8)/1e9)
	}
	return fmt.Sprintf("%d MB", (n+5e5)/1e6)
}
