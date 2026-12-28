//go:build e2e

package e2e

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestWinPE starts a Windows PE of the user with the example: the small one in the ISO of Windows Server 2025, with a
// green window of its own. With UEFI it is from a web server, by the resolve.js of the guide. Then a plain EFI program,
// which ends and leads back to the menu.
// PXECHAMP_WIM: another boot.wim. Image 1 in the ISO of Server 2019 stops with an error about SYSTEMROOT.
func TestWinPE(t *testing.T) {
	iso := filepath.Join(winDir, server2025, "windows.iso")
	if _, err := os.Stat(iso); err != nil {
		t.Skip(err)
	}
	t.Setenv("TMPDIR", "/var/tmp")
	n := newTestnet(t)
	data := n.path("data")
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", data).Run() })
	bin := build(t, n.dir)
	yaml, _ := os.ReadFile("../plugins/winpe/entry.yaml")
	guide, _ := os.ReadFile("../guide/custom.md")
	js := regexp.MustCompile("(?s)```js\n(.*?)```").FindSubmatch(guide)
	if js == nil {
		t.Fatal("no resolve.js in the guide")
	}
	web := httptest.NewServer(http.FileServer(http.Dir(pluginDir(data, "winpe"))))
	defer web.Close()
	plugin(t, data, "web", "", map[string]string{"entry.yaml": string(yaml), "resolve.js": strings.Replace(string(js[1]), "https://files.example.org/winpe/", web.URL+"/", 1)})
	plugin(t, data, "winpe", "", map[string]string{"entry.yaml": string(yaml), "version.txt": "1\n", "startnet.cmd": "@echo off\r\nwpeinit\r\ncolor 2F\r\ncls\r\nver\r\necho This is my own WinPE\r\nipconfig\r\n"})
	plugin(t, data, "tool", "category: tools\nsort: a\narch: [efi]\nscript: chain {{.URL}}/tool.efi || goto failed\n", nil)
	if out, err := exec.Command("sh", "-ec", `cd "$1"
		cp "$3" ../tool/tool.efi
		wim=$4
		[ "$wim" ] || { 7z e -y "$2" sources/boot.wim; mv boot.wim iso.wim; wim=iso.wim; }
		wimlib-imagex export "$wim" 1 boot.wim --boot
		wimlib-imagex update boot.wim 1 --command "add startnet.cmd /Windows/System32/startnet.cmd"
		rm -f iso.wim
		sha256sum boot.wim > sha256sum.txt`, "sh", pluginDir(data, "winpe"), iso, abs("../entries/uefi-shell/shellx64.efi"), os.Getenv("PXECHAMP_WIM")).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	sudo(t, bin, "update", "--data", data, "winpe", "web", "tool")
	logs, api := n.loggedIn(bin, data)
	for _, arch := range []string{"bios", "uefi", "secure"} {
		t.Run(arch, func(t *testing.T) {
			extra := []string{"-cpu", "host", "-smp", "2"}
			if arch == "secure" {
				extra = append(extra, n.secureVM(t, "secure", true)...)
			}
			vm, ip := n.clientHW(t, arch != "bios", 4096, "e1000e", extra...)
			t.Cleanup(func() {
				if t.Failed() {
					t.Log(n.screendump(t, vm, vm+"-failed"))
				}
			})
			menu, menus := fetched(ip, "/client/next", "200"), 1
			next := func(id string) {
				t.Helper()
				logs.waitN(t, "menu", menus, 180*time.Second, menu)
				time.Sleep(2 * time.Second)
				mac, _, _ := strings.Cut(api(t, "GET", "/v1/machines", ""), `","hostname":"","ip":"`+ip+`"`)
				api(t, "PUT", "/v1/machines/"+mac[len(mac)-len("52:54:00:99:00:01"):], `{"next":"`+id+`"}`)
				n.monitor(t, vm, "system_reset")
				menus += 2 // the one that has the next boot, then the one after
			}
			if arch == "uefi" {
				next("tool")
				logs.wait(t, "tool.efi", 120*time.Second, fetched(ip, "/files/tool/tool.efi", "200"))
				time.Sleep(10 * time.Second) // it counts down from 5
				t.Log(n.screendump(t, vm, vm+"-tool"))
				n.sendkeys(t, vm, "e", "x", "i", "t", "ret")
				logs.waitN(t, "menu after the tool", menus, 30*time.Second, menu)
				n.waitScreen(t, vm, 30*time.Second, splashShown)
				t.Log(n.screendump(t, vm, vm+"-menu"))
			}
			if arch == "uefi" {
				next("web")
			} else {
				next("winpe")
			}
			start := time.Now()
			n.waitScreen(t, vm, 300*time.Second, greenShown)
			time.Sleep(10 * time.Second)
			t.Logf("started after %s: %s", time.Since(start).Round(time.Second), n.screendump(t, vm, vm))
		})
	}
	n.watch()
}

func abs(file string) string {
	file, _ = filepath.Abs(file)
	return file
}

// greenShown: a tenth of the screen is the green of "color 2F".
func greenShown(file string) error {
	img, err := readPNG(file)
	if err != nil {
		return err
	}
	size, green := img.Bounds().Max, 0
	for y := range size.Y {
		for x := range size.X {
			if r, g, b, _ := img.At(x, y).RGBA(); g>>8 > 100 && r>>8 < 60 && b>>8 < 60 {
				green++
			}
		}
	}
	if green < size.X*size.Y/10 {
		return errors.New("no green window")
	}
	return nil
}
