package server

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// fakeTinkerOS has a root folder that is full: itself, its parent and six files.
func fakeTinkerOS() []byte {
	r := &redSea{make([]byte, redSeaBoot+2*redSeaBlock)}
	root := r.add(make([]byte, redSeaBlock))
	list := append(redSeaEntry(redSeaDir, "x", root, redSeaBlock), redSeaEntry(redSeaDir, "..", 0, 0)...)
	for _, name := range []string{"a", "b", "c", "Once.HC.Z", "d", "e"} {
		list = append(list, redSeaEntry(redSeaFile|0x400, name, r.add([]byte("old "+name)), uint64(len("old "+name)))...)
	}
	copy(r.iso[root*redSeaBlock:], list)
	r.iso[redSeaBoot+3] = 0x88
	binary.LittleEndian.PutUint64(r.iso[redSeaBoot+24:], root)
	return []byte("kernelBASESTARTBASESTART" + string(r.iso) + "ISOENDISOENDISOENDrest")
}

// readRedSea returns the files of the folder in block, by their paths.
func readRedSea(iso []byte, block uint64, dir string, files map[string]string) {
	u64 := func(b []byte) uint64 { return binary.LittleEndian.Uint64(b) }
	list := iso[block*redSeaBlock:]
	list = list[:u64(list[48:])]
	for i := 128; list[i+2] != 0; i += 64 {
		name, _, _ := strings.Cut(string(list[i+2:i+40]), "\x00")
		at, size := u64(list[i+40:]), u64(list[i+48:])
		if list[i]&0x10 != 0 {
			readRedSea(iso, at, dir+name+"/", files)
			continue
		}
		files[dir+name] = string(iso[at*redSeaBlock:][:size])
	}
}

func TestAddDoom(t *testing.T) {
	name := filepath.Join(t.TempDir(), "tinkeros.iso")
	doom := fstest.MapFS{"SinglePlayer.HC": {Data: []byte("play")}, "doom1.wad": {Data: []byte("not free")}, "empty": {},
		"freedoom1.wad": {Data: bytes.Repeat([]byte("w"), 513)}, "sub/COPYING": {Data: []byte("free")}}
	for _, bad := range []string{"", "BASESTARTBASESTARTISOENDISOENDISOEND", strings.Replace(string(fakeTinkerOS()), "Once.HC.Z", "Other.H.Z", 1)} {
		os.WriteFile(name, []byte(bad), 0o644)
		if err := addDoom(name, doom); err == nil {
			t.Errorf("no error for %d bytes", len(bad))
		}
	}
	os.WriteFile(name, fakeTinkerOS(), 0o644)
	if err := addDoom(name, doom); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(name)
	head, rest, _ := bytes.Cut(b, []byte("BASESTARTBASESTART"))
	iso, end, _ := bytes.Cut(rest, []byte("ISOENDISOENDISOEND"))
	if string(head) != "kernel" || len(end) != 0 || len(iso)%redSeaBlock != 0 {
		t.Errorf("around it: %q %q, %d bytes", head, end, len(iso))
	}
	got := map[string]string{}
	readRedSea(iso, binary.LittleEndian.Uint64(iso[redSeaBoot+24:]), "", got)
	want := map[string]string{"a": "old a", "b": "old b", "c": "old c", "d": "old d", "e": "old e", "Once0.HC.Z": "old Once.HC.Z", "Once.HC": doomOnce,
		"TOOM/SinglePlayer.HC": "play", "TOOM/empty": "", "TOOM/freedoom1.wad": strings.Repeat("w", 513), "TOOM/sub/COPYING": "free"}
	if len(got) != len(want) {
		t.Errorf("%d files, want %d", len(got), len(want))
	}
	for f, s := range want {
		if got[f] != s {
			t.Errorf("%s: %q, want %q", f, got[f], s)
		}
	}
}
