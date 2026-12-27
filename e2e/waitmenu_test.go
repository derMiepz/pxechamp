//go:build e2e

package e2e

import (
	"strings"
	"testing"
	"time"
)

// TestWaitMenu: a Linux that somebody reboots in the browser, with nothing picked, comes back to a menu that waits,
// once, with BIOS and with Secure Boot on. The boot after that has the normal countdown.
func TestWaitMenu(t *testing.T) {
	n := newTestnet(t)
	logs, api := n.withImages(t, "debian-trixie")
	t.Run("clients", func(t *testing.T) {
		for name, mac := range map[string]string{"bios": "52:54:00:91:00:01", "secure": "52:54:00:91:00:02"} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				vm := "TestWaitMenu-" + name
				var extra []string
				if name == "secure" {
					extra = n.secureVM(t, vm, true)
				}
				n.vm(t, vm, mac, name == "secure", 1024, "virtio-net-pci", append(extra, "-cpu", "host")...)
				ip := n.waitLease(t, mac, 90*time.Second)
				local := fetched(ip, "/client/picked", "200")
				bootLog := func() string { return api(t, "GET", "/v1/machines/"+mac+"/log", "") }
				w := &watchVM{t: t, n: n, vm: vm, mac: mac, api: api}
				api(t, "PUT", "/v1/machines/"+mac, `{"next":"debian-trixie"}`)
				debianQuestions(w)
				if !w.wait("the Linux", 300*time.Second, func(s linuxScreen) bool { return s.Linux != nil }) {
					return
				}
				api(t, "POST", "/v1/machines/"+mac+"/restart", "")
				for end := time.Now().Add(180 * time.Second); !strings.Contains(bootLog(), "The menu waits"); time.Sleep(time.Second) {
					if time.Now().After(end) {
						t.Fatalf("no menu that waits: %s", bootLog())
					}
				}
				picked := logs.count(local)
				time.Sleep(20 * time.Second)
				t.Log(n.screendump(t, vm, vm))
				if logs.count(local) != picked {
					t.Error("the menu did not wait")
				}

				n.monitor(t, vm, "system_reset")
				logs.waitN(t, "the countdown again", picked+1, 180*time.Second, local)
			})
		}
	})
	n.watch()
}
