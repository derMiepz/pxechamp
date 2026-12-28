//go:build e2e

package e2e

// The start test of one image for the night program (night/), which calls it with NIGHT_CASE. Like all tests
// it runs in e2e/, so helpers are found there. Each step writes its result to result.json in NIGHT_FOLDER at once.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

type nightCase struct {
	Image, Option, Arch string // arch: bios, uefi, secure
	Kind, Needs         string // kind: "" is the start, install, erase, zfs; needs: another image
	Mem, Limit          int    // MiB, seconds
}

type nightImage struct {
	ready     func(string) error // its picture is there
	text      string             // or this is on its text screen
	enter     string             // Enter answers this
	first     []int              // keys on a graphical screen after which nothing moves by itself
	chords    [][]int            // keys on a graphical screen after which it looks different
	keys      string             // the same on a text screen
	want      string             // that shows then, else any change
	click     [2]float64         // a click there changes much
	noMouse   bool
	startx    bool
	target    string
	disk      string
	cannotSSH bool
	noVirtio  bool
}

const down = "\x1b[B"

var (
	debianNight   = nightImage{ready: installerShown, text: "(?i)select a language|choose language|low memory", chords: [][]int{{108}}, keys: down, noMouse: true}
	anacondaText  = nightImage{text: "(?i)use text mode|make a selection|to begin installation", keys: "x"}
	anacondaNight = nightImage{ready: anacondaShown, chords: [][]int{{32}, {18}, {22}}, click: [2]float64{0.234, 0.383}} // d e u, Deutsch
	ubuntuNight   = nightImage{text: "English", keys: "\x1b[A"}
	desktop       = [][]int{{125}} // the menu
	proxmoxNight  = nightImage{ready: proxmoxShown, disk: "20G", chords: [][]int{{56, 34}}, click: [2]float64{0.961, 0.966}}
	nightImages   = map[string]nightImage{
		"ubuntu-desktop": {ready: shows(233, 84, 32), chords: desktop}, "ubuntu-desktop-26.04": {ready: shows(233, 84, 32), chords: desktop},
		"mint": {ready: shows(249, 196, 112), chords: desktop}, "cachyos": {chords: desktop}, "endeavouros": {chords: desktop}, "manjaro": {chords: desktop}, "artix": {chords: desktop}, "bazzite": anacondaNight, "void": {chords: [][]int{{56, 60}}}, "nobara": {disk: "40G", chords: [][]int{{108}}}, "gentoo": {text: "livecd", keys: "echo n-$((40+2))\r", want: "n-42"}, "kde-neon": {chords: desktop}, "omarchy": {first: []int{28}, chords: [][]int{{32}}, noMouse: true},
		"proxmox": proxmoxNight, "proxmox-datacenter-manager": proxmoxNight, "proxmox-mail-gateway": proxmoxNight, "proxmox-backup-server": proxmoxNight,
		"debian-trixie": debianNight, "debian-bookworm": debianNight, "debian-forky": debianNight, "debian-sid": debianNight,
		"fedora": anacondaNight, "fedora-rawhide": anacondaNight, "almalinux-10": anacondaNight, "almalinux-9": anacondaNight, "almalinux-8": anacondaNight, "oraclelinux-10": anacondaNight,
		"rockylinux-10": anacondaNight, "rockylinux-9": anacondaNight, "rockylinux-8": anacondaNight,
		"ubuntu-server": ubuntuNight, "ubuntu-server-26.04": ubuntuNight, "ubuntu-server-24.04": ubuntuNight, "ubuntu-server-22.04": ubuntuNight,
		"archlinux":           {text: "root@archiso", keys: "echo n-$((40+2))\r", want: "n-42"},
		"systemrescue":        {text: "root@sysrescue", keys: "echo n-$((40+2))\r", want: "n-42", startx: true, chords: [][]int{{56, 60}}, disk: "64M"},
		"systemrescue-zfs":    {text: "root@sysrescue", keys: "echo n-$((40+2))\r", want: "n-42", startx: true, chords: [][]int{{56, 60}}, disk: "64M"},
		"nixos":               {text: "nixos@nixos", keys: "echo n-$((40+2))\r", want: "n-42", cannotSSH: true},
		"slackware":           {text: "keyboard map", keys: "x"},
		"alpine":              {text: "login:|~ #|/ #|(?i)emergency", keys: "x"},
		"opensuse-leap":       {chords: [][]int{{15}}},
		"opensuse-tumbleweed": {chords: [][]int{{15}}},
		"clonezilla":          {text: "(?i)keyboard conf|select mode|start_clonezilla|start clonezilla", keys: down, disk: "64M"},
		"gparted":             {enter: "(?i)<ok>|which language|which mode", chords: [][]int{{68}}, disk: "64M"},
		"rescuezilla":         {ready: shows(52, 82, 120), chords: [][]int{{15}}, disk: "64M"},
		"grml":                {text: "(?i)quick ?config|grml", keys: down, disk: "64M"},
		"kali":                {ready: kaliShown, chords: [][]int{{108}}},
		"parrot":              {ready: parrotShown, chords: [][]int{{28}}},
		"truenas":             {text: "(?i)install/upgrade|console setup", keys: down},
		"zfsbootmenu":         {text: "(?i)zfsbootmenu|zfs:|zpool|~ #|pool", keys: "x", disk: "64M"},
		"shredos":             {text: "(?i)disks and partitions", keys: " ", want: "wipe]", disk: "1M", noVirtio: true},
		"hwtest":              {text: "(?i)hardware test|memory", target: "hwtest/1-min", disk: "1M"},
	}
)

