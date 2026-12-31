package server

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
)

var le = binary.LittleEndian

// isoCD is how an ISO without a rule starts: like a CD, as a disk that iPXE reads over the network
// (sanboot). The arguments of sanboot for each firmware, "" = it can't start there.
type isoCD struct {
	BIOS string `json:"bios"`
	UEFI string `json:"uefi"`
}

// isoImage is the name under which the boot image of an ISO is served. A CD pretends to be a floppy or a
// hard disk with it, which iPXE does not do: it gets the image as a disk of its own.
const isoImage = "medium.img"

func (c *isoCD) arch() (arch []string) {
	if c.BIOS != "" {
		arch = append(arch, "bios")
	}
	if c.UEFI != "" {
		arch = append(arch, "efi")
	}
	return arch
}

// script starts it. console: see entries/freebsd. A program for UEFI can end, then the menu is back.
func (c *isoCD) script() string {
	s := "console ||\n"
	if c.BIOS != "" {
		s += "iseq ${platform} pcbios && sanboot " + c.BIOS + " ||\n"
	}
	if c.UEFI != "" {
		s += "iseq ${platform} efi && sanboot " + c.UEFI + " && goto menu ||\n"
	}
	return s + "goto failed\n"
}

// isoFloppies are the sizes of the floppies that a CD can pretend to be, by the media type of El Torito.
var isoFloppies = map[byte]int64{1: 1200 << 10, 2: 1440 << 10, 3: 2880 << 10}

// readCD reads the boot catalog of an ISO (El Torito) as iPXE does: BIOS starts the first entry, UEFI any
// with \EFI\BOOT\BOOTX64.EFI in its image. image is what isoImage serves, if there is one.
func readCD(r io.ReaderAt, size int64) (cd *isoCD, image *io.SectionReader, err error) {
	b := make([]byte, isoSector)
	if _, err := r.ReadAt(b, 17*isoSector); err != nil || !bytes.HasPrefix(b, []byte("\x00CD001\x01EL TORITO SPECIFICATION")) {
		return nil, nil, errors.New("it is no boot CD")
	}
	if _, err := r.ReadAt(b, int64(le.Uint32(b[71:]))*isoSector); err != nil || b[0] != 1 || le.Uint16(b[30:]) != 0xaa55 {
		return nil, nil, errors.New("its boot catalog can't be read")
	}
	cd = &isoCD{}
	platform, arm := b[1], false
	for n := 32; n < len(b); n += 32 {
		e := b[n : n+32]
		at := int64(le.Uint32(e[8:])) * isoSector
		if e[0] != 0x88 || at == 0 || at >= size { // a header, an extension, or it does not start
			continue
		}
		first, media, file := n == 32 && platform == 0, e[1]&15, ""
		switch {
		case e[1] == 0:
			file = isoMedium
		case n == 32 && media <= 4:
			if image = readCDImage(r, at, size, media); image != nil {
				file = isoImage
			}
		}
		if file == "" {
			continue
		}
		if first && media != 0 && media < 4 {
			cd.BIOS = "--drive 0x00 {{.URL}}/" + file
		} else if first && (media == 4 || le.Uint16(e[6:]) > 0) {
			cd.BIOS = "--drive 0x80 {{.URL}}/" + file // before the disks of the machine: the CD driver of DOS takes the first
		}
		if media == 4 && diskHasEFI(image) || media == 0 && fatHas(io.NewSectionReader(r, at, size-at), "EFI", "BOOT", "BOOTX64.EFI") {
			cd.UEFI = "{{.URL}}/" + file
		}
		arm = arm || media == 0 && fatHas(io.NewSectionReader(r, at, size-at), "EFI", "BOOT", "BOOTAA64.EFI")
	}
	if len(cd.arch()) == 0 && arm {
		return nil, nil, errARM
	}
	if len(cd.arch()) == 0 {
		return nil, nil, errors.New("its boot program is neither for BIOS nor for 64-bit UEFI")
	}
	return cd, image, nil
}

