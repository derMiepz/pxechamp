package server

import (
	"bytes"
	"context"
	"debug/elf"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// makeModule is a kernel module that only says something about itself.
func makeModule(t *testing.T, info ...string) string {
	names, text := "\x00.modinfo\x00.shstrtab\x00", strings.Join(info, "\x00")+"\x00"
	h := elf.Header64{Ident: [16]byte{0x7f, 'E', 'L', 'F', byte(elf.ELFCLASS64), byte(elf.ELFDATA2LSB), 1}, Type: uint16(elf.ET_REL), Machine: uint16(elf.EM_X86_64),
		Version: 1, Shoff: 64, Ehsize: 64, Shentsize: 64, Shnum: 3, Shstrndx: 2}
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, h)
	binary.Write(&b, binary.LittleEndian, []elf.Section64{{},
		{Name: 1, Type: uint32(elf.SHT_PROGBITS), Off: 256, Size: uint64(len(text))},
		{Name: 10, Type: uint32(elf.SHT_STRTAB), Off: 256 + uint64(len(text)), Size: uint64(len(names))}})
	b.WriteString(text + names)
	return xzip(t, b.Bytes())
}

// The lists for modprobe: what a module needs, also indirectly, and what is loaded first comes last. A version from
// before the archive gets it by an update.
func TestModules(t *testing.T) {
	u, data := newTestUpstream(t), t.TempDir()
	const dir = "./usr/lib/modules/7.3/kernel/"
	u.files["/a.udeb"] = makeDeb(t, map[string]string{dir + "net/r8169.ko.xz": makeModule(t, "alias=pci:v000010ECd00008127*", "depends=phy-lib,mdio,built_in"), "./boot/System.map": "x"})
	u.files["/b.udeb"] = makeDeb(t, map[string]string{dir + "phy-lib.ko.xz": makeModule(t, "depends=mdio"), dir + "mdio.ko.xz": makeModule(t, "depends=", "alias=mdio:*")})
	resolve := `function resolve() { return {version: "1", files: ["a", "b"].map(n => ({url: "` + u.URL + `/" + n + ".udeb", name: n + ".udeb"}))}; }`
	archive := filepath.Join(data, "entries/tool/current/modules.cpio")
	for _, modules := range []string{"", "modules: modules.cpio\n"} {
		e := testEntry(t, u.URL, "name: Tool\nboot: {kernel: a.udeb}\n"+modules)
		e.Resolve = resolve
		if e.whole(data) != (modules == "") {
			t.Errorf("%q: whole %v", modules, e.whole(data))
		}
		if _, err := updateEntry(context.Background(), data, e, func(string, int64, int64) {}); err != nil || !e.whole(data) {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(archive)
	for _, want := range []string{"lib/modules/7.3/modules.dep\x00", "kernel/net/r8169.ko.xz: kernel/phy-lib.ko.xz kernel/mdio.ko.xz\n", "kernel/phy-lib.ko.xz: kernel/mdio.ko.xz\n", "kernel/mdio.ko.xz: \n",
		"alias pci:v000010ECd00008127* r8169\n", "alias mdio:* mdio\n"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %q in the archive", want)
		}
	}
	names, err := initramfsFiles(bytes.NewReader(b))
	if got := strings.Join(names, " "); err != nil || !strings.HasPrefix(got, "lib lib/modules lib/modules/7.3 ") || strings.Contains(got, "System.map") {
		t.Errorf("%s %v", got, err)
	}
	u.files["/a.udeb"], u.files["/b.udeb"] = makeDeb(t, nil), makeDeb(t, nil)
	os.RemoveAll(filepath.Join(data, "entries"))
	e := testEntry(t, u.URL, "name: Tool\nboot: {kernel: a.udeb}\nmodules: modules.cpio\n")
	e.Resolve = resolve
	if _, err := updateEntry(context.Background(), data, e, func(string, int64, int64) {}); err == nil || !strings.Contains(err.Error(), "no kernel modules") {
		t.Errorf("without modules: %v", err)
	}
}
