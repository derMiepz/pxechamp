//go:build e2e

package e2e

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// pluginDir is the folder of an image of the user.
func pluginDir(data, id string) string { return filepath.Join(data, "custom/image-plugins", id) }

// plugin writes an image of the user, whose name is its ID. It starts off.
func plugin(t *testing.T, data, id, yaml string, files map[string]string) {
	t.Helper()
	dir := pluginDir(data, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "entry.yaml"), []byte("name: "+id+"\n"+yaml), 0o644)
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// brokenPlugin does not load. It is one of the last items of the menu.
func brokenPlugin(t *testing.T, data string) {
	plugin(t, data, "broken", "category: tools\nsort: zz1\nsecure_boot: true\nscript: 'kernel {{.URL}}/missing || goto failed'\n", nil)
}

// oursPlugin, below it, starts our iPXE from the one in a network card.
func oursPlugin(t *testing.T, data string) {
	plugin(t, data, "ours", "category: tools\nsort: zz2\nscript: chain tftp://10.99.0.2/undionly.kpxe\n", nil)
}

// TestPlugin starts two images of the user on a BIOS and a UEFI client: one with a script and a file
// of its own, picked in the menu, then the examples, which have to be downloaded.
func TestPlugin(t *testing.T) {
	n := newTestnet(t)
	data := n.path("data")
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", data).Run() })
	bin := build(t, n.dir)
	plugin(t, data, "hello", "category: tools\nscript: |\n  imgfetch {{.URL}}/ok.txt || goto failed\n  prompt --timeout 60000 plugin ok\n  exit 1\n", map[string]string{"ok.txt": "ok\n"})
	for _, id := range []string{"tinycore", "talos"} {
		if err := os.CopyFS(pluginDir(data, id), os.DirFS("../plugins/"+id)); err != nil {
			t.Fatal(err)
		}
	}
	sudo(t, bin, "update", "--data", data, "hello", "tinycore", "talos")
	logs, api := n.loggedIn(bin, data)
	menu := get(t, "/boot.ipxe")
	t.Run("clients", func(t *testing.T) {
		for i, arch := range []string{"bios", "uefi"} {
			t.Run(arch, func(t *testing.T) {
				t.Parallel()
				items := menuItems(menu, map[string]string{"bios": "pcbios", "uefi": "efi"}[arch])
				vm, mac := "TestPlugin-"+arch, fmt.Sprintf("52:54:00:99:40:%02x", i+1)
				n.vm(t, vm, mac, arch == "uefi", 2048, "virtio-net-pci", "-cpu", "host") // Talos wants x86-64-v2, the default of QEMU is v1
				ip := n.waitLease(t, mac, 60*time.Second)
				logs.wait(t, "splash", 120*time.Second, fetched(ip, "/splash.png", "200"))
				time.Sleep(time.Second)
				n.sendkeys(t, vm, append(slices.Repeat([]string{"down"}, slices.Index(items, "hello")-slices.Index(items, "local")), "ret")...)
				logs.wait(t, "ok.txt", 60*time.Second, fetched(ip, "/files/hello/ok.txt", "200"))
				api(t, "PUT", "/v1/machines/"+mac, `{"next":"tinycore"}`)
				n.monitor(t, vm, "system_reset")
				logs.wait(t, "initrd", 120*time.Second, fetched(ip, "/files/tinycore/corepure64.gz", "200"))
				time.Sleep(40 * time.Second) // its kernel says nothing on the serial port
				t.Logf("tinycore: %s", n.screendump(t, vm, vm+"-tinycore"))
				api(t, "PUT", "/v1/machines/"+mac, `{"next":"talos"}`)
				n.monitor(t, vm, "system_reset")
				logs.wait(t, "initrd", 120*time.Second, fetched(ip, "/files/talos/initramfs-amd64.xz", "200"))
				up := time.Now() // it waits for its configuration on this port
				for exec.Command("sudo", "ip", "netns", "exec", ns+"-router", "timeout", "3", "bash", "-c", "</dev/tcp/"+ip+"/50000").Run() != nil {
					if time.Since(up) > 3*time.Minute {
						t.Fatalf("talos does not answer, screen: %s", n.screendump(t, vm, vm+"-talos"))
					}
					time.Sleep(2 * time.Second)
				}
				time.Sleep(10 * time.Second)
				t.Logf("talos after %s: %s", time.Since(up).Round(time.Second), n.screendump(t, vm, vm+"-talos"))
				t.Logf("log: %s", api(t, "GET", "/v1/machines/"+mac+"/log", ""))
			})
		}
	})
	n.watch()
}

// TestMenuSurvives: a splash picture iPXE cannot decode still leads to the menu, and a failed
// boot leaves no images behind, which the next kernel would get as initrds. (imgselect fetches
// a name it does not know: rest.img is a 404.)
func TestMenuSurvives(t *testing.T) {
	n := newTestnet(t)
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", n.path("data")).Run() })
	var pic bytes.Buffer
	png.Encode(&pic, image.NewGray(image.Rect(0, 0, 1024, 768)))
	data, bin := n.path("data"), build(t, n.dir)
	os.MkdirAll(filepath.Join(data, "splash"), 0o755)
	if err := os.WriteFile(filepath.Join(data, "splash/cut.png"), pic.Bytes()[:pic.Len()/2], 0o644); err != nil {
		t.Fatal(err)
	}
	plugin(t, data, "broken", "category: tools\nsort: zz1\nscript: |\n  imgfetch --name rest.img {{.URL}}/rest.ipxe || goto failed\n  imgfetch {{.URL}}/missing || goto failed\n",
		map[string]string{"rest.ipxe": "#!ipxe\n"})
	plugin(t, data, "next", "category: tools\nsort: zz2\nscript: imgselect rest.img && chain {{.URL}}/left.ipxe || chain {{.URL}}/clean.ipxe\n",
		map[string]string{"clean.ipxe": "#!ipxe\nprompt clean\n", "left.ipxe": "#!ipxe\nprompt left\n"})
	sudo(t, bin, "update", "--data", data, "broken", "next")
	logs := n.server(bin, data)
	t.Run("clients", func(t *testing.T) {
		for _, arch := range []string{"bios", "uefi"} {
			t.Run(arch, func(t *testing.T) {
				t.Parallel()
				vm, ip := n.client(t, arch == "uefi", 512)
				logs.wait(t, "splash", 120*time.Second, fetched(ip, "/splash.png", "200"))
				time.Sleep(time.Second)
				t.Log(n.screendump(t, vm, vm+"-menu"))
				n.sendkeys(t, vm, "end", "up", "ret") // broken, before next, the last one
				logs.wait(t, "missing", 30*time.Second, fetched(ip, "/files/broken/missing", "404"))
				time.Sleep(time.Second)
				n.sendkeys(t, vm, "x") // the prompt of :failed
				time.Sleep(time.Second)
				n.sendkeys(t, vm, "end", "ret")
				l := logs.wait(t, "next", 30*time.Second, func(l string) bool {
					return fetched(ip, "/files/next/clean.ipxe", "200")(l) || fetched(ip, "/files/next/left.ipxe", "200")(l)
				})
				if fetched(ip, "/files/next/left.ipxe", "200")(l) {
					t.Error("the images of the failed boot are still loaded")
				}
			})
		}
	})
}