type night struct {
	*watchVM
	t     *testing.T
	c     nightCase
	im    nightImage
	steps [][2]string
	keys  io.WriteCloser // to the page of viewer
	logs  *logLines
	yaml  string // entry.yaml
	args  string // more kernel arguments
}

// set notes the result of a step: ok, FAIL or something to know.
func (r *night) set(step, format string, a ...any) {
	v := fmt.Sprintf(format, a...)
	r.t.Logf("%s: %s", step, v)
	if i := slices.IndexFunc(r.steps, func(s [2]string) bool { return s[0] == step }); i >= 0 {
		r.steps[i][1] = v
	} else {
		r.steps = append(r.steps, [2]string{step, v})
	}
	b, _ := json.Marshal(r.steps)
	os.WriteFile(folder("result.tmp"), b, 0o644)
	os.Rename(folder("result.tmp"), folder("result.json"))
}

// folder is where the report looks for what a case leaves. Pictures go to out/, as in all tests.
func folder(name string) string { return filepath.Join(os.Getenv("NIGHT_FOLDER"), name) }

var (
	helper   = regexp.MustCompile(`"((?:\.\./)+[\w./-]+|[\w-]+\.(?:mjs|js|py|sh))"`) // in a test
	imported = regexp.MustCompile(`(?m)^(?:import|export) .*from '(\.[^']+)'`)       // in a helper
)

// TestNightReady runs first in a night: every file that the tests and their helpers name is there, from
// the directory in which the cases run.
func TestNightReady(t *testing.T) {
	files, _ := filepath.Glob("*_test.go")
	if len(files) == 0 {
		t.Fatal("FAIL the tests do not run in e2e/")
	}
	seen := map[string]bool{}
	for i := 0; i < len(files); i++ {
		b, err := os.ReadFile(files[i])
		if err != nil {
			t.Errorf("FAIL %v", err)
		}
		names, dir := helper, ""
		if !strings.HasSuffix(files[i], ".go") {
			names, dir = imported, filepath.Dir(files[i])
		}
		for _, m := range names.FindAllStringSubmatch(string(b), -1) {
			f := filepath.Join(dir, m[1])
			if st, err := os.Stat(f); err != nil {
				t.Errorf("FAIL %s needs %v", files[i], err)
			} else if !seen[f] && !st.IsDir() && strings.HasSuffix(f, "js") {
				files = append(files, f)
			}
			seen[f] = true
		}
	}
	t.Logf("%d files are there", len(seen))
}

func (r *night) call(method, path, body string) (string, error) {
	out, err := exec.Command("sudo", "ip", "netns", "exec", ns+"-server", "curl", "-sS", "-m", "20", "--fail-with-body", "-X", method,
		"-b", r.n.path("cookies"), "--json", body, "http://10.99.0.2:7930/api"+path).CombinedOutput()
	return string(out), err
}

// input sends keys and moves of the mouse through the page that viewer has open.
func (r *night) input(events ...[3]any) error {
	b, _ := json.Marshal(events)
	_, err := fmt.Fprintf(r.keys, "%s\n", b)
	return err
}

func (r *night) chord(keys []int) error {
	var e [][3]any
	for _, k := range keys {
		e = append(e, [3]any{"k", k, 1})
	}
	for _, k := range slices.Backward(keys) {
		e = append(e, [3]any{"k", k, 0})
	}
	return r.input(e...)
}

func (r *night) point(x, y float64, click bool) error {
	e := [][3]any{{"p", int(x * 65535), int(y * 65535)}}
	if click {
		e = append(e, [3]any{"b", 0, 1}, [3]any{"b", 0, 0})
	}
	return r.input(e...)
}

// viewer is somebody who has the page open until stop.
func (r *night) viewer() (stop func()) {
	cmd := exec.Command("sudo", "ip", "netns", "exec", ns+"-server", "env", "PATH="+os.Getenv("PATH"), "node", "viewer.mjs", r.n.path("cookies"), r.mac)
	cmd.Stderr = os.Stderr
	r.keys, _ = cmd.StdinPipe()
	if err := cmd.Start(); err != nil {
		r.t.Fatal(err)
	}
	var once sync.Once
	stop = func() { once.Do(func() { r.keys.Close(); cmd.Wait() }) }
	r.t.Cleanup(stop)
	return stop
}

