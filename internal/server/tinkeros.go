package server

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
)

// The ISO of TinkerOS for memdisk has a second one inside, between two marks. Its kernel looks for the marks in the RAM
// and copies all files between them into a RAM drive. Its file system is RedSea: blocks of 512 bytes, each file in one
// piece, and entries of 64 bytes in the folders. So more files go behind the last one.

const (
	redSeaBlock = 512
	redSeaBoot  = 88 * redSeaBlock // the boot block, with the size and the root folder
	redSeaDir   = 0x810
	redSeaFile  = 0x800
)

// doomOnce runs at the start, in place of the file of TinkerOS. That one asks whether to install, which can erase the
// disk: it comes only without Doom, never right after the game.
const doomOnce = `"\nPlay Doom ";
if (YorN) {
  FramePtrAdd("USE_IWAD","freedoom1.wad");
  Cd("::/TOOM");
  ExeFile("SinglePlayer");
} else
  ExeFile("::/Once0");
`

// notDoom are files of TOOM that stay away. The data comes from Freedoom, as that of Doom is not free.
var notDoom = []string{"doom1.wad", "Install.HC", "README.md", "TITLEPICTOOM.png"}

type redSea struct{ iso []byte }

// add puts b behind the last file and returns its block.
func (r *redSea) add(b []byte) uint64 {
	at := len(r.iso)
	r.iso = append(append(r.iso, b...), make([]byte, -len(b)&(redSeaBlock-1))...)
	return uint64(at / redSeaBlock)
}

func redSeaEntry(attr uint16, name string, block, size uint64) []byte {
	b := binary.LittleEndian.AppendUint16(nil, attr)
	b = append(append(b, name...), make([]byte, 38-len(name))...)
	return append(binary.LittleEndian.AppendUint64(binary.LittleEndian.AppendUint64(b, block), size), make([]byte, 8)...)
}

// folder adds dir of fsys and returns its entry for the folder in block parent.
func (r *redSea) folder(fsys fs.FS, dir, name string, parent uint64) ([]byte, error) {
	files, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, err
	}
	block := r.add(make([]byte, (len(files)+3)*64)) // with itself, the parent and an empty one as the end
	size := uint64(len(r.iso)) - block*redSeaBlock
	self := redSeaEntry(redSeaDir, name, block, size)
	list := slices.Concat(self, redSeaEntry(redSeaDir, "..", parent, 0))
	for _, f := range files {
		if slices.Contains(notDoom, f.Name()) {
			continue
		}
		if len(f.Name()) > 37 {
			return nil, errors.New("the name " + f.Name() + " is too long")
		}
		var e []byte
		if f.IsDir() {
			e, err = r.folder(fsys, path.Join(dir, f.Name()), f.Name(), block)
		} else {
			var b []byte
			b, err = fs.ReadFile(fsys, path.Join(dir, f.Name()))
			e = redSeaEntry(redSeaFile, f.Name(), r.add(b), uint64(len(b)))
		}
		if err != nil {
			return nil, err
		}
		list = append(list, e...)
	}
	copy(r.iso[block*redSeaBlock:], list)
	return self, nil
}

// addDoom puts the folder doom into the file iso, an ISO of TinkerOS for memdisk.
func addDoom(iso string, doom fs.FS) error {
	b, err := os.ReadFile(iso)
	if err != nil {
		return err
	}
	unknown := errors.New("this is not the ISO of TinkerOS as PXEChamp knows it")
	start, end := []byte("BASESTARTBASESTART"), []byte("ISOENDISOENDISOEND")
	head, rest, ok := bytes.Cut(b, start)
	inner, _, ok2 := bytes.Cut(rest, end)
	if !ok || !ok2 || len(inner) < redSeaBoot+redSeaBlock || inner[redSeaBoot+3] != 0x88 {
		return unknown
	}
	r := &redSea{slices.Clone(inner)}
	r.add(nil)
	boot := r.iso[redSeaBoot:]
	root := binary.LittleEndian.Uint64(boot[24:]) * redSeaBlock
	if root+64 > uint64(len(inner)) {
		return unknown
	}
	size := binary.LittleEndian.Uint64(inner[root+48:])
	if size > uint64(len(inner))-root {
		return unknown
	}
	old := inner[root : root+size]
	for i := 0; i+64 <= len(old); i += 64 { // up to its end
		if old[i+2] == 0 {
			old = old[:i]
		}
	}
	once := bytes.Index(old, []byte("Once.HC.Z\x00"))
	if once < 0 {
		return unknown
	}
	// The root folder has no room for more: a larger one takes its place.
	list := slices.Clone(old)
	copy(list[once:], "Once0.HC.Z")
	block := r.add(make([]byte, len(list)+3*64))
	toom, err := r.folder(doom, ".", "TOOM", block)
	if err != nil {
		return err
	}
	list = slices.Concat(list, toom, redSeaEntry(redSeaFile, "Once.HC", r.add([]byte(doomOnce)), uint64(len(doomOnce))))
	binary.LittleEndian.PutUint64(list[40:], block)
	binary.LittleEndian.PutUint64(list[48:], uint64(len(list)+64+redSeaBlock-1)/redSeaBlock*redSeaBlock)
	copy(r.iso[block*redSeaBlock:], list)
	binary.LittleEndian.PutUint64(r.iso[redSeaBoot+16:], uint64(len(r.iso)-redSeaBoot)/redSeaBlock)
	binary.LittleEndian.PutUint64(r.iso[redSeaBoot+24:], block)

	f, err := os.Create(iso)
	if err != nil {
		return err
	}
	for _, p := range [][]byte{head, start, r.iso, end} {
		_, werr := f.Write(p)
		err = cmp.Or(err, werr)
	}
	return cmp.Or(err, f.Close())
}

// tinkerDoom puts what is in doom.tar.gz, below its only folder, into tinkeros.iso; both are in dir.
func tinkerDoom(dir, tmp string) error {
	src := filepath.Join(dir, "doom.tar.gz")
	if _, err := extract(src, tmp, []string{"*/*", "*/*/*", "*/*/*/*"}, nil); err != nil {
		return err
	}
	top, err := os.ReadDir(tmp)
	if err != nil {
		return err
	}
	if len(top) != 1 {
		return errors.New("doom.tar.gz does not have one folder")
	}
	return cmp.Or(addDoom(filepath.Join(dir, "tinkeros.iso"), os.DirFS(filepath.Join(tmp, top[0].Name()))), os.Remove(src))
}
