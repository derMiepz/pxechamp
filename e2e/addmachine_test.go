//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestAddMachine: PXEChamp finds a PC that never booted from here by itself, without root rights. It is turned off and
// added, and its first boot is the image that was picked for it. A namespace with its MAC and address stands in for the
// system on its disk.
func TestAddMachine(t *testing.T) {
	n := newTestnet(t)
	bin, data := build(t, n.dir), n.path("data")
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", data).Run() })
	plugin(t, data, "hello", "category: tools\nscript: |\n  echo Hello\n  sleep 600\n", nil)
	n.setPassword(t, bin, data)
	user := fmt.Sprint(os.Getuid())
	sudo(t, "chown", "-R", user, data)
	// it is sure of a neighbour for a second or so, not for up to 45
	sudo(t, "ip", "netns", "exec", ns+"-server", "sh", "-c", "echo 1000 >/proc/sys/net/ipv4/neigh/eth0/base_reachable_time_ms")
	pcs := map[string]string{"bios": "52:54:00:99:00:01", "uefi": "52:54:00:99:00:02"}
	ips := map[string]string{"bios": "10.99.0.10", "uefi": "10.99.0.11"} // what the router gives them
	for arch, mac := range pcs {
		n.addNS(ns+"-"+arch, ips[arch]+"/24")
		sudo(t, "ip", "-n", ns+"-"+arch, "link", "set", "eth0", "address", mac)
	}
	logs := n.start(t, ns+"-server", "pxechamp", true, "setpriv", "--reuid", user, "--clear-groups", "--inh-caps", "-all,+net_bind_service",
		"--ambient-caps", "-all,+net_bind_service", "--bounding-set", "-all,+net_bind_service",
		bin, "serve", "--interface", "eth0", "--data", data)
	logs.wait(t, "start of pxechamp", 10*time.Second, func(l string) bool { return strings.Contains(l, "msg=starting") })
	n.api(t, "POST", "/login", `{"password":"password1"}`)
	n.api(t, "PUT", "/entries/hello", `{"enabled":true}`)

	logs.wait(t, "the search after the start", 20*time.Second, func(l string) bool { return strings.Contains(l, `msg="find machines"`) })
	found := n.api(t, "GET", "/clients/find", "") // sends nothing
	t.Log(found)
	for arch, mac := range pcs {
		if !strings.Contains(found, fmt.Sprintf(`{"mac":"%s","hostname":"","ip":"%s"`, mac, ips[arch])) {
			t.Errorf("%s is not found", arch)
		}
	}
	if list := n.api(t, "GET", "/v1/machines", ""); strings.TrimSpace(list) != "[]" {
		t.Errorf("machines before one was added: %s", list)
	}

	for arch := range pcs { // off
		sudo(t, "ip", "-n", ns+"-"+arch, "link", "del", "eth0")
	}
	off := time.Now()
	time.Sleep(10 * time.Second) // the kernel only remembers them now, and a click searches again
	var after struct {
		Devices []struct {
			MAC      string    `json:"mac"`
			LastSeen time.Time `json:"last_seen"`
		} `json:"devices"`
	}
	if err := json.Unmarshal([]byte(n.api(t, "POST", "/clients/find?now=1", "")), &after); err != nil {
		t.Fatal(err)
	}
	there := 0
	for _, d := range after.Devices {
		if d.MAC == pcs["bios"] || d.MAC == pcs["uefi"] {
			if there++; d.LastSeen.After(off) {
				t.Errorf("%s is off, but was seen %v later", d.MAC, d.LastSeen.Sub(off))
			}
		}
	}
	if there != 2 {
		t.Errorf("%d of 2 PCs stay in the list", there)
	}

	t.Run("boot", func(t *testing.T) {
		for arch, mac := range pcs {
			t.Run(arch, func(t *testing.T) {
				t.Parallel()
				client := func() string {
					_, c, _ := strings.Cut(n.api(t, "GET", "/v1/machines", ""), `{"mac":"`+mac)
					c, _, _ = strings.Cut(c, `{"mac":`)
					return c
				}
				n.api(t, "POST", "/clients", fmt.Sprintf(`{"mac":%q,"name":"PC %s"}`, strings.ReplaceAll(mac, ":", "-"), arch))
				n.api(t, "PUT", "/v1/machines/"+mac, `{"next":"hello"}`)
				if c := client(); !strings.Contains(c, `"added":true`) || !strings.Contains(c, ips[arch]) {
					t.Errorf("added: %s", c)
				}
				vm := "TestAddMachine-" + arch
				n.vm(t, vm, mac, arch == "uefi", 512, "virtio-net-pci")
				logs.wait(t, "the next boot", 120*time.Second, func(l string) bool {
					return strings.Contains(l, `msg="next boot"`) && strings.Contains(l, mac) && strings.Contains(l, "image=hello")
				})
				c := client()
				t.Log(c)
				if strings.Contains(c, `"added"`) || !strings.Contains(c, `"name":"PC `+arch) || !strings.Contains(c, `"arch":"`+map[string]string{"bios": "bios", "uefi": "efi"}[arch]) {
					t.Errorf("after its first boot: %s", c)
				}
				time.Sleep(3 * time.Second)
				t.Log(n.screendump(t, vm, vm))
			})
		}
	})
}
