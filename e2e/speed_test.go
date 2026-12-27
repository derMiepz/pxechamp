//go:build e2e

package e2e

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestPictureSpeed measures the picture of two desktops while the pointer moves: pictures and bytes a second,
// from a move to its picture (speed.mjs), and the CPU at the machine and at PXEChamp.
func TestPictureSpeed(t *testing.T) {
	if !named("PictureSpeed") {
		t.Skip("20 minutes, 8 GB: -run TestPictureSpeed")
	}
	n := newTestnet(t)
	_, api := n.withImages(t, "systemrescue", "ubuntu-desktop")
	os.WriteFile(n.path("askpass"), []byte("#!/bin/sh\necho \"$PASSWORD\"\n"), 0o755)
	for i, c := range []struct {
		id     string
		memMiB int
		x, y   int
	}{{"systemrescue", 4096, 1280, 800}, {"systemrescue", 4096, 1920, 1080}, {"ubuntu-desktop", 8192, 1920, 1080}} {
		t.Run(fmt.Sprintf("%s-%d", c.id, c.x), func(t *testing.T) {
			vm, mac := fmt.Sprintf("speed-%d", i), fmt.Sprintf("52:54:00:99:00:%02x", 0x50+i)
			n.vm(t, vm, mac, true, c.memMiB, "virtio-net-pci", "-cpu", "host", "-smp", "4", "-vga", "none", "-device", fmt.Sprintf("virtio-vga,xres=%d,yres=%d", c.x, c.y))
			n.waitLease(t, mac, 90*time.Second)
			w := &watchVM{t: t, n: n, vm: vm, mac: mac, api: api}
			api(t, "PUT", "/v1/machines/"+mac, fmt.Sprintf(`{"next":%q}`, c.id))
			if c.id == "systemrescue" {
				if !w.shows("root@sysrescue", 300*time.Second) {
					return
				}
				w.enter("startx")
			}
			w.wait("graphical screen", 500*time.Second, func(s linuxScreen) bool { return s.Linux != nil && s.Linux.Graphics })
			time.Sleep(60 * time.Second)
			l := w.screen().Linux.Login
			shell := func(line string) string {
				cmd := exec.Command("sudo", "ip", "netns", "exec", ns+"-router", "env", "TERM=xterm", "SSH_ASKPASS="+n.path("askpass"), "SSH_ASKPASS_REQUIRE=force", "PASSWORD="+l.Password,
					"timeout", "40", "ssh", "-tt", "-F", "none", "-p", l.Port, "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null", "-o", "LogLevel=ERROR",
					"-o", "PubkeyAuthentication=no", l.User+"@"+l.Host)
				cmd.Stdin = strings.NewReader(line + "; exit\n")
				out, _ := cmd.CombinedOutput()
				return string(out)
			}
			ticks := func() (machine, server int) { // used so far, in 1/100 s
				out := shell("s=0; for p in $(grep -l '^@pxechamp-[se]' /proc/[0-9]*/cmdline | cut -d/ -f3); do for v in $(cut -d' ' -f14,15 /proc/$p/stat); do s=$((s+v)); done; done; echo used=$s.")
				if _, s, ok := strings.Cut(strings.ReplaceAll(out, "used=$s", ""), "used="); ok {
					s, _, _ = strings.Cut(s, ".")
					machine, _ = strconv.Atoi(s)
				} else {
					t.Logf("no login: %q", out)
				}
				b, _ := exec.Command("sh", "-c", "for p in $(sudo ip netns pids "+ns+"-server); do grep -qx pxechamp /proc/$p/comm && cut -d' ' -f14,15 /proc/$p/stat; done").Output()
				for _, f := range strings.Fields(string(b)) {
					v, _ := strconv.Atoi(f)
					server += v
				}
				return
			}
			if c.id == "systemrescue" { // a large window for the changes of the whole screen
				t.Logf("window: %q", shell("export DISPLAY=:0 XAUTHORITY=$(ls /root/.serverauth.* /root/.Xauthority 2>/dev/null | head -n 1); setsid xfce4-terminal --maximize >/dev/null 2>&1 & sleep 5"))
				t.Logf("%s", n.screendump(t, vm, vm+"-window"))
			}
			const seconds = 20
			cmd := exec.Command("sudo", "ip", "netns", "exec", ns+"-server", "env", "PATH="+os.Getenv("PATH"), "node", "speed.mjs", n.path("cookies"), mac, strconv.Itoa(seconds))
			out, _ := cmd.StdoutPipe()
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			var m, s int
			for lines := bufio.NewScanner(out); lines.Scan(); {
				switch l := lines.Text(); l {
				case "BEGIN":
					m, s = ticks()
				case "END":
					m2, s2 := ticks()
					t.Logf("CPU: %d%% of a core at the machine, %d%% at PXEChamp", (m2-m)/seconds, (s2-s)/seconds)
				default:
					t.Log(l)
				}
			}
			if err := cmd.Wait(); err != nil {
				t.Error(err)
			}
			t.Logf("%s", n.screendump(t, vm, vm))
		})
	}
}