func rgba(img image.Image) *image.RGBA {
	to := image.NewRGBA(image.Rectangle{Max: img.Bounds().Size()})
	draw.Draw(to, to.Rect, img, img.Bounds().Min, draw.Src)
	return to
}

// far tells whether two pixels differ more than JPEG does.
func far(a, b []byte) bool {
	for i := range 3 {
		if max(a[i], b[i])-min(a[i], b[i]) > 48 {
			return true
		}
	}
	return false
}

// background is the most frequent color.
func background(img *image.RGBA) (back [3]byte) {
	count := map[[3]byte]int{}
	for i := 0; i < len(img.Pix); i += 4 {
		count[[3]byte(img.Pix[i:])]++
	}
	for c, n := range count {
		if n > count[back] {
			back = c
		}
	}
	return back
}

// apart returns which part of the pixels differs, and which part of those that are not background in b.
func apart(a, b *image.RGBA) (all, content float64) {
	if a.Rect != b.Rect || a.Rect.Empty() {
		return 1, 1
	}
	back := background(b)
	n, inside, wrong := 0, 0, 0
	for i := 0; i < len(b.Pix); i += 4 {
		f, c := far(a.Pix[i:], b.Pix[i:]), far(b.Pix[i:], back[:])
		if f {
			n++
		}
		if c {
			inside++
			if f {
				wrong++
			}
		}
	}
	return float64(4*n) / float64(len(b.Pix)), float64(wrong) / float64(max(inside, 1))
}

func (r *night) dump(name string) *image.RGBA {
	img, err := decode(r.n.screendump(r.t, r.vm, name))
	if err != nil {
		return image.NewRGBA(image.Rectangle{})
	}
	return rgba(img)
}

// empty: one color, or nearly.
func empty(img *image.RGBA) bool {
	flat := image.NewRGBA(img.Rect)
	b := background(img)
	draw.Draw(flat, flat.Rect, image.NewUniform(color.RGBA{b[0], b[1], b[2], 255}), image.Point{}, draw.Src)
	all, _ := apart(flat, img)
	return img.Rect.Empty() || all < 0.002
}

// same compares the page with the screen of the VM until they agree.
func (r *night) same(p *watchVM, name string, limit time.Duration) string {
	best, size := 1.0, ""
	for start := time.Now(); time.Since(start) < limit; time.Sleep(500 * time.Millisecond) {
		web, vm := p.picture(), r.dump(name)
		if web == nil || web.Rect.Empty() {
			size = "no picture on the page"
			continue
		}
		if web.Rect != vm.Rect {
			size = fmt.Sprintf("page %v, VM %v", web.Rect.Max, vm.Rect.Max)
			continue
		}
		all, content := apart(web, vm)
		best, size = min(best, all), ""
		if all < 0.02 && content < 0.3 {
			return fmt.Sprintf("ok, %.2f%% differ", 100*all)
		}
	}
	r.save(p.picture(), name+"-page")
	if size != "" {
		return "FAIL " + size
	}
	return fmt.Sprintf("FAIL %.1f%% differ at best", 100*best)
}

// settle waits until the picture nearly stands still.
func (r *night) settle(limit time.Duration) *image.RGBA {
	last := r.picture()
	for start := time.Now(); time.Since(start) < limit; {
		time.Sleep(2 * time.Second)
		now := r.picture()
		if now != nil && last != nil {
			if all, _ := apart(now, last); all < 0.002 {
				return now
			}
		}
		last = now
	}
	return last
}

// installed runs a command in the installed system, by SSH with our key at its newest address. "" = no login.
func (r *night) installed(cmd string) string {
	ip := ""
	b, _ := exec.Command("sudo", "cat", r.n.path("router.log")).Output()
	for _, m := range regexp.MustCompile("DHCPACK\\(eth0\\) ([0-9.]+) "+r.mac).FindAllStringSubmatch(string(b), -1) {
		ip = m[1]
	}
	if ip == "" {
		return ""
	}
	out, err := r.ssh("root@"+ip, "22", cmd).CombinedOutput()
	if err != nil {
		r.t.Logf("ssh %s: %v %s", ip, err, out)
		return ""
	}
	return string(out)
}

func (r *night) ssh(to, port string, more ...string) *exec.Cmd {
	return exec.Command("sudo", append([]string{"ip", "netns", "exec", ns + "-router", "timeout", "60", "ssh", "-F", "none", "-i", r.n.path("key"), "-p", port,
		"-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null", "-o", "LogLevel=ERROR", "-o", "ConnectTimeout=6", "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes", to}, more...)...)
}

