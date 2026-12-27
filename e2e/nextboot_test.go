//go:build e2e

package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// loggedIn starts the server like server() and returns its log lines and a function for calls
// of the API, as the admin.
func (n *testnet) loggedIn(bin, data string) (*logLines, func(t *testing.T, method, path, body string) string) {
	n.setPassword(n.t, bin, data)
	logs := n.server(bin, data)
	n.api(n.t, "POST", "/login", `{"password":"password1"}`)
	return logs, n.api
}

// TestNextBoot sets a next boot for a BIOS and a UEFI client and resets them: the Debian
// installer starts without a key press, the boot after that shows the menu again. A next boot
// that fails leads to the menu too, and is not tried again. The screen of Linux is turned off here.
func TestNextBoot(t *testing.T) {
	n := newTestnet(t)
	data := n.path("data")
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", data).Run() })
	bin := build(t, n.dir)
	os.MkdirAll(filepath.Join(data, "entries"), 0o755)
	// a copy of its own: other runs use cacheDir at the same time
	if exec.Command("cp", "-a", filepath.Join(cacheDir, "entries/debian-trixie"), filepath.Join(data, "entries")).Run() != nil {
		sudo(t, bin, "update", "--data", data, "debian-trixie")
	}
	brokenPlugin(t, data)
	logs, api := n.loggedIn(bin, data)
	api(t, "PUT", "/entries/broken", `{"enabled":true}`)
	api(t, "PUT", "/settings", `{"update_time":"04:00","menu_timeout":5,"linux_screen":false}`)
	t.Run("clients", func(t *testing.T) {
		for arch, mac := range map[string]string{"bios": "52:54:00:98:00:01", "uefi": "52:54:00:98:00:02"} {
			t.Run(arch, func(t *testing.T) {
				t.Parallel()
				vm := "TestNextBoot-" + arch
				// a network card without a cable comes first: the MAC has to be that of the boot card
				n.vm(t, vm, mac, arch == "uefi", 1024, "virtio-net-pci", "-netdev", "hubport,id=spare,hubid=1", "-device", "virtio-net-pci,netdev=spare,mac=52:54:00:97:00:01")
				ip := n.waitLease(t, mac, 60*time.Second)
				next, picked := fetched(ip, "/client/next", "200"), fetched(ip, "/client/picked", "200")
				logs.waitN(t, "first menu", 1, 120*time.Second, next)

				api(t, "PUT", "/v1/machines/"+mac, `{"next":"debian-trixie"}`)
				n.monitor(t, vm, "system_reset")
				logs.waitN(t, "the wish", 2, 120*time.Second, next)
				for _, f := range debianFiles {
					logs.wait(t, f, 120*time.Second, fetched(ip, "/files/debian-trixie/"+f, "200"))
				}
				t.Logf("installer screen: %s", n.waitScreen(t, vm, 180*time.Second, installerShown))
				if logs.count(fetched(ip, "/client/watcher", "200")) > 0 {
					t.Error("it got the program for its screen")
				}
				_, client, _ := strings.Cut(api(t, "GET", "/v1/machines", ""), `"mac":"`+mac)
				if client, _, _ = strings.Cut(client, `"mac":`); !strings.Contains(client, `"next":null`) || !strings.Contains(client, `"result":"loaded"`) {
					t.Errorf("client: %s", client)
				}
				// the log starts with this boot, not with the one before the reset
				bootLog := api(t, "GET", "/v1/machines/"+mac+"/log", "")
				t.Logf("log:\n%s", strings.ReplaceAll(bootLog, "},{", "},\n{"))
				if !strings.HasPrefix(bootLog, `[{"at":`) || strings.Count(bootLog, "Next boot: ") != 1 || strings.Contains(bootLog, "Menu choice") ||
					strings.Count(bootLog, `"source":"HTTP","text":"linux sent, `) != 1 || strings.Contains(bootLog, `"bad":true`) {
					t.Error("the log is not that of one boot")
				}
				// the iPXE in the network card of a BIOS VM may show the menu without ours
				file := map[string]string{"bios": "undionly.kpxe", "uefi": "snponly.efi"}[arch]
				sent := logs.count(func(l string) bool { return strings.Contains(l, "msg=tftp") && field(l, "file") == file })
				t.Logf("%s sent %d times", file, sent)
				if (sent > 0) != strings.Contains(bootLog, `"source":"TFTP","text":"`+file+" sent, ") {
					t.Error("TFTP is not in the log as it was")
				}

				n.monitor(t, vm, "system_reset")
				logs.waitN(t, "the menu again", 3, 120*time.Second, next)
				time.Sleep(time.Second)
				n.sendkeys(t, vm, "x") // stops the countdown
				png := n.screendump(t, vm, vm+"-menu")
				if err := splashShown(png); err != nil {
					t.Errorf("%s: %v", png, err)
				}
				t.Log(png)

				before := logs.count(picked)
				api(t, "PUT", "/v1/machines/"+mac, `{"next":"broken"}`)
				n.monitor(t, vm, "system_reset")
				logs.wait(t, "missing", 120*time.Second, fetched(ip, "/files/broken/missing", "404"))
				logs.waitN(t, "local from the menu", before+1, 60*time.Second, picked)
				if c := logs.count(fetched(ip, "/files/broken/missing", "404")); c != 1 {
					t.Errorf("the broken next boot was tried %d times", c)
				}
			})
		}
	})
	n.watch()
}
