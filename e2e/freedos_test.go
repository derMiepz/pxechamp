//go:build e2e

package e2e

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestFreeDOS starts FreeDOS with files of the custom folder: they are in a RAM drive, whole, one can write there, and a
// restart brings it back as it was. The disk of the machine is D: then. Then with as much as it takes, with too little RAM
// for a copy, and without files. The pictures are for somebody to look at.
func TestFreeDOS(t *testing.T) {
	n := newTestnet(t)
	logs, api := n.withImages(t, "freedos")
	custom := n.path("data/custom/freedos")
	for i, c := range []struct {
		name       string
		memMiB, mb int
	}{{"files", 512, 20}, {"full", 1024, 100}, {"little", 64, 100}, {"none", 512, 0}} {
		t.Run(c.name, func(t *testing.T) {
			sudo(t, "rm", "-rf", custom)
			data := make([]byte, c.mb<<20)
			rand.Read(data)
			if c.mb > 0 {
				os.Mkdir(n.path(c.name), 0o755)
				os.WriteFile(n.path(c.name+"/bios-update-1.23.rom"), data[:19<<20], 0o644)
				os.WriteFile(n.path(c.name+"/z.txt"), []byte("the last file\r\n"), 0o644)
				if rest := data[19<<20:]; len(rest) > 1<<20 {
					os.WriteFile(n.path(c.name+"/rest.bin"), rest[1000:], 0o644) // 100 MB together, less than z.txt
				}
				sudo(t, "mkdir", "-p", filepath.Dir(custom))
				sudo(t, "cp", "-r", n.path(c.name), custom)
			}
			disk := n.path(c.name + ".disk")
			b := efiDisk()
			b[446+4] = 0x0e // for DOS, which wants to know the sectors and heads, too
			copy(b[2048*512+24:], []byte{63, 0, 16, 0})
			if err := os.WriteFile(disk, b, 0o644); err != nil {
				t.Fatal(err)
			}
			vm, mac := "TestFreeDOS-"+c.name, fmt.Sprintf("52:54:00:8e:00:%02x", i+1)
			n.vm(t, vm, mac, false, c.memMiB, "virtio-net-pci", "-cpu", "host", "-drive", "file="+disk+",format=raw,if=ide,cache=unsafe")
			ip := n.waitLease(t, mac, 90*time.Second)
			menu := fetched(ip, "/client/next", "200")
			start := func(nth int) {
				logs.waitN(t, "menu", nth, 180*time.Second, menu)
				api(t, "PUT", "/v1/machines/"+mac, `{"next":"freedos"}`)
				n.monitor(t, vm, "system_reset")
				mine := func(l string) bool { return field(l, "ip") == ip && strings.Contains(l, "/freedos/") }
				began := time.Now()
				for loaded, since := 0, time.Now(); loaded == 0 || time.Since(since) < 15*time.Second; time.Sleep(time.Second) {
					if now := logs.count(mine); now != loaded {
						loaded, since = now, time.Now()
					}
					if time.Since(began) > 10*time.Minute {
						t.Fatal("it loads for ever")
					}
				}
				t.Logf("loaded after %s", (time.Since(began) - 15*time.Second).Round(time.Second))
			}
			start(1)
			if c.mb == 0 {
				time.Sleep(70 * time.Second) // the menu of the CD waits
			}
			t.Logf("prompt: %s", n.screendump(t, vm, vm))
			run := func(cmd string) {
				n.sendkeys(t, vm, append(typed(cmd), "ret")...)
				time.Sleep(3 * time.Second)
			}
			has := func(what []byte) bool {
				b, _ := os.ReadFile(disk)
				return bytes.Contains(b, what)
			}
			if c.mb == 0 || c.name == "little" {
				return
			}
			run("echo written>new.txt")
			run("copy new.txt d:\\")
			run("copy z.txt d:\\")
			run("copy bios-u*.rom d:\\")
			for began := time.Now(); !has(data[:19<<20]) && time.Since(began) < 5*time.Minute; time.Sleep(5 * time.Second) { // DOS is slow
			}
			t.Logf("after the commands: %s", n.screendump(t, vm, vm+"-end"))
			if !has(data[:19<<20]) || !has([]byte("BIOS-U~1ROM")) {
				t.Error("the large file is not on the disk as it was")
			}
			if !has([]byte("written")) || !has([]byte("the last file")) {
				t.Error("not written, or the last file is missing")
			}
			if c.name == "files" {
				n.monitor(t, vm, "system_reset")
				start(3)
				run("if exist new.txt copy z.txt d:\\old.txt")
				run("copy z.txt d:\\again.txt")
				if has([]byte("OLD     TXT")) || !has([]byte("AGAIN   TXT")) {
					t.Errorf("after a restart: %s", n.screendump(t, vm, vm+"-again"))
				}
			}
		})
	}
	n.watch()
}