// guest runs a script in the Linux that was booted, through the console of PXEChamp. "" = no login. That
// console is only a shell for a terminal, so the script goes to a sh that reads from a pipe.
func (r *night) guest(script string) string {
	cmd := r.ssh(strings.ReplaceAll(r.mac, ":", "")+"@10.99.0.2", "2222", "-tt")
	in, _ := cmd.StdinPipe()
	go func() {
		io.WriteString(in, "stty -echo; cat | sh; exit\n")
		time.Sleep(1500 * time.Millisecond)
		io.WriteString(in, "echo NIGHT-\"BEGIN\"\n"+script+"\n")
		in.Close()
	}()
	out, err := cmd.CombinedOutput()
	_, answer, ok := strings.Cut(strings.ReplaceAll(string(out), "\r", ""), "NIGHT-BEGIN\n")
	if !ok {
		r.t.Logf("console: %v %s", err, out)
	}
	return answer
}

// ready waits until the image is where it is of use, and says whether that is a picture.
func (r *night) ready(limit time.Duration) (graphical, ok bool) {
	since, pressed := time.Time{}, time.Time{}
	text, enter := regexp.MustCompile(r.im.text), regexp.MustCompile(r.im.enter)
	start := time.Now()
	for ; time.Since(start) < limit; time.Sleep(2 * time.Second) {
		s := r.screen()
		switch {
		case s.Linux == nil:
		case s.Linux.Graphics:
			if since.IsZero() {
				since = time.Now()
			}
			file := r.n.screendump(r.t, r.vm, "ready")
			if r.im.ready != nil && r.im.ready(file) == nil || time.Since(since) > 90*time.Second && !empty(r.dump("ready")) {
				r.settle(40 * time.Second)
				r.set("ready", "ok, graphical after %s", time.Since(start).Round(time.Second))
				return true, true
			}
		default:
			since = time.Time{}
			if r.im.text != "" && text.MatchString(s.String()) {
				time.Sleep(3 * time.Second)
				if s = r.screen(); s.Linux != nil && !s.Linux.Graphics {
					r.set("ready", "ok, text after %s", time.Since(start).Round(time.Second))
					return false, true
				}
			}
			if r.im.enter != "" && enter.MatchString(s.String()) && time.Since(pressed) > 5*time.Second {
				pressed = time.Now()
				r.call("POST", "/clients/"+r.mac+"/keys", `{"keys":"\r"}`)
			}
		}
	}
	r.set("ready", "FAIL not within %s", limit)
	r.t.Logf("screen: %s\nVM: %s", r.last, r.n.screendump(r.t, r.vm, "failed"))
	return false, false
}

// mouse moves the pointer: it has to be gone at the first place and there at the second.
func (r *night) mouse() (result string) {
	for i, wait := range []time.Duration{1200, 3000, 6000} {
		if result = r.pointer(wait * time.Millisecond); strings.HasPrefix(result, "ok") {
			if i > 0 {
				result += fmt.Sprintf(", but only at try %d", i+1)
			}
			break
		}
	}
	return result
}

func (r *night) pointer(wait time.Duration) string {
	places := [][2]float64{{0.31, 0.37}, {0.62, 0.55}, {0.45, 0.8}}
	var pics []*image.RGBA
	for _, p := range places {
		if err := r.point(p[0], p[1], false); err != nil {
			return "FAIL " + err.Error()
		}
		time.Sleep(wait)
		img := r.picture()
		if img == nil || img.Rect.Empty() {
			return "FAIL no picture"
		}
		pics = append(pics, img)
	}
	moved := func(i, j int, at [2]float64) bool {
		a, b := pics[i], pics[j]
		if a.Rect != b.Rect {
			return false
		}
		n, x, y := 0, int(at[0]*float64(a.Rect.Dx())), int(at[1]*float64(a.Rect.Dy()))
		area := image.Rect(x-24, y-24, x+40, y+40).Intersect(a.Rect)
		for yy := area.Min.Y; yy < area.Max.Y; yy++ {
			for xx := area.Min.X; xx < area.Max.X; xx++ {
				if o := a.PixOffset(xx, yy); far(a.Pix[o:], b.Pix[o:]) {
					n++
				}
			}
		}
		return n > 15
	}
	right := 0
	for i, p := range places {
		if moved(i, (i+1)%len(places), p) {
			right++
		}
	}
	if right < 2 {
		for i, img := range pics {
			r.save(img, fmt.Sprintf("mouse-%d", i))
		}
		r.t.Logf("mouse: %d of 3. %s %s", right, r.guest("cat /proc/bus/input/devices | grep -A5 -i pxechamp; cat /sys/kernel/debug/dri/*/state | head -90"), r.n.screendump(r.t, r.vm, "mouse-vm"))
		return fmt.Sprintf("FAIL pointer seen at %d of 3 places", right)
	}
	return fmt.Sprintf("ok, pointer seen at %d of 3 places", right)
}

