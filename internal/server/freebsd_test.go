package server

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The loader gets the ISO as a compressed disk, and a loader.conf that loads it.
func TestUpdateFreeBSD(t *testing.T) {
	u := newTestUpstream(t)
	e := testEntry(t, u.URL, "name: Tool\nfreebsd: true\nscript: sanboot {{.URL}}/tool-1.0.iso\n")
	data := t.TempDir()
	var full []byte // the ISO as downloaded
	update := func(files map[string]string) error {
		// makeISO shortens names to 8.3, FreeBSD does not; both entries are equally long
		iso := bytes.ReplaceAll(makeISO(t, files), []byte("\x0cLOADER.CON;1\x00"), []byte("\x0dLOADER.CONF;1"))
		full = iso
		u.release("1.0", "tool-1.0.iso", iso, sum256(iso))
		_, err := updateEntry(context.Background(), data, e, func(string, int64, int64) {})
		return err
	}
	if err := update(map[string]string{"./boot/loader.conf": "a=1"}); err == nil || !strings.Contains(err.Error(), "the ISO has no ISOBOOT") {
		t.Errorf("another ISO: %v", err)
	}
	if err := update(map[string]string{"./boot/loader.conf": "a=1", "./boot/isoboot": "x", "./boot/kernel": "k"}); err != nil {
		t.Fatal(err)
	}
	iso := filepath.Join(data, "entries/tool/current/tool-1.0.iso")
	out := t.TempDir()
	if _, err := extract(iso, out, []string{"**", "*", "*/*"}, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(out, "boot/kernel")); string(got) != "k" {
		t.Errorf("kernel: %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(out, "boot/loader.conf")); !strings.HasPrefix(string(got), "a=1\ngeom_uzip_load=\"YES\"\niso_load=\"YES\"\niso_type=\"md_image\"\niso_name=\"/boot/isoboot\"\nvfs.root.mountfrom=\"cd9660:/dev/iso9660/") {
		t.Errorf("loader.conf:\n%s", got)
	}
	disk, _ := os.ReadFile(filepath.Join(out, "boot/isoboot"))
	if got := unpackUzip(t, disk); len(disk)%512 != 0 || !bytes.Equal(bytes.TrimRight(got, "\x00"), bytes.TrimRight(full, "\x00")) {
		t.Errorf("isoboot: %d bytes, unpacked %d, the ISO has %d", len(disk), len(got), len(full))
	}
}

func unpackUzip(t *testing.T, b []byte) []byte {
	var out bytes.Buffer
	at := func(i uint32) uint64 { return binary.BigEndian.Uint64(b[136+8*i:]) }
	for i := range binary.BigEndian.Uint32(b[132:]) {
		z, err := zlib.NewReader(bytes.NewReader(b[at(i):at(i+1)]))
		if err != nil {
			t.Fatal(err)
		}
		if n, err := io.Copy(&out, z); err != nil || n != int64(binary.BigEndian.Uint32(b[128:])) {
			t.Fatalf("block %d: %d bytes, %v", i, n, err)
		}
	}
	return out.Bytes()
}