// readCDImage returns the floppy or hard disk at the place at, nil when it is none that starts.
func readCDImage(r io.ReaderAt, at, size int64, media byte) *io.SectionReader {
	b := make([]byte, 512)
	if _, err := r.ReadAt(b, at); err != nil || le.Uint16(b[510:]) != 0xaa55 {
		return nil
	}
	n := isoFloppies[media]
	for _, p := range partitions(b) { // the catalog does not say how large a hard disk is
		if media == 4 {
			n = max(n, p[0]+p[1])
		}
	}
	if n == 0 || at+n > size {
		return nil
	}
	return io.NewSectionReader(r, at, n)
}

// partitions returns the start and the size of those in a master boot record.
func partitions(mbr []byte) (list [][2]int64) {
	for p := mbr[446:510]; len(p) > 0; p = p[16:] {
		if p[4] != 0 {
			list = append(list, [2]int64{int64(le.Uint32(p[8:])) * 512, int64(le.Uint32(p[12:])) * 512})
		}
	}
	return list
}

func diskHasEFI(disk *io.SectionReader) bool {
	b := make([]byte, 512)
	if _, err := disk.ReadAt(b, 0); err != nil {
		return false
	}
	for _, p := range partitions(b) {
		if fatHas(io.NewSectionReader(disk, p[0], p[1]), "EFI", "BOOT", "BOOTX64.EFI") {
			return true
		}
	}
	return false
}

// fatHas tells whether there is a file in a FAT file system, by its short names. More of FAT is not needed.
func fatHas(r io.ReaderAt, names ...string) bool {
	b := make([]byte, 512)
	if _, err := r.ReadAt(b, 0); err != nil || le.Uint16(b[510:]) != 0xaa55 {
		return false
	}
	sector, cluster := int64(le.Uint16(b[11:])), int64(b[13])*int64(le.Uint16(b[11:]))
	fat := int64(le.Uint16(b[14:])) * sector
	fatSize, sectors := int64(le.Uint16(b[22:])), int64(le.Uint16(b[19:]))
	if fatSize == 0 {
		fatSize = int64(le.Uint32(b[36:]))
	}
	if sectors == 0 {
		sectors = int64(le.Uint32(b[32:]))
	}
	rootSize := int64(le.Uint16(b[17:])) * 32
	root := fat + int64(b[16])*fatSize*sector
	if sector < 512 || sector > 4096 || cluster == 0 {
		return false
	}
	data := root + (rootSize+sector-1)/sector*sector
	clusters := (sectors*sector - data) / cluster
	next := func(n int64) int64 { // the cluster after n, 0 = it was the last one
		b := make([]byte, 4)
		at, end := n*4, int64(0xffffff7)
		if clusters < 4085 {
			at, end = n+n/2, 0xff7
		} else if clusters < 65525 {
			at, end = n*2, 0xfff7
		}
		if _, err := r.ReadAt(b, fat+at); err != nil {
			return 0
		}
		v := int64(le.Uint32(b))
		if clusters < 4085 && n&1 == 1 {
			v >>= 4
		}
		if v &= end | 0xf; v >= end || v < 2 {
			return 0
		}
		return v
	}
	read := func(at, size int64) []byte {
		b := make([]byte, size)
		if _, err := r.ReadAt(b, at); err != nil {
			return nil
		}
		return b
	}
	var dir []byte
	if rootSize > 0 {
		dir = read(root, rootSize)
	}
	n := int64(0)
	if rootSize == 0 {
		n = int64(le.Uint32(b[44:]))
	}
	for i, name := range names {
		for hops := 0; n >= 2 && hops < 256 && len(dir) < 1<<20; hops++ {
			dir = append(dir, read(data+(n-2)*cluster, cluster)...)
			n = next(n)
		}
		base, ext, _ := strings.Cut(name, ".")
		short, found := fmt.Appendf(nil, "%-8s%-3s", base, ext), false
		for ; len(dir) >= 32 && dir[0] != 0 && !found; dir = dir[32:] {
			if found = bytes.Equal(dir[:11], short) && dir[11]&8 == 0 && (dir[11]&16 != 0) == (i < len(names)-1); found {
				n = int64(le.Uint16(dir[26:])) | int64(le.Uint16(dir[20:]))<<16
			}
		}
		if !found {
			return false
		}
		dir = nil
	}
	return true
}
