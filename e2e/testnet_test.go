//go:build e2e

// The e2e tests run PXE clients in QEMU on an isolated network that cannot reach the real
// one: namespace pxechamp-e2e holds bridge br0 and the QEMU clients; a router namespace
// (10.99.0.1, a dnsmasq that only hands out addresses) and a server namespace (10.99.0.2,
// pxechamp) hang on br0 with a veth each. Needs root via sudo, KVM, qemu, ovmf and zbar-tools.
package e2e

import (
	"bufio"
	"cmp"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// ns is unique per run, so runs in parallel (other worktrees) do not collide; taps and
// veths live inside these namespaces.
var ns = fmt.Sprintf("pxechamp-e2e-%d", os.Getpid())

// cacheDir is the data directory of the e2e server, kept between runs, so each download
// happens once.
var cacheDir = cmp.Or(os.Getenv("PXECHAMP_E2E_DATA"), "/var/tmp/pxechamp-e2e")

var keep = flag.Bool("keep", false, "after a pass, keep everything up and forward VNC until Ctrl-C (with -run for one entry)")

type testnet struct {
	t      *testing.T
	dir    string
	router *logLines // dnsmasq output
	mu     sync.Mutex
	vms    []string

	beforeWindows func(vm, ip string) // see windowsSecure
	windowsNIC    string              // "" = e1000e
}

// logLines collects the output lines of a process, for tests to wait on.
type logLines struct {
	mu    sync.Mutex
	lines []string
}

// wait returns the first line that matches, polling until timeout.
func (l *logLines) wait(t *testing.T, what string, timeout time.Duration, match func(string) bool) string {
	t.Helper()
	return l.waitN(t, what, 1, timeout, match)
}

// waitN returns the nth line that matches: a machine that boots again fetches the same again.
func (l *logLines) waitN(t *testing.T, what string, nth int, timeout time.Duration, match func(string) bool) string {
	t.Helper()
	for deadline := time.Now().Add(timeout); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		l.mu.Lock()
		n := 0
		for _, s := range l.lines {
			if match(s) {
				n++
			}
			if n == nth {
				l.mu.Unlock()
				return s
			}
		}
		l.mu.Unlock()
	}
	t.Fatalf("no %s within %s", what, timeout)
	return ""
}

// count returns how many lines match so far.
func (l *logLines) count(match func(string) bool) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, s := range l.lines {
		if match(s) {
			n++
		}
	}
	return n
}

// tail returns the last n lines that match.
func (l *logLines) tail(n int, match func(string) bool) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, s := range l.lines {
		if match(s) {
			out = append(out, s)
		}
	}
	return strings.Join(out[max(0, len(out)-n):], "\n")
}

