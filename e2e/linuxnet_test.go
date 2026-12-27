//go:build e2e

package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestLinuxNet shows the first question of the Debian installer, before it has a network, and looks
// at the network before and after its own is up.
func TestLinuxNet(t *testing.T) {
	n := newTestnet(t)
	_, api := n.watchServer(t)
	api(t, "PUT", "/entries/debian-trixie", `{"enabled":true,"args":"fb=false"}`) // its questions as text
	for i, nic := range []string{"virtio-net-pci", "e1000e"} {
		t.Run(nic, func(t *testing.T) {
			vm, mac := "TestLinuxNet-"+nic, fmt.Sprintf("52:54:00:99:00:%02x", 0x50+i)
			n.vm(t, vm, mac, true, 1024, nic, "-cpu", "host", "-smp", "2")
			n.waitLease(t, mac, 90*time.Second)
			w := &watchVM{t: t, n: n, vm: vm, mac: mac, api: api}
			api(t, "PUT", "/v1/machines/"+mac, `{"next":"debian-trixie"}`)
			if !w.shows("Select a language", 120*time.Second) {
				return
			}
			w.shot("first")
			show := func(name string) string {
				w.tty(2)
				time.Sleep(time.Second)
				w.press("\r")
				time.Sleep(time.Second)
				w.enter("printf '\\033c'; ip -4 a; ip r; echo done-$((40+2))")
				w.shows("done-42", 10*time.Second)
				w.shot(name)
				s := w.screen().String()
				w.tty(1)
				return s
			}
			show("before")
			for _, q := range []string{"Select a language", "Select your location", "Configure the keyboard"} {
				if !w.shows(q, 30*time.Second) {
					return
				}
				time.Sleep(time.Second)
				w.press("\r")
			}
			start := time.Now()
			if !w.shows("without a default route", 90*time.Second) {
				return
			}
			t.Logf("its own network is up %s after the last question", time.Since(start).Round(time.Second))
			if s := show("after"); strings.Contains(s, "/32") {
				t.Error("our address is still there")
			}
		})
	}
	n.watch()
}
