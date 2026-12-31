//go:build e2e

package e2e

import (
	"testing"
	"time"
)

// TestTinkerOS starts TinkerOS over the network and plays a bit of the Doom on it. The pictures are for somebody to look at.
func TestTinkerOS(t *testing.T) {
	n := newTestnet(t)
	logs, api := n.withImages(t, "tinkeros")
	const vm, mac = "TestTinkerOS", "52:54:00:8e:01:01"
	n.vm(t, vm, mac, false, 2048, "virtio-net-pci", "-cpu", "host", "-smp", "2")
	ip := n.waitLease(t, mac, 90*time.Second)
	logs.wait(t, "menu", 120*time.Second, fetched(ip, "/client/next", "200"))
	api(t, "PUT", "/v1/machines/"+mac, `{"next":"tinkeros"}`)
	n.monitor(t, vm, "system_reset")
	logs.wait(t, "its ISO", 5*time.Minute, fetched(ip, "/files/tinkeros/tinkeros.iso", "200"))
	t.Log(n.waitScreen(t, vm, 90*time.Second, shows(85, 255, 255)))
	time.Sleep(10 * time.Second)
	t.Logf("the question: %s", n.screendump(t, vm, vm+"-question"))
	n.sendkeys(t, vm, "y")
	time.Sleep(40 * time.Second) // it compiles
	t.Logf("the menu: %s", n.screendump(t, vm, vm+"-menu"))
	for range 3 {
		n.sendkeys(t, vm, "ret")
		time.Sleep(6 * time.Second)
	}
	t.Logf("Doom: %s", n.screendump(t, vm, vm+"-doom"))
	n.watch()
}
