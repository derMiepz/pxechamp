//go:build e2e

package e2e

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestQR reads the QR code of the menu from the screen, with BIOS and with Secure Boot on, also
// after a boot that failed (needs zbarimg, package zbar-tools).
func TestQR(t *testing.T) {
	n := newTestnet(t)
	data := n.path("data")
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", data).Run() })
	brokenPlugin(t, data)
	logs, api := n.loggedIn(build(t, n.dir), data)
	api(t, "PUT", "/entries/broken", `{"enabled":true}`)
	const web = "https://pxechamp.a-long-name.home.example.com:8443/" // with a proxy, the longest is 52
	api(t, "PUT", "/settings", `{"update_time":"04:00","menu_timeout":5,"web_address":"`+web+`"}`)
	t.Run("clients", func(t *testing.T) {
		for name, mac := range map[string]string{"bios": "52:54:00:94:00:01", "secure": "52:54:00:94:00:02"} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				vm := "TestQR-" + name
				var extra []string
				if name == "secure" {
					extra = n.secureVM(t, vm, true)
				}
				n.vm(t, vm, mac, name == "secure", 1024, "virtio-net-pci", extra...)
				ip := n.waitLease(t, mac, 90*time.Second)
				read := func(shot string) {
					t.Helper()
					file := n.screendump(t, vm, vm+shot)
					t.Log(file)
					out, err := exec.Command("zbarimg", "-q", "--raw", file).Output()
					if got, want := strings.TrimSpace(string(out)), web+"clients/"+mac; got != want {
						t.Errorf("the code says %q (%v), want %q", got, err, want)
					}
				}
				logs.wait(t, "menu", 180*time.Second, fetched(ip, "/client/next", "200"))
				time.Sleep(time.Second)
				n.sendkeys(t, vm, "end") // stops the countdown
				time.Sleep(time.Second)
				read("-menu")
				_, c, _ := strings.Cut(api(t, "GET", "/v1/machines", ""), `"mac":"`+mac)
				if _, c, _ = strings.Cut(c, `"needs_key":`); strings.HasPrefix(c, "true") != (name == "secure") {
					t.Errorf("needs the key: %.5s", c)
				}
				api(t, "PUT", "/v1/machines/"+mac, `{"next":"broken"}`)
				n.sendkeys(t, vm, "esc")
				logs.wait(t, "failed", 20*time.Second, fetched(ip, "/client/failed", "200"))
				time.Sleep(time.Second)
				read("-failed")
				if s := api(t, "GET", "/v1/machines", ""); !strings.Contains(s, `"last":{"label":"broken"`) || !strings.Contains(s, `"result":"broken"`) {
					t.Errorf("clients: %s", s)
				}
			})
		}
	})
	n.watch()
}