// changes tells how many pixels change after do, more than by itself.
func (r *night) changes(do func() error) (int, error) {
	count := func(a, b *image.RGBA) (n int) { // of the VM itself, which is exact: the frame around a button is faint
		if a.Rect != b.Rect {
			return a.Rect.Dx() * a.Rect.Dy()
		}
		for i := 0; i < len(a.Pix); i += 4 {
			if [3]byte(a.Pix[i:]) != [3]byte(b.Pix[i:]) {
				n++
			}
		}
		return n
	}
	a := r.dump("before")
	time.Sleep(3 * time.Second)
	b := r.dump("before")
	for i := 0; i < 8 && count(a, b) > 0; i++ { // a button that the pointer has left fades
		time.Sleep(3 * time.Second)
		a, b = b, r.dump("before")
	}
	if err := do(); err != nil {
		return 0, err
	}
	time.Sleep(3 * time.Second)
	return count(b, r.dump("after")) - 3*count(a, b), nil
}

func (r *night) typing() (result string) {
	for range 4 { // it may still be starting
		if result = r.typed(); !strings.HasPrefix(result, "FAIL") {
			break
		}
		time.Sleep(8 * time.Second)
	}
	if strings.HasPrefix(result, "FAIL") {
		r.n.screendump(r.t, r.vm, "keys-failed")
		r.t.Logf("screen: %s", r.last)
	}
	return result
}

func (r *night) typed() string {

	if r.im.keys == "" {
		return "-"
	}
	start := r.screen()
	before := start.String()
	if strings.HasSuffix(r.im.keys, "\r") {
		r.enter(strings.TrimSuffix(r.im.keys, "\r"))
	} else {
		r.press(r.im.keys)
	}
	for range 20 {
		time.Sleep(500 * time.Millisecond)
		s := r.screen().String()
		if r.im.want != "" && strings.Contains(s, r.im.want) || r.im.want == "" && s != before {
			return "ok"
		}
	}
	if r.im.want == "" { // the colors tell which line is picked
		if fmt.Sprint(start.Rows) != fmt.Sprint(r.screen().Rows) {
			return "ok, other colors"
		}
		return "FAIL nothing changes"
	}
	return "FAIL no " + r.im.want
}

func (r *night) chords() string {
	n, err := r.changes(func() error {
		for _, c := range r.im.chords {
			if err := r.chord(c); err != nil {
				return err
			}
			time.Sleep(200 * time.Millisecond)
		}
		return nil
	})
	if err != nil {
		return "FAIL " + err.Error()
	}
	if n < 60 {
		r.n.screendump(r.t, r.vm, "keys-failed")
		return fmt.Sprintf("FAIL nothing changes (%d pixels)", n)
	}
	return fmt.Sprintf("ok, %d pixels change", n)
}

func (r *night) show(graphical bool, name string) {
	if graphical {
		same := r.same(r.watchVM, name, 40*time.Second)
		r.set("picture", "%s", same)
		if p := r.picture(); p != nil {
			r.set("size", "%dx%d", p.Rect.Dx(), p.Rect.Dy())
		}
		if strings.HasPrefix(same, "FAIL") {
			r.t.Logf("facts: %s\nmore: %s", r.facts(), r.guest("ls -l /usr/lib*/libEGL* /usr/lib*/libGLES* /usr/lib*/*/libEGL* /usr/lib*/*/libGLES* /usr/lib*/dri/*swrast* /usr/lib*/libgallium* 2>/dev/null; ldd --version | head -1; getenforce; id -Z; (journalctl -b --no-pager; dmesg) 2>/dev/null | grep -i -E 'avc|denied' | grep -i -E 'pxe|egl|memfd|dri' | tail -12; head -80 /sys/kernel/debug/dri/*/state; ps -ef | grep -i -E 'xorg|xinit|/X |proxinst' ; grep -E 'EE|WW|modeset|onnect' $(ls -t /var/log/Xorg.*.log /root/.local/share/xorg/*.log 2>/dev/null | head -1) | head -60; dmesg | grep -i -E 'drm|virtio_gpu|fb' | tail -30; true"))
		}
		if !r.im.noMouse {
			r.set("mouse", "%s", r.mouse())
		}
		if r.im.chords != nil {
			r.set("keys", "%s", r.chords())
		}
		if r.im.click[0] > 0 {
			n, err := r.changes(func() error { return r.point(r.im.click[0], r.im.click[1], true) })
			if err != nil || n < 300 {
				r.set("click", "FAIL %d pixels change, %v", n, err)
			} else {
				r.set("click", "ok, %d pixels change", n)
			}
		}
		return
	}
	r.set("picture", "text")
	r.t.Logf("%s: %s\nscreen: %s", name, r.n.screendump(r.t, r.vm, name), r.screen())
	r.set("keys", "%s", r.typing())
}