func sudo(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("sudo", args...).CombinedOutput(); err != nil {
		t.Fatalf("sudo %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// addNS creates namespace name (deleted at the end), with a veth eth0 at addr in br0 when addr is set.
func (n *testnet) addNS(name, addr string) {
	sudo(n.t, "ip", "netns", "add", name)
	n.t.Cleanup(func() { exec.Command("sudo", "ip", "netns", "del", name).Run() })
	sudo(n.t, "ip", "-n", name, "link", "set", "lo", "up")
	if addr == "" {
		return
	}
	port := "v-" + strings.TrimPrefix(name, ns+"-")
	sudo(n.t, "ip", "-n", ns, "link", "add", port, "type", "veth", "peer", "name", "eth0", "netns", name)
	sudo(n.t, "ip", "-n", ns, "link", "set", port, "master", "br0", "up")
	sudo(n.t, "ip", "-n", name, "addr", "add", addr, "dev", "eth0")
	sudo(n.t, "ip", "-n", name, "link", "set", "eth0", "up")
}

func newTestnet(t *testing.T) *testnet {
	n := &testnet{t: t, dir: t.TempDir()}
	n.addNS(ns, "")
	sudo(t, "ip", "-n", ns, "link", "add", "br0", "type", "bridge")
	sudo(t, "ip", "-n", ns, "link", "set", "br0", "up")
	n.addNS(ns+"-router", "10.99.0.1/24")
	n.addNS(ns+"-server", "10.99.0.2/24")

	// No router and no DNS option: the clients get an address and nothing else.
	args := []string{"/usr/sbin/dnsmasq", "--no-daemon", "--conf-file=/dev/null",
		"--port=0", "--interface=eth0", "--bind-interfaces", "--dhcp-range=10.99.0.200,10.99.0.250,1h",
		"--dhcp-option=3", "--dhcp-option=6", "--log-dhcp", "--log-facility=-",
		"--dhcp-leasefile=" + filepath.Join(n.dir, "leases"), "--pid-file="}
	for i := 1; i < 190; i++ { // from the pool, two clients that start together may be offered the same address
		args = append(args, fmt.Sprintf("--dhcp-host=52:54:00:99:00:%02x,10.99.0.%d", i, 9+i))
	}
	n.router = n.start(t, ns+"-router", "router", true, args...)
	return n
}

// start runs a command as root inside namespace netns until t ends, its output in
// DIR/NAME.log. With pipe it collects the output lines too, else it returns nil.
func (n *testnet) start(t *testing.T, netns, name string, pipe bool, args ...string) *logLines {
	cmd := exec.Command("sudo", append([]string{"ip", "netns", "exec", netns}, args...)...)
	log, err := os.Create(filepath.Join(n.dir, name+".log"))
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = log, log
	var lines *logLines
	if pipe {
		lines = &logLines{}
		pr, pw := io.Pipe()
		cmd.Stdout = io.MultiWriter(log, pw)
		cmd.Stderr = cmd.Stdout
		go func() {
			s := bufio.NewScanner(pr)
			for s.Scan() {
				lines.mu.Lock()
				lines.lines = append(lines.lines, s.Text())
				lines.mu.Unlock()
			}
		}()
		t.Cleanup(func() { pw.Close() })
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// sudo passes SIGTERM on to the command; a SIGKILL would orphan it.
	t.Cleanup(func() { cmd.Process.Signal(syscall.SIGTERM); cmd.Wait(); log.Close() })
	return lines
}

// vm starts a QEMU PXE client with memMiB of RAM on a new tap port of br0, until t ends
// (with -keep until the test ends). VNC listens on DIR/NAME.vnc, the monitor on
// DIR/NAME.mon. nic is the QEMU model of the network card, extra are more QEMU arguments;
// they go before the card, and pflash drives among them replace the usual OVMF. OVMF only
// offers network boot with an RNG device (like Proxmox).
func (n *testnet) vm(t *testing.T, name, mac string, uefi bool, memMiB int, nic string, extra ...string) {
	n.mu.Lock()
	tap := fmt.Sprintf("tap%d", len(n.vms))
	n.vms = append(n.vms, name)
	n.mu.Unlock()
	sudo(t, "ip", "-n", ns, "tuntap", "add", tap, "mode", "tap")
	sudo(t, "ip", "-n", ns, "link", "set", tap, "master", "br0", "up")
	args := []string{"qemu-system-x86_64", "-enable-kvm", "-m", fmt.Sprint(memMiB), "-nodefaults", "-vga", "std",
		"-display", "none", "-vnc", "unix:" + n.path(name+".vnc"),
		"-monitor", "unix:" + n.path(name+".mon") + ",server,nowait",
	}
	args = append(append(args, extra...),
		"-netdev", "tap,id=net0,ifname="+tap+",script=no,downscript=no",
		"-device", nic+",netdev=net0,bootindex=1,mac="+mac)
	if uefi {
		args = append(args, "-device", "virtio-rng-pci")
		if !strings.Contains(strings.Join(extra, " "), "if=pflash") {
			args = append(args, "-bios", "/usr/share/ovmf/OVMF.fd")
		}
	}
	owner := t
	if *keep {
		owner = n.t
	}
	n.start(owner, ns, name, false, args...)
	owner.Cleanup(func() {
		exec.Command("sudo", "ip", "-n", ns, "link", "del", tap).Run()
		n.mu.Lock()
		defer n.mu.Unlock()
		for i, v := range n.vms {
			if v == name {
				n.vms[i] = ""
			}
		}
	})
}

func (n *testnet) path(name string) string { return filepath.Join(n.dir, name) }

// dial connects to a unix socket that QEMU (root) creates, once it is there.
func (n *testnet) dial(t *testing.T, name string) net.Conn {
	for range 50 {
		if _, err := os.Stat(n.path(name)); err == nil {
			sudo(t, "chmod", "666", n.path(name))
			c, err := net.Dial("unix", n.path(name))
			if err != nil {
				t.Fatal(err)
			}
			return c
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("no socket %s", n.path(name))
	return nil
}

// monitor runs commands in the QEMU monitor of vm name and waits until they are done.
func (n *testnet) monitor(t *testing.T, name string, cmds ...string) {
	c := n.dial(t, name+".mon")
	defer c.Close()
	for _, cmd := range cmds {
		fmt.Fprintf(c, "%s\n", cmd)
	}
	fmt.Fprintf(c, "done-marker\n") // the error line for this tells us the commands are done
	c.SetReadDeadline(time.Now().Add(10 * time.Second))
	s := bufio.NewScanner(c)
	for s.Scan() && !strings.Contains(s.Text(), "unknown command: 'done-marker'") {
	}
}

// sendkeys types keys (QEMU names: down, ret, x) into vm name, one at a time.
func (n *testnet) sendkeys(t *testing.T, name string, keys ...string) {
	for _, k := range keys {
		n.monitor(t, name, "sendkey "+k)
		time.Sleep(150 * time.Millisecond)
	}
}

// screendump saves the screen of vm name as e2e/out/FILE.png (kept after the test).
func (n *testnet) screendump(t *testing.T, name, file string) string {
	os.MkdirAll("out", 0o755)
	png, _ := filepath.Abs(filepath.Join("out", file+".png"))
	tmp := fmt.Sprintf("%s.%d.tmp", png, os.Getpid()) // runs in parallel share out/
	os.Remove(tmp)
	n.monitor(t, name, "screendump "+tmp+" -f png")
	if st, err := os.Stat(tmp); err != nil || st.Size() == 0 {
		t.Fatalf("no screendump of %s: %v", name, err)
	}
	if err := os.Rename(tmp, png); err != nil {
		t.Fatal(err)
	}
	return png
}

// waitLease waits for the router to offer mac an address and returns that address. A UEFI
// PXE client takes no lease without a boot server, so the offer is what both kinds get.
func (n *testnet) waitLease(t *testing.T, mac string, timeout time.Duration) string {
	l := n.router.wait(t, "DHCP offer for "+mac, timeout, func(l string) bool {
		return strings.Contains(l, "DHCPOFFER") && strings.Contains(l, mac)
	})
	t.Log(l)
	f := strings.Fields(l)
	return f[len(f)-2]
}

// watch keeps everything up after a pass when -keep is set: VNC of the clients on
// 127.0.0.1:5901, 5902, … until Ctrl-C.
func (n *testnet) watch() {
	if !*keep {
		return
	}
	var ports []string
	for i, vm := range n.vms {
		if vm == "" {
			continue
		}
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", 5901+i))
		if err != nil {
			n.t.Fatal(err)
		}
		defer l.Close()
		n.dial(n.t, vm+".vnc").Close()
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				v, err := net.Dial("unix", n.path(vm+".vnc"))
				if err != nil {
					c.Close()
					continue
				}
				go func() { io.Copy(v, c); v.Close() }()
				go func() { io.Copy(c, v); c.Close() }()
			}
		}()
		ports = append(ports, fmt.Sprint(5901+i))
		fmt.Printf("%s  vnc 127.0.0.1:%d\n", vm, 5901+i)
	}
	fmt.Printf("logs in %s\nforward to the host:  vmchamp-forward %s\nCtrl-C stops and cleans up\n", n.dir, strings.Join(ports, " "))
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
}

func TestClientsGetAddress(t *testing.T) {
	n := newTestnet(t)
	for i, name := range []string{"bios", "uefi"} {
		mac := fmt.Sprintf("52:54:00:99:00:%02x", i+1)
		n.vm(t, name, mac, name == "uefi", 512, "virtio-net-pci")
		n.waitLease(t, mac, 60*time.Second)
	}
}
