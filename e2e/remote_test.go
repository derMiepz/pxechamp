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

// TestRemote sees and drives the menu of a BIOS and a UEFI client through the API: keys, a hold of
// the countdown, "Boot now" in the menu and after a failed boot. The keyboard of the machine goes on
// when the server is gone. The iPXE in the network card of a BIOS client starts ours first.
func TestRemote(t *testing.T) {
	n := newTestnet(t)
	brokenPlugin(t, n.path("data"))
	oursPlugin(t, n.path("data"))
	logs, api := n.withImages(t, "debian-trixie")
	api(t, "PUT", "/entries/broken", `{"enabled":true}`)
	api(t, "PUT", "/entries/ours", `{"enabled":true}`)
	api(t, "PUT", "/entries/debian-trixie", `{"args":"console=ttyS0"}`)
	for i, arch := range []string{"bios", "uefi"} {
		t.Run(arch, func(t *testing.T) {
			vm, mac, serial := "TestRemote-"+arch, fmt.Sprintf("52:54:00:99:00:%02x", i+1), n.path(arch+".serial")
			client := "/v1/machines/" + mac
			n.vm(t, vm, mac, arch == "uefi", 2048, "virtio-net-pci", "-serial", "file:"+serial)
			ip := n.waitLease(t, mac, 60*time.Second)
			picked := fetched(ip, "/client/picked", "200")
			var mark string // the row with the gold bar
			screen := func() string {
				s := (&watchVM{t: t, n: n, mac: mac}).screen()
				var text strings.Builder
				mark = ""
				for _, row := range s.Rows {
					text.WriteString(colors.ReplaceAllString(row, "") + "\n")
					if _, bar, ok := strings.Cut(row, ";48;2;232;176;32m"); ok {
						mark, _, _ = strings.Cut(bar, "\x1b")
					}
				}
				return text.String()
			}
			wait := func(what string, ok func() bool) {
				t.Helper()
				for range 40 {
					if ok() {
						return
					}
					time.Sleep(200 * time.Millisecond)
				}
				t.Fatalf("no %s: %s\nlog: %s\n%s", what, screen(), api(t, "GET", client+"/log", ""), n.screendump(t, vm, vm+"-failed"))
			}
			shows := func(what string) {
				t.Helper()
				wait(what, func() bool { return strings.Contains(screen(), what) })
			}
			marked := func(what string) {
				t.Helper()
				wait(what+" marked", func() bool { screen(); return strings.Contains(mark, what) })
			}
			press := func(keys string) {
				t.Helper()
				b, _ := json.Marshal(map[string]string{"keys": keys})
				api(t, "POST", "/clients/"+mac+"/keys", string(b))
			}
			now := func(id string) {
				t.Helper()
				api(t, "PUT", client, `{"next":"`+id+`"}`)
				start := time.Now()
				api(t, "POST", client+"/now", "")
				t.Logf("Boot now took %s", time.Since(start).Round(time.Millisecond))
			}

			logs.wait(t, "splash", 180*time.Second, fetched(ip, "/splash.png", "200"))
			if arch == "bios" {
				time.Sleep(time.Second)
				n.sendkeys(t, vm, "end", "up", "ret") // the last one is the advanced view
			}
			shows("Boot from local disk")
			press("\x00") // hold
			before := logs.count(picked)
			time.Sleep(8 * time.Second)
			if c := logs.count(picked); c != before {
				t.Fatal("the countdown went on")
			}
			t.Logf("held: %s\n%s", n.screendump(t, vm, vm+"-held"), screen())
			marked("Boot from local disk")
			press("\x1b[B")
			marked("Debian")
			n.sendkeys(t, vm, "up") // the real keyboard
			marked("Boot from local disk")

			missing := fetched(ip, "/files/broken/missing", "404")
			for round := range 2 { // from the menu, from the question after a failed boot
				now("broken")
				logs.waitN(t, "missing", round+1, 20*time.Second, missing)
				shows("Boot failed")
			}
			t.Logf("failed: %s", screen())
			n.sendkeys(t, vm, "x")
			marked("Boot from local disk")
			press("\x00")

			// the server gone without a word: the keyboard works on, the console comes back
			sudo(t, "ip", "-n", ns, "link", "set", "v-server", "down")
			a, _ := os.ReadFile(n.screendump(t, vm, vm+"-gone-1"))
			n.sendkeys(t, vm, "down")
			time.Sleep(500 * time.Millisecond)
			b, _ := os.ReadFile(n.screendump(t, vm, vm+"-gone-2"))
			if string(a) == string(b) {
				t.Error("the keyboard does nothing without the server")
			}
			time.Sleep(15 * time.Second)
			sudo(t, "ip", "-n", ns, "link", "set", "v-server", "up")
			start := time.Now()
			for screen(); !strings.Contains(mark, "Debian") && time.Since(start) < time.Minute; {
				screen()
			}
			t.Logf("the console was back after %s", time.Since(start).Round(time.Second))

			now("debian-trixie")
			logs.wait(t, "initrd", 60*time.Second, fetched(ip, "/files/debian-trixie/debian-installer/amd64/initrd.gz", "200"))
			start = time.Now()
			for exec.Command("sudo", "grep", "-q", "Linux version", serial).Run() != nil && time.Since(start) < 60*time.Second {
				time.Sleep(50 * time.Millisecond)
			}
			t.Logf("the kernel ran %s after the initrd was sent", time.Since(start).Round(50*time.Millisecond))
			wait("end of the console", func() bool { return strings.Contains(api(t, "GET", "/v1/machines", ""), `"screen":false`) })
			t.Logf("log: %s", api(t, "GET", client+"/log", ""))
		})
	}
	n.watch()
}