// back ends X: the page has to show the text console again by itself, and take keys there.
func (r *night) back() string {
	r.guest("pkill -x Xorg || killall Xorg; true")
	for start := time.Now(); time.Since(start) < 30*time.Second; time.Sleep(time.Second) {
		if s := r.screen(); s.Linux == nil || s.Linux.Graphics {
			continue
		}
		time.Sleep(3 * time.Second)
		r.enter("echo again-$((50+5))")
		time.Sleep(2 * time.Second)
		s := r.screen()
		r.n.screendump(r.t, r.vm, "back")
		if s.Linux != nil && !s.Linux.Graphics && strings.Contains(s.String(), "again-55") {
			return "ok, text again and takes keys"
		}
		r.t.Logf("after X: %s", s)
		return "FAIL text again, but no keys"
	}
	return "FAIL still graphical"
}

func (r *night) facts() string {
	return r.guest("cat /proc/partitions; cat /proc/cmdline")
}

func (r *night) save(img *image.RGBA, name string) {
	if img == nil || img.Rect.Empty() {
		return
	}
	if f, err := os.Create("out/" + name + ".png"); err == nil {
		png.Encode(f, img)
		f.Close()
	}
}

func (r *night) dir(id string) string { return filepath.Join(os.Getenv("NIGHT_DIR"), id) }

// boot starts the machine up to the kernel: by the keys of the boot menu, or, with an option or Secure
// Boot, as its next boot.
func (r *night) boot() answers {
	n, c := newTestnet(r.t), r.c
	r.n = n
	data, files := n.path("data"), c.Image
	r.t.Cleanup(func() { exec.Command("sudo", "rm", "-rf", data).Run() })
	if m := regexp.MustCompile("(?m)^uses: *(\\S+)").FindStringSubmatch(r.yaml); m != nil {
		files = m[1]
	}
	os.MkdirAll(filepath.Join(data, "entries"), 0o755)
	for _, id := range []string{files, c.Needs} {
		if id != "" {
			os.Symlink(filepath.Join(cacheDir, "entries", id), filepath.Join(data, "entries", id))
		}
	}
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", n.path("key")).CombinedOutput(); err != nil {
		r.t.Fatalf("%v %s", err, out)
	}
	pub, _ := os.ReadFile(n.path("key.pub"))
	var a answers
	if c.Kind == "install" {
		a, _ = answersFor(c.Image, strings.TrimSpace(string(pub)))
		r.args = strings.TrimSpace(r.args + " " + a.args)
		r.putAnswers(data, a)
	}
	r.logs, r.api = n.loggedIn(r.dir("bin/pxechamp"), data)
	r.api(r.t, "PUT", "/entries/"+c.Image, fmt.Sprintf(`{"enabled":true,"args":%q}`, r.args))
	if c.Needs != "" {
		r.api(r.t, "PUT", "/entries/"+c.Needs, `{"enabled":true}`)
	}
	r.api(r.t, "POST", "/install/keys", fmt.Sprintf(`{"key":%q,"name":"night"}`, strings.TrimSpace(string(pub))))

	vga, nic := map[string]string{"bios": "VGA", "uefi": "virtio-vga", "secure": "virtio-vga"}[c.Arch], "virtio-net-pci"
	if r.im.noVirtio {
		nic, vga = "e1000e", "VGA"
	}
	extra := []string{"-cpu", "host", "-smp", "2", "-vga", "none", "-device", vga}
	if c.Kind == "zfs" {
		extra = append(extra, "-serial", "file:"+n.path("serial"))
	}
	if c.Arch == "secure" {
		extra = append(extra, n.secureVM(r.t, r.vm, true)...)
	}
	if size := r.im.disk; size != "" {
		disk := n.path("vm.disk")
		sudo(r.t, "truncate", "-s", size, disk)
		if c.Image == "shredos" {
			sudo(r.t, "sh", "-c", "yes full | head -c "+size+" > "+disk)
		}
		extra = append(extra, "-drive", "if=none,id=d0,format=raw,cache=unsafe,discard=unmap,file="+disk, "-device", "virtio-blk-pci,drive=d0,bootindex=2")
	}
	n.vm(r.t, r.vm, r.mac, c.Arch != "bios", c.Mem, nic, extra...)
	ip := n.waitLease(r.t, r.mac, 120*time.Second)
	menu := fetched(ip, "/client/next", "200")
	r.logs.wait(r.t, "boot menu", 180*time.Second, menu)
	time.Sleep(2 * time.Second)
	n.sendkeys(r.t, r.vm, "x") // stops the countdown
	if err := splashShown(n.screendump(r.t, r.vm, "menu")); err != nil {
		r.set("menu", "FAIL %v", err)
	} else {
		r.set("menu", "ok")
	}
	target := c.Image
	if o := r.im.target; o != "" {
		target = o
	}
	if c.Option != "" {
		target = c.Image + "/" + c.Option
	}
	if target == c.Image {
		target = choice(get(r.t, "/boot.ipxe"), c.Image) // of those that ask, the first
	}

	if c.Option == "" && r.im.target == "" && c.Arch != "secure" {
		items := menuItems(get(r.t, "/boot.ipxe"), map[string]string{"bios": "pcbios", "uefi": "efi"}[c.Arch])
		down := slices.Index(items, c.Image) - slices.Index(items, "local")
		n.sendkeys(r.t, r.vm, append(slices.Repeat([]string{"down"}, down), "ret")...)
		if target != c.Image { // it asks, and the default is marked
			time.Sleep(time.Second)
			n.screendump(r.t, r.vm, "choice")
			n.sendkeys(r.t, r.vm, "ret")
		}
	} else {
		r.api(r.t, "PUT", "/v1/machines/"+r.mac, fmt.Sprintf(`{"next":%q}`, target))
		n.monitor(r.t, r.vm, "system_reset")
	}
	return a
}

