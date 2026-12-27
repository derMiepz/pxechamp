//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"
)

var hexDump = regexp.MustCompile(`^\s+0x[0-9a-f]+:((?:\s+[0-9a-f]{2,4})+)`)

// TestWake looks at the packets of "Turn on": what is in them, and that they leave by the interface of
// PXEChamp only, without root rights. QEMU can not be woken, so the VM is started when they are there.
func TestWake(t *testing.T) {
	n := newTestnet(t)
	const mac = "52:54:00:99:00:01"
	server, other := ns+"-server", ns+"-other"
	// a second network card in the same subnet, whose route comes first
	n.addNS(other, "")
	sudo(t, "ip", "-n", other, "link", "add", "eth0", "type", "veth", "peer", "name", "eth1", "netns", server)
	sudo(t, "ip", "-n", other, "link", "set", "eth0", "up")
	sudo(t, "ip", "-n", server, "link", "set", "eth1", "up")
	sudo(t, "ip", "-n", server, "addr", "del", "10.99.0.2/24", "dev", "eth0")
	sudo(t, "ip", "-n", server, "addr", "add", "10.99.0.3/24", "dev", "eth1")
	sudo(t, "ip", "-n", server, "addr", "add", "10.99.0.2/24", "dev", "eth0")

	bin, data := build(t, n.dir), n.path("data")
	t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", data).Run() })
	plugin(t, data, "hello", "category: tools\nscript: |\n  echo Hello\n  sleep 600\n", nil)
	n.setPassword(t, bin, data)
	user := fmt.Sprint(os.Getuid())
	sudo(t, "chown", "-R", user, data)
	logs := n.start(t, server, "pxechamp", true, "setpriv", "--reuid", user, "--clear-groups", "--inh-caps", "-all,+net_bind_service",
		"--ambient-caps", "-all,+net_bind_service", "--bounding-set", "-all,+net_bind_service",
		bin, "serve", "--interface", "eth0", "--data", data)
	logs.wait(t, "start of pxechamp", 10*time.Second, func(l string) bool { return strings.Contains(l, "msg=starting") })
	n.api(t, "POST", "/login", `{"password":"password1"}`)
	n.api(t, "PUT", "/entries/hello", `{"enabled":true}`)
	sudo(t, "ip", "netns", "exec", server, "curl", "-sS", "http://10.99.0.2:7930/client/next?platform=pcbios&mac="+mac)

	dump := func(netns string) *logLines {
		l := n.start(t, netns, "tcpdump-"+netns, true, "tcpdump", "-l", "-n", "-xx", "-i", "eth0", "udp port 9")
		l.wait(t, "tcpdump", 10*time.Second, func(l string) bool { return strings.Contains(l, "listening on") })
		return l
	}
	here, there := dump(ns+"-router"), dump(other)
	n.api(t, "PUT", "/v1/machines/"+mac, `{"next":"hello"}`)
	n.api(t, "POST", "/v1/machines/"+mac+"/wake", "")
	time.Sleep(2 * time.Second)
	packets := func(l *logLines) (all []string) {
		l.mu.Lock()
		defer l.mu.Unlock()
		for _, s := range l.lines {
			if m := hexDump.FindStringSubmatch(s); m != nil {
				if strings.Contains(s, "0x0000:") {
					all = append(all, "")
				}
				all[len(all)-1] += strings.Join(strings.Fields(m[1]), "")
			}
		}
		return all
	}
	got := packets(here)
	if len(got) != 3 {
		t.Fatalf("%d packets, not 3: %q", len(got), got)
	}
	want := strings.Repeat("ff", 6) + strings.Repeat(strings.ReplaceAll(mac, ":", ""), 16)
	for _, p := range got {
		t.Log(p)
		// broadcast on the wire, from 10.99.0.2 to 10.99.0.255, port 9
		if len(p) != 2*(14+20+8+102) || !strings.HasPrefix(p, strings.Repeat("ff", 6)) || p[52:68] != "0a6300020a6300ff" || p[72:76] != "0009" || p[84:] != want {
			t.Errorf("not as it should be: %s", p)
		}
	}
	if p := packets(there); len(p) > 0 {
		t.Errorf("on the other card: %q", p)
	}

	sudo(t, "ip", "-n", server, "link", "del", "eth1")
	t.Run("boot", func(t *testing.T) {
		n.vm(t, "TestWake", mac, false, 512, "virtio-net-pci")
		came := false
		for start := time.Now(); !came && time.Since(start) < 60*time.Second; time.Sleep(100 * time.Millisecond) {
			came = strings.Contains(n.api(t, "GET", "/v1/machines", ""), `"came":"network"`)
		}
		if !came {
			t.Error("the page does not learn that it asked for the network")
		}
		logs.wait(t, "the next boot", 60*time.Second, func(l string) bool {
			return strings.Contains(l, `msg="next boot"`) && strings.Contains(l, "entry=hello")
		})
	})
}
