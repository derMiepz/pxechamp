//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// watchVM is a client whose Linux shows its screen in the web UI.
type watchVM struct {
	t       *testing.T
	n       *testnet
	vm, mac string
	api     func(t *testing.T, method, path, body string) string
	last    linuxScreen
}

type linuxScreen struct {
	Cols    int
	Rows    []string // with the colors of a terminal
	Picture string   // the path of the one behind the menu
	Linux   *struct {
		TTY             int
		Graphics, Chars bool
		Login           struct{ User, Host, Port, Password string }
	}
}

var colors = regexp.MustCompile("\x1b\\[[0-9;]*m")

func (s linuxScreen) String() string {
	if s.Linux == nil {
		return "(no Linux)"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "tty%d graphics=%v %dx%d\n", s.Linux.TTY, s.Linux.Graphics, s.Cols, len(s.Rows))
	for _, row := range s.Rows {
		b.WriteString(colors.ReplaceAllString(row, ""))
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// page is what the page of the machine gets (screen.mjs).
type page struct {
	Texts    []string
	Pictures []struct {
		W, H          int
		Areas, Photos []struct {
			X, Y, W, H int
			Pix        []byte
		}
		Strips [][]byte
	}
}

// page looks for some seconds, and presses keys on a graphical screen, as screen.mjs takes them.
func (w *watchVM) page(seconds string, keys ...any) (p page) {
	args := []string{"ip", "netns", "exec", ns + "-server", "env", "PATH=" + os.Getenv("PATH"), "node", "screen.mjs", w.n.path("cookies"), w.mac, seconds}
	for _, k := range keys {
		args = append(args, fmt.Sprint(k))
	}
	cmd := exec.Command("sudo", args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err == nil {
		err = json.Unmarshal(out, &p)
	}
	if err != nil {
		w.t.Error("screen.mjs: ", err)
	}
	return p
}

func (w *watchVM) screen() linuxScreen {
	var s linuxScreen
	if t := w.page("0.4").Texts; len(t) > 0 {
		json.Unmarshal([]byte(t[len(t)-1]), &s)
	}
	w.last = s
	return s
}

// picture puts together what the page shows of a graphical screen, nil when there is none.
func (w *watchVM) picture() (img *image.RGBA) {
	for _, p := range w.page("1.5").Pictures {
		if img == nil || img.Rect.Dx() != p.W || img.Rect.Dy() != p.H {
			img = image.NewRGBA(image.Rect(0, 0, p.W, p.H))
		}
		for _, a := range p.Areas {
			r := image.Rect(a.X, a.Y, a.X+a.W, a.Y+a.H)
			draw.Draw(img, r, &image.RGBA{Pix: a.Pix, Stride: 4 * a.W, Rect: r}, r.Min, draw.Src)
		}
		const strip, tile = 128, 64 // as in tiles.js
		var photos []image.Image
		for _, b := range p.Strips {
			m, err := jpeg.Decode(bytes.NewReader(b))
			if err != nil {
				w.t.Fatal(err)
			}
			photos = append(photos, m)
		}
		for i, a := range p.Photos {
			draw.Draw(img, image.Rect(a.X, a.Y, a.X+a.W, a.Y+a.H), photos[i/strip], image.Pt(0, i%strip*tile), draw.Src)
		}
	}
	return img
}

// rests waits until the picture stands still: a question, no progress bar.
func (w *watchVM) rests() {
	w.t.Helper()
	var last *image.RGBA
	since := time.Now()
	for start := since; time.Since(start) < 120*time.Second; time.Sleep(300 * time.Millisecond) {
		now := w.picture()
		if now == nil || last == nil || pixels(now, last) > 0 {
			last, since = now, time.Now()
		} else if time.Since(since) > 8*time.Second {
			return
		}
	}
	w.t.Errorf("the picture does not stand still: %s", w.n.screendump(w.t, w.vm, w.vm+"-failed"))
}

// sees waits until the page shows the same picture as the machine, and another one than before.
func (w *watchVM) sees(what string, before *image.RGBA) *image.RGBA {
	w.t.Helper()
	var file string
	different := 0
	for start := time.Now(); time.Since(start) < 30*time.Second; time.Sleep(300 * time.Millisecond) {
		web := w.picture()
		file = w.n.screendump(w.t, w.vm, w.vm+"-"+what)
		real, err := decode(file)
		if err != nil || web == nil || web.Rect.Empty() || web.Rect.Size() != real.Bounds().Size() {
			continue
		}
		machine := image.NewRGBA(web.Rect)
		draw.Draw(machine, machine.Rect, real, real.Bounds().Min, draw.Src)
		if different = pixels(web, machine); different < len(web.Pix)/4/1000 && (before == nil || pixels(web, before) > 0) { // a cursor blinks
			w.t.Logf("%s after %s, %d pixels different: %s", what, time.Since(start).Round(100*time.Millisecond), different, file)
			return web
		}
	}
	w.t.Errorf("the page does not show %s, %d pixels different: %s", what, different, file)
	return before
}

// pixels counts those that are not the same.
func pixels(a, b *image.RGBA) (n int) {
	if a.Rect != b.Rect {
		return len(a.Pix) / 4
	}
	for i := 0; i < len(a.Pix); i += 4 {
		if !bytes.Equal(a.Pix[i:i+4], b.Pix[i:i+4]) {
			n++
		}
	}
	return n
}

// tap presses keys on a graphical screen. The machine has a keyboard for them only while somebody looks.
func (w *watchVM) tap(keys ...any) { w.page(fmt.Sprintf("%.1f", 4+0.2*float64(len(keys))), keys...) }

func (w *watchVM) wait(what string, timeout time.Duration, ok func(linuxScreen) bool) bool {
	w.t.Helper()
	for start := time.Now(); time.Since(start) < timeout; time.Sleep(300 * time.Millisecond) {
		if ok(w.screen()) {
			w.t.Logf("%s after %s", what, time.Since(start).Round(100*time.Millisecond))
			return true
		}
	}
	w.t.Errorf("no %s within %s: %s\n%s", what, timeout, w.n.screendump(w.t, w.vm, w.vm+"-failed"), w.last)
	return false
}

func (w *watchVM) shows(text string, timeout time.Duration) bool {
	w.t.Helper()
	return w.wait(fmt.Sprintf("%q", text), timeout, func(s linuxScreen) bool { return strings.Contains(s.String(), text) })
}

func (w *watchVM) press(keys string) {
	b, _ := json.Marshal(map[string]string{"keys": keys})
	w.api(w.t, "POST", "/clients/"+w.mac+"/keys", string(b))
}

// enter types a line, in parts: 32 bytes are the limit.
func (w *watchVM) enter(line string) {
	for r := range slices.Chunk([]rune(line), 10) {
		w.press(string(r))
	}
	w.press("\r")
}

// tty switches the console.
func (w *watchVM) tty(n int) {
	w.api(w.t, "POST", "/clients/"+w.mac+"/keys", fmt.Sprintf(`{"tty":%d}`, n))
}

// shot saves what the machine and what the web UI shows, to compare.
func (w *watchVM) shot(name string) {
	w.t.Logf("%s: %s\n%s", name, w.n.screendump(w.t, w.vm, w.vm+"-"+name), w.screen())
}

// watchImages are the images of the experiment: what they do with the screen of Linux on.
var watchImages = []struct {
	id, target, args string
	memMiB           int
	try              func(w *watchVM)
}{
	{"debian-trixie", "", "", 1024, tryDebian},
	{"systemrescue", "", "", 4096, func(w *watchVM) {
		tryShell(w, "root@sysrescue", 240)
		tryPaste(w)
	}},
	{"alpine", "", "alpine_repo=http://10.99.0.2:7930/files/alpine-repo/alpine/main", 1024, tryAlpine},
	{"archlinux", "", "", 3072, func(w *watchVM) { tryShell(w, "root@archiso", 240) }},
	{"almalinux-10", "", "inst.text", 4096, tryAnaconda},
	{"almalinux-8", "", "inst.text", 4096, tryAnaconda},
	{"slackware", "", "", 2048, trySlackware},
	{"shredos", "", "", 2048, func(w *watchVM) { // its initramfs is inside the kernel
		if w.shows("nwipe", 120*time.Second) {
			w.shot("nwipe")
		}
	}},
	{"ubuntu-server", "", "", 4096, func(w *watchVM) {
		if w.shows("English", 300*time.Second) {
			w.shot("installer")
			w.press("\x1b[A")
			time.Sleep(2 * time.Second)
			w.shot("after-up")
			w.tty(2)
			time.Sleep(3 * time.Second)
			w.shot("tty2")
		}
	}},
	{"clonezilla", "", "", 2048, func(w *watchVM) {
		if w.shows("Select mode:", 240*time.Second) {
			w.shot("installer")
			w.press("\r")
			time.Sleep(5 * time.Second)
			w.shot("after-enter")
		}
	}},
}

// The Debian installer has no network before the questions for language, country and keyboard.
func debianQuestions(w *watchVM) {
	w.n.waitScreen(w.t, w.vm, 120*time.Second, installerShown)
	for range 3 {
		time.Sleep(4 * time.Second)
		w.n.sendkeys(w.t, w.vm, "ret")
	}
}

// tryDebian: the installer asks about the network, as the test network has no default route. It draws
// its text itself where it can, so the page shows a picture.
func tryDebian(w *watchVM) {
	graphical := func(s linuxScreen) bool { return s.Linux != nil && s.Linux.Graphics }
	if !w.wait("graphical screen", 60*time.Second, graphical) {
		return
	}
	w.rests()
	route := w.sees("route", nil)
	w.tap(105) // left, from No to Yes
	yes := w.sees("yes", route)
	w.tap(28)
	server := w.sees("name-server", yes)
	if !w.last.Linux.Chars {
		w.t.Error("the installer takes characters, but the page does not know")
	}
	w.press("10.9")
	w.sees("typed", server)
	w.tty(2)
	w.shows("activate this console", 10*time.Second)
	w.press("\r")
	time.Sleep(time.Second)
	probe(w, "")
	w.enter("cat /bin/user-params | head -n 40; echo; echo KEPT; user-params; echo rc $?")
	time.Sleep(time.Second)
	w.shot("user-params")
	w.tty(1)
	w.wait("graphical screen again", 10*time.Second, graphical)
	w.sees("back", nil)
}

// tryPaste: with a German keyboard on the machine a text arrives as it is, on the console and on the desktop.
func tryPaste(w *watchVM) {
	text := "zZyY-_/?@|\\{[]}~^`'\"#+*<>öÄß€é " + strings.Repeat("Pa$$w0rd! ", 20) + "end"
	same := func(file string) {
		w.enter("clear; printf %s '" + strings.ReplaceAll(text, "'", `'\''`) + "' | cmp - <(tr -d '\\n' <" + file + ") && echo same-$((40+2))")
		if !w.shows("same-42", 10*time.Second) {
			w.enter("clear; head -c 200 " + file + " | od -c")
			w.shot("different")
		}
	}
	w.enter("clear; loadkeys de; cat >/tmp/console")
	time.Sleep(2 * time.Second)
	w.enter(text)
	w.press("\x04")
	same("/tmp/console")
	// for each keyboard: the page plugs in a new one whenever it opens
	w.enter(`printf 'Section "InputClass"\nIdentifier "de"\nMatchIsKeyboard "on"\nOption "XkbLayout" "de"\nEndSection\n' >/etc/X11/xorg.conf.d/99-de.conf; startx`)
	if !w.wait("desktop", 60*time.Second, func(s linuxScreen) bool { return s.Linux != nil && s.Linux.Graphics }) {
		return
	}
	if w.last.Linux.Chars {
		w.t.Error("the desktop does not read the console")
	}
	time.Sleep(15 * time.Second) // it has a clock, so it never rests
	desktop := w.last.Linux.TTY
	w.tty(2)
	w.shows("root@sysrescue", 20*time.Second)
	w.enter("export DISPLAY=:0; xfce4-terminal -x sh -c 'cat >/tmp/desktop' &")
	time.Sleep(3 * time.Second)
	w.tty(desktop)
	time.Sleep(3 * time.Second)
	w.page("15", "de="+text)
	w.shot("pasted")
	w.tap(28, "29+32") // Enter, Ctrl+D
	w.tty(2)
	time.Sleep(time.Second)
	same("/tmp/desktop")
}

func tryShell(w *watchVM, prompt string, seconds int) {
	if w.shows(prompt, time.Duration(seconds)*time.Second) {
		w.shot("prompt")
		probe(w, "time dd if=/dev/vcsu bs=64k of=/dev/null; time dd if=/dev/vcsa bs=64k of=/dev/null; time sh -c ': >/dev/tty0'")
	}
}

func tryAlpine(w *watchVM) {
	if w.shows("login:", 180*time.Second) {
		w.shot("login")
		w.press("root\r")
		time.Sleep(2 * time.Second)
		probe(w, "")
	}
}

// trySlackware: its /init is a link.
func trySlackware(w *watchVM) {
	if !w.shows("keyboard map", 120*time.Second) {
		return
	}
	w.press("\r")
	if !w.shows("login:", 60*time.Second) {
		return
	}
	w.press("root\r")
	if !w.shows("root@slackware", 30*time.Second) {
		return
	}
	probe(w, "")
	w.enter("clear; setup")
	if w.shows("NO LINUX PARTITIONS", 30*time.Second) {
		for i := 0; i < 5 && strings.Contains(w.screen().String(), "DETECTED"); i++ { // UEFI: two of them
			w.press("\r")
			time.Sleep(2 * time.Second)
		}
		w.shows("Slackware Linux Setup", 10*time.Second)
		w.shot("setup")
	}
}

func tryAnaconda(w *watchVM) {
	if w.shows("text mode", 300*time.Second) || w.shows("Installation", time.Second) {
		w.shot("installer")
		w.press("\r")
		time.Sleep(3 * time.Second)
		w.shot("after-enter")
		w.press("\x022") // tmux: Ctrl+B, 2 is the shell
		time.Sleep(2 * time.Second)
		probe(w, "")
	}
}

// probe asks a root shell on the screen about the program: its process, memory, what others can read.
func probe(w *watchVM, more string) {
	w.press("clear\r")
	for _, cmd := range []string{
		"p=$(grep -l '^@pxe' /proc/[0-9]*/cmdline | cut -d/ -f3 | head -n 1)",
		"grep -E '^(Name|PPid|VmRSS)' /proc/$p/status",
		"uname -r; cat /proc/uptime",
		"grep -c pxechamp /proc/cmdline; ls -ld /init; free -m || free",
		"cut -d' ' -f14,15 /proc/$p/stat; echo done-$((40+2))",
	} {
		w.enter(cmd)
		time.Sleep(300 * time.Millisecond)
	}
	w.shows("done-42", 15*time.Second)
	w.shot("probe")
	time.Sleep(10 * time.Second) // idle
	w.enter("clear; cut -d' ' -f14,15 /proc/$p/stat; " + more)
	time.Sleep(4 * time.Second)
	w.shot("idle")
}

// named tells whether -run names what, so that the long ones stay out of the suite.
func named(what string) bool {
	return strings.Contains(flag.Lookup("test.run").Value.String(), what)
}

// TestLinuxScreen boots an image with the screen of Linux on, looks and types through the API. In the
// suite only Debian; one of the others: -run TestLinuxScreen/alpine/uefi. "secure" is UEFI with Secure Boot on.
func TestLinuxScreen(t *testing.T) {
	n := newTestnet(t)
	_, api := n.watchServer(t)
	for k, i := range watchImages {
		if !named(i.id) && i.id != "debian-trixie" {
			continue
		}
		t.Run(i.id, func(t *testing.T) {
			api(t, "PUT", "/entries/"+i.id, fmt.Sprintf(`{"enabled":true,"args":%q}`, i.args))
			for a, arch := range []string{"bios", "uefi", "secure"} {
				if arch == "secure" && !named(arch) {
					continue
				}
				t.Run(arch, func(t *testing.T) {
					vm, mac := strings.ReplaceAll(t.Name(), "/", "-"), fmt.Sprintf("52:54:00:99:%02x:%02x", k+1, a+1)
					extra := []string{"-cpu", "host", "-smp", "2"}
					if arch == "secure" {
						extra = append(extra, n.secureVM(t, vm, true)...)
					}
					nic := "virtio-net-pci"
					if i.id == "shredos" { // no driver for that one, and without a disk it ends
						nic = "e1000e"
						disk := n.path(vm + ".disk")
						sudo(t, "truncate", "-s", "1M", disk)
						extra = append(extra, "-drive", "file="+disk+",format=raw,if=virtio")
					}
					n.vm(t, vm, mac, arch != "bios", i.memMiB, nic, extra...)
					n.waitLease(t, mac, 90*time.Second)
					w := &watchVM{t: t, n: n, vm: vm, mac: mac, api: api}
					target := i.target
					if target == "" {
						target = choice(get(t, "/boot.ipxe"), i.id)
					}
					api(t, "PUT", "/v1/machines/"+mac, fmt.Sprintf(`{"next":%q}`, target))
					start := time.Now()
					if strings.HasPrefix(i.id, "debian") {
						debianQuestions(w)
					}
					if !w.wait("first screen", 900*time.Second, func(s linuxScreen) bool { return s.Linux != nil }) {
						t.Logf("log: %s", api(t, "GET", "/v1/machines/"+mac+"/log", ""))
						return
					}
					w.shot("first")
					i.try(w)
					t.Logf("all took %s, log: %s", time.Since(start).Round(time.Second), strings.ReplaceAll(api(t, "GET", "/v1/machines/"+mac+"/log", ""), "},{", "},\n{"))
				})
			}
		})
	}
	n.watch()
}