// started waits for our program in the Linux.
func (r *night) started() bool {
	limit := time.Duration(r.c.Limit/3) * time.Second
	for start := time.Now(); time.Since(start) < limit; time.Sleep(time.Second) {
		if r.screen().Linux != nil {
			r.set("start", "ok, screen after %s", time.Since(start).Round(time.Second))
			return true
		}
		if r.t.Failed() { // the page itself could not be read, waiting does not help
			r.set("start", "FAIL the page of the machine could not be read, see the log")
			return false
		}
	}
	log, _ := r.call("GET", "/v1/machines/"+r.mac+"/log", "")
	r.set("start", "FAIL no screen in the web UI within %s", limit)
	r.t.Logf("log: %s, VM: %s", log, r.n.screendump(r.t, r.vm, "failed"))
	return false
}

// look checks that the page shows what the VM shows, and that mouse and keys arrive.
func (r *night) look() {
	stop := r.viewer()
	defer stop()
	graphical, ok := r.ready(time.Duration(r.c.Limit/2) * time.Second)
	if bad := r.logs.tail(5, func(l string) bool {
		s := field(l, "status")
		return strings.Contains(l, "msg=http") && strings.HasPrefix(field(l, "path"), "/files/") && s != "" && s >= "500"
	}); bad != "" {
		r.set("files", "FAIL %s", bad)
	}
	if !ok {
		return
	}
	if !r.im.cannotSSH {
		if facts := r.facts(); facts == "" {
			r.set("ssh", "no login")
		} else if r.im.disk != "" {
			if regexp.MustCompile("(?m) (vd|sd|nvme)\\w*$").MatchString(facts) {
				r.set("disk", "ok, it sees the virtual disk")
			} else {
				r.set("disk", "FAIL no disk: %.300s", facts)
			}
		}
	}
	if r.im.first != nil {
		r.chord(r.im.first)
		r.settle(20 * time.Second)
	}
	r.show(graphical, "screen")
	if r.c.Image == "shredos" { // nothing may be erased by itself
		time.Sleep(90 * time.Second)
		out, _ := exec.Command("sudo", "sh", "-c", "yes full | head -c 1M | cmp - "+r.n.path("vm.disk")).CombinedOutput()
		r.set("not erased", "%s", map[bool]string{true: "ok, the disk is as it was after 90 s", false: "FAIL the disk has changed: " + string(out)}[len(out) == 0])
	}
	if r.im.startx && !graphical {
		r.enter("startx")
		time.Sleep(25 * time.Second)
		if s := r.screen(); s.Linux == nil || !s.Linux.Graphics {
			r.set("startx", "FAIL still text")
			r.n.screendump(r.t, r.vm, "failed")
			return
		}
		r.settle(40 * time.Second)
		r.set("startx", "ok")
		r.show(true, "desktop")
		r.set("back", "%s", r.back())
	}
}

