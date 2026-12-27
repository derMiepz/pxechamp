//go:build e2e

package e2e

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestMachine: the model and the serial number get to the web UI, from the iPXE in the network card of
// a BIOS client and from the signed one with Secure Boot on, whatever characters are in them.
func TestMachine(t *testing.T) {
	n := newTestnet(t)
	data := n.path("data")
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", data).Run() })
	logs, api := n.loggedIn(build(t, n.dir), data)
	t.Run("clients", func(t *testing.T) {
		for _, c := range []struct{ name, mac, want string }{
			{"bios", "52:54:00:92:00:01", `"model":"ASRock B450M Pro4","serial":""`},
			{"secure", "52:54:00:92:00:02", `"model":"Lenovo ThinkCentre M720q","serial":"Ü 1=%#?||$"`},
		} {
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				vm := "TestMachine-" + c.name
				extra := []string{"-smbios", "type=1,manufacturer=To Be Filled By O.E.M.,product=To Be Filled By O.E.M.",
					"-smbios", "type=2,manufacturer=ASRock,product=B450M Pro4"}
				if c.name == "secure" {
					extra = append(n.secureVM(t, vm, true), "-cpu", "host",
						"-smbios", "type=1,manufacturer=LENOVO,product=10T8S0AB00,version=ThinkCentre M720q,serial=Ü 1=%#?||$")
				}
				n.vm(t, vm, c.mac, c.name == "secure", 1024, "virtio-net-pci", extra...)
				ip := n.waitLease(t, c.mac, 90*time.Second)
				logs.wait(t, "menu", 180*time.Second, fetched(ip, "/client/next", "200"))
				_, got, _ := strings.Cut(api(t, "GET", "/v1/machines", ""), `"mac":"`+c.mac)
				if got, _, _ = strings.Cut(got, `"last_seen"`); !strings.Contains(got, c.want) {
					t.Errorf("got %s, want %s", got, c.want)
				}
				time.Sleep(2 * time.Second)
				t.Log(n.screendump(t, vm, vm+"-menu"))
			})
		}
	})
	n.watch()
}
