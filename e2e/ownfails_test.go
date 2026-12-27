//go:build e2e

package e2e

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestOwnFails: the signed iPXE starts ours on UEFI machines with Secure Boot off. When that fails, it
// shows the menu itself.
func TestOwnFails(t *testing.T) {
	n := newTestnet(t)
	data := n.path("data")
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", data).Run() })
	logs, api := n.loggedIn(build(t, n.dir), data)
	drop := func(rule string) {
		sudo(t, append([]string{"ip", "netns", "exec", ns + "-server", "iptables", "-A", "INPUT"}, strings.Fields(rule)...)...)
	}
	const asks = " -p udp --dport 69 -m string --algo bm --string snponly.efi "
	t.Run("clients", func(t *testing.T) {
		for _, c := range []struct {
			name, mac, ip string
			rules         []string
		}{
			{"works", "52:54:00:99:00:01", "10.99.0.10", nil},
			{"no-answer", "52:54:00:99:00:02", "10.99.0.11", []string{asks + "-j DROP"}},
			// the answers to block 50 get lost
			{"broken-off", "52:54:00:99:00:03", "10.99.0.12", []string{asks + "-m recent --name own --set", "-p udp -m recent --name own --rcheck -m string --algo bm --hex-string |00040032| --from 28 --to 32 -j DROP"}},
			{"no-menu", "52:54:00:99:00:04", "10.99.0.13", []string{"-p tcp --dport 7930 -m string --algo bm --string own=1 -j DROP"}},
		} {
			for _, r := range c.rules {
				drop("-s " + c.ip + " " + r)
			}
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				vm := "TestOwnFails-" + c.name
				n.vm(t, vm, c.mac, true, 1024, "virtio-net-pci", n.secureVM(t, vm, false)...)
				asked := logs.wait(t, "DHCP request", 90*time.Second, func(l string) bool { return strings.Contains(l, "msg=dhcp") && field(l, "mac") == c.mac })
				menu := logs.wait(t, "menu", 180*time.Second, fetched(c.ip, "/client/next", "200"))
				from, _ := time.Parse(time.RFC3339, field(asked, "time"))
				to, _ := time.Parse(time.RFC3339, field(menu, "time"))
				time.Sleep(2 * time.Second)
				png := n.screendump(t, vm, vm)
				t.Logf("menu after %s: %s\n%s", to.Sub(from), png, strings.ReplaceAll(api(t, "GET", "/v1/machines/"+c.mac+"/log", ""), "},{", "},\n{"))
				if err := splashShown(png); err != nil {
					t.Error(err)
				}
				_, got, _ := strings.Cut(api(t, "GET", "/v1/machines", ""), `"mac":"`+c.mac)
				if _, got, _ = strings.Cut(got, `"screen":`); strings.HasPrefix(got, "true") != (c.rules == nil) {
					t.Errorf("our own iPXE shows the menu: %.5s", got)
				}
			})
		}
	})
	n.watch()
}