// internet is an HTTP proxy for the VM, only to public addresses. It listens in the router of the test network.
func (r *night) internet() {
	d := &net.Dialer{Timeout: 20 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		a, err := netip.ParseAddrPort(address)
		if ip := a.Addr().Unmap(); err != nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip) || a.Port() != 80 && a.Port() != 443 {
			return errors.New("not in the internet: " + address)
		}
		return nil
	}}
	transport := &http.Transport{DialContext: d.DialContext, Proxy: nil}
	l, err := net.Listen("unix", r.n.path("proxy.sock"))
	if err != nil {
		r.t.Fatal(err)
	}
	s := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Method == "CONNECT" {
			ctx, cancel := context.WithTimeout(q.Context(), 25*time.Second)
			defer cancel()
			to, err := d.DialContext(ctx, "tcp4", q.Host)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			w.WriteHeader(http.StatusOK)
			from, buf, err := http.NewResponseController(w).Hijack()
			if err != nil {
				to.Close()
				return
			}
			go func() { io.Copy(to, buf); to.Close() }()
			io.Copy(from, to)
			from.Close()
			return
		}
		if q.URL.Host == "10.99.0.2:7930" { // PXEChamp itself, which some installers ask through the proxy, too
			dir, path := r.n.path("data"), q.URL.Path
			if p, ok := strings.CutPrefix(path, "/files/"+r.c.Image+"/"); ok {
				dir, path = filepath.Join(cacheDir, "entries", r.c.Image, "current"), "/"+p
			} else if p, ok := strings.CutPrefix(path, "/files/night/"); ok {
				dir, path = pluginDir(dir, "night"), "/"+p
			} else {
				http.NotFound(w, q)
				return
			}
			q.URL.Path = path
			http.FileServer(http.Dir(dir)).ServeHTTP(w, q)
			return
		}
		q.RequestURI = ""
		a, err := transport.RoundTrip(q)
		// a mirror that wants HTTPS: the installer has no proxy for that, so it gets the answer from there
		for range 5 {
			if err != nil || q.Method != "GET" && q.Method != "HEAD" || a.StatusCode/100 != 3 || !strings.HasPrefix(a.Header.Get("Location"), "https://") {
				break
			}
			a.Body.Close()
			next, bad := http.NewRequestWithContext(q.Context(), q.Method, a.Header.Get("Location"), nil)
			if bad != nil {
				err = bad
				break
			}
			next.Header = q.Header
			a, err = transport.RoundTrip(next)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer a.Body.Close()
		for k, v := range a.Header {
			w.Header()[k] = v
		}
		w.WriteHeader(a.StatusCode)
		io.Copy(w, a.Body)
	})}
	go s.Serve(l)
	r.t.Cleanup(func() { s.Close() })
	r.n.start(r.t, ns+"-router", "proxy", false, "socat", "TCP-LISTEN:3128,bind=10.99.0.1,fork,reuseaddr", "UNIX-CONNECT:"+r.n.path("proxy.sock"))
}

func TestNight(t *testing.T) {
	var c nightCase
	if json.Unmarshal([]byte(os.Getenv("NIGHT_CASE")), &c) != nil {
		t.Skip("only for the night program")
	}
	im, ok := nightImages[c.Image]
	if !ok {
		t.Fatalf("FAIL %s is not in nightImages: what to wait for there?", c.Image)
	}
	r := &night{t: t, c: c, im: im, watchVM: &watchVM{t: t, vm: "vm", mac: "52:54:00:97:00:01"}}
	b, _ := os.ReadFile(r.dir("src/entries/" + c.Image + "/entry.yaml"))
	r.yaml = string(b)
	switch {
	case c.Option == "text-installer" && c.Image == "opensuse-tumbleweed":
		r.im = nightImage{text: `(?i)license agreement|\[ *Next *\]`, keys: "\t"}
	case c.Option == "text-installer" && c.Image == "kali":
		r.im = debianNight
	case c.Option == "text-installer":
		r.im = anacondaText
	case c.Option == "terminal-installer":
		r.im = nightImage{text: "(?i)end user license|I agree", keys: "\t", disk: "20G"}
	case c.Option == "ask-for-language-and-keyboard": // it draws its questions itself, the page has no text of them
		r.im = nightImage{text: ".", disk: "64M"}
	case c.Option == "rescue-mode" && (strings.HasPrefix(c.Image, "debian") || c.Image == "kali"):
	case c.Option == "rescue-mode":
		r.im = nightImage{text: `1\) Continue`, keys: "x"}
	}
	os.MkdirAll("out", 0o755)
	if c.Image == "opensuse-tumbleweed" && c.Kind == "" { // its installer comes from the internet
		r.args = "proxy=http://10.99.0.1:3128"
	}
	if c.Kind == "install" {
		r.im.disk = "20G"
	} else if c.Kind != "" {
		r.im.disk = map[string]string{"erase": "64M", "zfs": "512M"}[c.Kind]
	}
	a := r.boot()
	if r.args != "" || c.Kind == "install" {
		r.internet()
	}
	switch {
	case c.Kind == "install":
		r.install(a)
	case !r.started():
	case c.Kind == "erase":
		r.erase()
	case c.Kind == "zfs":
		r.zfs()
	default:
		r.look()
	}
	for _, s := range r.steps {
		if strings.HasPrefix(s[1], "FAIL") {
			t.Errorf("%s: %s", s[0], s[1])
		}
	}
}