// TestLastWords: what iPXE prints last is in the web UI too, before a system takes over and before it leaves
// to the firmware.
func TestLastWords(t *testing.T) {
	n := newTestnet(t)
	oursPlugin(t, n.path("data"))
	plugin(t, n.path("data"), "bye", "category: tools\nscript: |\n  echo the last words\n  exit 1\n", nil)
	logs, api := n.withImages(t, "debian-trixie")
	api(t, "PUT", "/entries/bye", `{"enabled":true}`)
	api(t, "PUT", "/entries/ours", `{"enabled":true}`)
	for i, arch := range []string{"bios", "uefi"} {
		for k, c := range []struct{ next, last string }{{"debian-trixie", "/client/watcher... ok"}, {"bye", "the last words"}} {
			t.Run(arch+"/"+c.next, func(t *testing.T) {
				vm, mac := "TestLastWords-"+arch+"-"+c.next, fmt.Sprintf("52:54:00:99:00:%02x", 0x60+2*i+k)
				n.vm(t, vm, mac, arch == "uefi", 1024, "virtio-net-pci")
				ip := n.waitLease(t, mac, 60*time.Second)
				logs.wait(t, "splash", 180*time.Second, fetched(ip, "/splash.png", "200"))
				if arch == "bios" { // the iPXE in its network card comes first
					time.Sleep(time.Second)
					n.sendkeys(t, vm, "end", "up", "ret") // the last one is the advanced view
				}
				w := &watchVM{t: t, n: n, vm: vm, mac: mac, api: api}
				for start := time.Now(); !strings.Contains(strings.Join(w.page("0.4").Texts, ""), "local disk"); {
					if time.Since(start) > 60*time.Second {
						t.Fatal("no menu")
					}
				}
				api(t, "PUT", "/v1/machines/"+mac, `{"next":"`+c.next+`"}`)
				go func() {
					time.Sleep(time.Second)
					api(t, "POST", "/v1/machines/"+mac+"/now", "")
				}()
				last := ""
				for _, e := range w.page("end").Texts {
					var s linuxScreen
					if strings.TrimSpace(e) == "null" && last != "" {
						break
					}
					if json.Unmarshal([]byte(e), &s) == nil && s.Rows != nil && s.Linux == nil {
						last = strings.TrimSpace(colors.ReplaceAllString(strings.Join(s.Rows, "\n"), ""))
					}
				}
				if !strings.Contains(last[max(0, len(last)-200):], c.last) {
					t.Errorf("the page ends without %q:\n%s", c.last, last)
				}
				t.Logf("the last line: %s", last[strings.LastIndex(last, "\n")+1:])
			})
		}
	}
}
