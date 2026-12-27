//go:build e2e

package e2e

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestShutdown: a system that ends by itself never waits for our program. It restarts and powers off as fast as
// without it, also with a console open. In the suite only SystemRescue, restart.
func TestShutdown(t *testing.T) {
	images := []struct {
		id   string
		tty2 bool // the shell is there
	}{{"systemrescue", false}, {"fedora", true}, {"archlinux", false}}
	ids := []string{}
	for _, i := range images {
		if named(i.id) || i.id == "systemrescue" {
			ids = append(ids, i.id)
		}
	}
	n := newTestnet(t)
	logs, api := n.withImages(t, ids...)
	for k, i := range images {
		if !strings.Contains(strings.Join(ids, " "), i.id) {
			continue
		}
		var without time.Duration                                       // of the restart
		for c, how := range []string{"reboot", "desktop", "poweroff"} { // desktop: a restart after X was there and seen here
			if how == "poweroff" && !named(i.id) || how == "desktop" && i.id != "systemrescue" {
				continue
			}
			t.Run(i.id+"/"+how, func(t *testing.T) {
				took := map[bool]time.Duration{false: without}
				for o, on := range []bool{false, true} {
					if how == "desktop" && !on {
						continue
					}
					vm, mac := fmt.Sprintf("TestShutdown-%s-%s-%v", i.id, how, on), fmt.Sprintf("52:54:00:99:00:%02x", 0x80+6*k+2*c+o)
					api(t, "PUT", "/settings", fmt.Sprintf(`{"update_time":"04:00","menu_timeout":5,"linux_screen":%v}`, on))
					ok := t.Run(fmt.Sprint(on), func(t *testing.T) {
						n.vm(t, vm, mac, true, 4096, "virtio-net-pci", "-cpu", "host", "-smp", "2")
						ip := n.waitLease(t, mac, 90*time.Second)
						asked := fetched(ip, "/client/next", "200")
						api(t, "PUT", "/v1/machines/"+mac, fmt.Sprintf(`{"next":%q}`, choice(get(t, "/boot.ipxe"), i.id)))
						logs.wait(t, "the menu", 120*time.Second, asked)
						w := &watchVM{t: t, n: n, vm: vm, mac: mac, api: api}
						if on && !w.wait("the Linux", 300*time.Second, func(s linuxScreen) bool { return s.Linux != nil }) {
							return
						}
						time.Sleep(100 * time.Second) // both the same: it is up, and our program has saved the first messages
						if on {                       // somebody has a console open, and works in it
							if m := api(t, "GET", "/clients/"+mac+"/messages", ""); strings.Count(m, "Linux version ") != 1 { // its journal, and not the kernel once more
								t.Errorf("the messages have the start %d times", strings.Count(m, "Linux version "))
							}
							l := w.screen().Linux.Login
							console := func() *exec.Cmd {
								return exec.Command("sudo", "ip", "netns", "exec", ns+"-router", "timeout", "300", "ssh", "-tt", "-F", "none", "-p", l.Port, "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null",
									l.User+":"+l.Password+"@"+l.Host)
							}
							dead := func(when string) { // none of ours may be there: systemd waits for it in the end
								t.Helper()
								look := console()
								look.Stdin = strings.NewReader("ps -eo stat=,ppid=,pid=,comm= | sed -n 's/^Z/dead:/p'; echo looked-$((1+1))\nexit\n")
								out, _ := look.CombinedOutput()
								if !strings.Contains(string(out), "looked-2") || strings.Contains(string(out), "dead: ") { // bash puts invisible marks before the line
									t.Errorf("%s: %s", when, out)
								}
							}
							dead("it is up")
							dead("after a console")
							ssh := console()
							in, _ := ssh.StdinPipe()
							if err := ssh.Start(); err != nil {
								t.Fatal(err)
							}
							defer func() { in.Close(); ssh.Process.Kill(); ssh.Wait() }()
							time.Sleep(3 * time.Second)
							if how == "desktop" {
								w.press("startx\r")
								w.wait("the desktop", 60*time.Second, func(s linuxScreen) bool { return s.Linux != nil && s.Linux.Graphics })
								time.Sleep(10 * time.Second)
								if w.picture() == nil { // its clock has seconds, so it never rests
									t.Error("no picture")
								}
								fmt.Fprint(in, "pkill xfce4-session\n")
								w.wait("the text again", 60*time.Second, func(s linuxScreen) bool { return s.Linux != nil && !s.Linux.Graphics })
								time.Sleep(3 * time.Second)
								dead("after a picture")
							}
							fmt.Fprint(in, "cat\n")
						}
						if i.tty2 {
							n.sendkeys(t, vm, "ctrl-alt-f2")
							time.Sleep(2 * time.Second)
						}
						before := logs.count(asked)
						if how == "desktop" {
							w.press("reboot\r")
						} else {
							n.sendkeys(t, vm, append(strings.Split(how, ""), "ret")...)
						}
						start := time.Now()
						for ended := false; !ended; time.Sleep(200 * time.Millisecond) {
							if how == "poweroff" {
								ended = exec.Command("sudo", "test", "-S", n.path(vm+".mon")).Run() != nil
							} else {
								ended = logs.count(asked) > before
							}
							if time.Since(start) > 150*time.Second {
								t.Fatalf("it does not end: %s", n.screendump(t, vm, vm+"-failed"))
							}
							if time.Since(start) > 12*time.Second && time.Since(start) < 12200*time.Millisecond && how != "poweroff" {
								t.Logf("after 12 s: %s", n.screendump(t, vm, vm))
							}
						}
						took[on] = time.Since(start)
						t.Logf("%s with our program %v: %s", how, on, took[on].Round(100*time.Millisecond))
					})
					if !ok {
						return
					}
				}
				if how == "reboot" {
					without = took[false]
				}
				if took[false] > 0 && took[true] > took[false]+3*time.Second { // 0: only this case was asked for
					t.Errorf("our program costs time: %s instead of %s", took[true], took[false])
				}
			})
		}
	}
}
