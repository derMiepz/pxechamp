// Command night runs the tests that need nobody: what changed in git, and the images that have a new
// version. It decides by fixed checks what is red and writes a report. See README.md beside it.
package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

const usage = `Usage: night [options] run|list [PATTERN...]

Test what is new since the last night, one VM at a time, and write a report.
PATTERN is a part of the name of a case: these run, new or not.

Options:
  --dir DIR       keep everything in DIR (default /var/tmp/pxechamp-night);
                  its config.json has the limits
  --until HH:MM   stop at this time (default: "until" in config.json)
  -h, --help      show this help

Examples:
  night run
  night list
  night --until 14:00 run debian-trixie alpine
`

// config is DIR/config.json, all limits in one place.
type config struct {
	Repo    string   `json:"repo"` // path or URL
	Branch  string   `json:"branch"`
	Until   string   `json:"until"`
	VMMiB   int      `json:"vm_mib"`   // RAM of the biggest VM; images that need more are left out
	FreeMiB int      `json:"free_mib"` // below this the VM of the test is stopped
	DiskGiB int64    `json:"disk_gib"` // of all images; tested ones are deleted for new ones
	Weekly  []string `json:"weekly"`   // images that have a new version each day
	Skip    []string `json:"skip"`
}

type record struct {
	Version string      `json:"version"` // of the image, or the commit
	Commit  string      `json:"commit"`
	Result  string      `json:"result"` // green, red
	Steps   [][2]string `json:"steps"`
	First   [][2]string `json:"first,omitempty"` // of the first try, when it was red
	Seconds int         `json:"seconds"`
	When    time.Time   `json:"when"`
	Folder  string      `json:"folder"` // in reports/
}

// state is DIR/state.json: what was tested last.
type state struct {
	Built string            `json:"built"` // the commit in src/ and bin/
	Cases map[string]record `json:"cases"`
	// Crashes counts how often a case was the one that ran at a crash, since its last result.
	Crashes map[string]int `json:"crashes,omitempty"`
}

// running is DIR/running.json while a night runs. When it is still there at the start of the next one,
// the machine or this program ended in the middle: that night is reported, and goes on.
type running struct {
	Started time.Time `json:"started"`
	Case    string    `json:"case"` // the one that ran
	PID     int       `json:"pid"`
	Ran     []string  `json:"ran"`
	Crash   string    `json:"crash,omitempty"` // already looked at, by the program from before the build
}

type night struct {
	dir     string
	config  config
	state   state
	commit  string
	version map[string]string // the newest one of each image
	entries []entry
	until   time.Time
	started time.Time
	stop    chan os.Signal
	stopped string // why the night ended early
	ran     []string
	crash   string      // what the last night ended in
	left    [][2]string // what did not run, and why
	sources [][2]string // sources of images that do not answer
}

func main() {
	n := &night{version: map[string]string{}, started: time.Now(), stop: make(chan os.Signal, 1)}
	flag.Usage = func() { fmt.Print(usage) }
	flag.StringVar(&n.dir, "dir", "/var/tmp/pxechamp-night", "")
	until := flag.String("until", "", "")
	flag.Parse()
	what, patterns := flag.Arg(0), flag.Args()
	if what != "run" && what != "list" {
		fmt.Print(usage)
		os.Exit(2)
	}
	signal.Notify(n.stop, os.Interrupt, syscall.SIGTERM)
	red, err := n.main(what, *until, patterns[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
	}
	if red || err != nil {
		os.Exit(1)
	}
}

func (n *night) main(what, until string, patterns []string) (red bool, err error) {
	if err := os.MkdirAll(n.dir, 0o755); err != nil {
		return false, err
	}
	here, _ := os.Getwd()
	n.config = config{Repo: here, Branch: "master", Until: "07:00", VMMiB: 8192, FreeMiB: 1500, DiskGiB: 80, Weekly: []string{"fedora-rawhide"}}
	if err := load(n.path("config.json"), &n.config); errors.Is(err, os.ErrNotExist) {
		err = save(n.path("config.json"), n.config)
		fmt.Println("wrote", n.path("config.json"))
	} else if err != nil {
		return false, err
	}
	if err := load(n.path("state.json"), &n.state); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if n.state.Cases == nil {
		n.state.Cases = map[string]record{}
	}
	if n.state.Crashes == nil {
		n.state.Crashes = map[string]int{}
	}
	if n.until, err = clock(cmp.Or(until, n.config.Until), time.Now()); err != nil {
		return false, err
	}
	lock, err := os.OpenFile(n.path("lock"), os.O_CREATE|os.O_RDONLY, 0o644)
	if err != nil {
		return false, err
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return false, errors.New("another run is on in " + n.dir)
	}
	if what == "run" {
		n.afterCrash()
	}
	n.clean()
	if err := n.build(); err != nil {
		n.left = append(n.left, [2]string{"everything else", "PXEChamp does not build"})
		n.note(kase{ID: "build"}, n.commit, record{Result: "red", Steps: [][2]string{{"build", "FAIL " + err.Error()}}})
		return true, n.report()
	}
	n.note(kase{ID: "build"}, n.commit, record{Result: "green", Steps: [][2]string{{"build", "ok"}}})
	if n.entries, err = readEntries(n.path("src/entries")); err != nil {
		return false, err
	}
	plan := slices.DeleteFunc(n.plan(), func(c kase) bool {
		return len(patterns) > 0 && !matches(c.ID, patterns) || len(patterns) == 0 && c.Release
	})
	n.check(plan, what == "run")
	queue := n.due(plan, len(patterns) > 0)
	if what == "list" {
		for _, c := range queue {
			fmt.Printf("%-50s %-16s %5d MiB\n", c.ID, n.wanted(c), c.Mem)
		}
		fmt.Printf("%d cases\n", len(queue))
		return false, nil
	}
	n.keep("", 0)
	if len(queue) > 0 && n.ready() {
		n.run(queue)
	}
	for _, id := range n.ran {
		red = red || n.state.Cases[id].Result == "red"
	}
	return red || len(n.sources) > 0, n.report()
}

func (n *night) path(name string) string { return filepath.Join(n.dir, name) }

func load(file string, v any) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}

func save(file string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.Create(file + ".new")
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil { // a crash must not leave it empty
		return err
	}
	return os.Rename(file+".new", file)
}

// afterCrash looks whether the last night has ended by itself. If not, its results count for this report.
func (n *night) afterCrash() {
	var last running
	if load(n.path("running.json"), &last) != nil {
		return
	}
	n.ran = last.Ran
	if n.crash = last.Crash; n.crash != "" {
		return
	}
	if last.PID > 0 {
		killVMs(last.PID) // when only this program was killed
	}
	n.crash = fmt.Sprintf("The run of %s ended in the middle, by a crash of the machine or because it was killed.", last.Started.Format("2006-01-02 15:04"))
	if last.Case != "" {
		n.crash += " " + last.Case + " was running, it comes last now."
		n.state.Crashes[last.Case]++
	}
	n.state.Built = "" // what was built may not be whole
	if err := save(n.path("state.json"), n.state); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
	}
	n.keep("", 0)
}

// keep writes running.json.
func (n *night) keep(id string, pid int) {
	r := running{n.started, id, pid, n.ran, ""}
	if id == "" {
		r.Crash = n.crash
	}
	if err := save(n.path("running.json"), r); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
	}
}

// clock is the next time it is HH:MM.
func clock(s string, now time.Time) (time.Time, error) {
	t, err := time.ParseInLocation("15:04", s, now.Location())
	if err != nil {
		return t, fmt.Errorf("until: %q is not HH:MM", s)
	}
	t = time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
	if !t.After(now) {
		t = t.AddDate(0, 0, 1)
	}
	return t, nil
}

// sh runs a script in src/ with the output in bin/build.log.
func (n *night) sh(script string, args ...string) error {
	log, err := os.OpenFile(n.path("bin/build.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command("sh", append([]string{"-ec", script, "sh"}, args...)...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = n.path("src"), log, log
	cmd.Env = append(os.Environ(), "TMPDIR="+n.path("tmp"))
	if err := cmd.Run(); err != nil {
		b, _ := os.ReadFile(log.Name())
		return fmt.Errorf("%w\n%s", err, tail(string(b), 30))
	}
	return nil
}

// build gets the newest commit into src/ and builds PXEChamp and the tests. This program is part of
// them: a new one takes over.
func (n *night) build() error {
	for _, d := range []string{"src", "bin", "tmp", "data", "reports"} {
		if err := os.MkdirAll(n.path(d), 0o755); err != nil {
			return err
		}
	}
	os.Remove(n.path("bin/build.log"))
	if err := n.sh(`[ -d .git ] || git init -q
		git fetch -q "$1" "$2"
		git checkout -q --force --detach FETCH_HEAD`, n.config.Repo, n.config.Branch); err != nil {
		return err
	}
	head, err := exec.Command("git", "-C", n.path("src"), "rev-parse", "--short=12", "HEAD").Output()
	if err != nil {
		return err
	}
	if n.commit = strings.TrimSpace(string(head)); n.commit == n.state.Built {
		return nil
	}
	fmt.Println("building", n.commit)
	if err := n.sh(`scripts/build.sh
		cp build/pxechamp ../bin/
		go test -c -tags e2e -o ../bin/e2e.test ./e2e
		go build -o ../bin/night ./e2e/night`); err != nil {
		return err
	}
	syscall.Sync() // before it counts as built: a crash right after leaves empty files
	n.state.Built = n.commit
	if err := save(n.path("state.json"), n.state); err != nil {
		return err
	}
	return syscall.Exec(n.path("bin/night"), append([]string{"night"}, os.Args[1:]...), os.Environ())
}

// check asks the sources of the images in the plan for the newest versions.
func (n *night) check(plan []kase, run bool) {
	want := map[string]bool{}
	for _, c := range plan {
		want[n.files(c.Image)], want[c.Needs] = true, true
	}
	for _, e := range n.entries {
		if !e.resolves || !want[e.ID] || slices.Contains(n.config.Skip, e.ID) {
			continue
		}
		var out []byte
		var err error
		for range 2 {
			cmd := exec.Command("timeout", "300", n.path("bin/pxechamp"), "check", e.ID)
			cmd.Env = append(os.Environ(), "NO_COLOR=1")
			if out, err = cmd.CombinedOutput(); err == nil {
				break
			}
			time.Sleep(20 * time.Second)
		}
		if err == nil {
			n.version[e.ID] = versionIn(string(out), e.ID)
		}
		if e.ID == "quick-install" && n.version[e.ID] != "" && run {
			if err := n.quickInstall(e); err != nil {
				n.version[e.ID], out = "", []byte(err.Error())
			}
		}
		if n.version[e.ID] == "" {
			n.sources = append(n.sources, [2]string{e.ID, strings.TrimSpace(string(out))})
		}
	}
	for _, e := range n.entries {
		if e.Uses != "" {
			n.version[e.ID] = n.version[e.Uses]
		}
	}
}

// quickInstall brings all systems of Quick install into a data directory of their own. Which ones are
// picked is in its database; a new one picks what is there, so an empty file for each is enough.
func (n *night) quickInstall(e entry) error {
	dir := n.path("quick/entries/quick-install")
	script := `[ -e "$1/current" ] || { mkdir -p "$1/0"; ln -s 0 "$1/current"; }
		rm -f "$2"/pxechamp.db*; d=$1; shift 2; for f; do [ -e "$d/current/$f" ] || touch "$d/current/$f"; done`
	args := []string{"sh", "-ec", script, "sh", dir, n.path("quick")}
	for _, o := range e.Options {
		args = append(args, o.File)
	}
	if out, err := exec.Command("sudo", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("%w %s", err, out)
	}
	if out, err := exec.Command("sudo", "timeout", "7200", n.path("bin/pxechamp"), "update", "--data", n.path("quick"), e.ID).CombinedOutput(); err != nil {
		return errors.New(tail(string(out), 5))
	}
	return nil
}

// versionIn reads the table of pxechamp check.
func versionIn(out, id string) string {
	for l := range strings.Lines(out) {
		if f := strings.Fields(l); len(f) > 1 && f[0] == id {
			return f[1]
		}
	}
	return ""
}

// files is the image whose files this one starts: hwtest uses those of SystemRescue.
func (n *night) files(id string) string {
	for _, e := range n.entries {
		if e.ID == id && e.Uses != "" {
			return e.Uses
		}
	}
	return id
}

func matches(s string, patterns []string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool { return strings.Contains(s, p) })
}

// wanted is what a case has to be tested with: the version of its image, or the commit.
func (n *night) wanted(c kase) string {
	v := n.version[c.Image]
	switch {
	case c.Image == "":
		return n.commit
	case v == "":
		return ""
	case c.Image == "quick-install": // an unchanged file is linked again, with its old time
		st, err := os.Stat(n.path("quick/entries/quick-install/current/" + c.Option))
		if err != nil {
			return "missing"
		}
		return st.ModTime().Format("2006-01-02-150405")
	case c.Kind == "install":
		return major(v)
	}
	return v
}

// major is what a whole installation is repeated for: 13 of 13.8, 26.04 of 26.04.1. A version that is
// a date has none: only by name.
func major(v string) string {
	if len(v) >= 7 && regexp.MustCompile(`^20\d\d[-.]?\d\d`).MatchString(v) {
		return "rolling"
	}
	f := strings.Split(v, ".")
	if len(f) > 1 && len(f[1]) == 2 && len(f[0]) == 2 && f[0] >= "20" { // YY.MM of Ubuntu
		return f[0] + "." + f[1]
	}
	return f[0]
}

// due returns the cases that something is new for. A red one runs again with each new commit.
func (n *night) due(all []kase, always bool) (queue []kase) {
	for _, c := range all {
		old, v := n.state.Cases[c.ID], n.wanted(c)
		switch {
		case v == "" || slices.Contains(n.config.Skip, c.Image):
			continue
		case always:
		case old.Version == v && (old.Result == "green" || old.Commit == n.commit):
			continue
		case slices.Contains(n.config.Weekly, c.Image) && time.Since(old.When) < 6*24*time.Hour:
			continue
		}
		if c.Mem > n.config.VMMiB {
			n.left = append(n.left, [2]string{c.ID, fmt.Sprintf("it needs %d MiB, vm_mib is %d", c.Mem, n.config.VMMiB)})
			continue
		}
		if n.state.Crashes[c.ID] > 1 && !always {
			n.note(c, v, record{Result: "red", Steps: [][2]string{{"machine", "FAIL the machine crashed twice while it ran, so it was not started again"}}})
			continue
		}
		queue = append(queue, c)
	}
	slices.SortStableFunc(queue, func(a, b kase) int { return n.state.Crashes[a.ID] - n.state.Crashes[b.ID] })
	return queue
}

// note keeps the result of a case.
func (n *night) note(c kase, version string, r record) {
	r.Version, r.Commit, r.When = version, n.commit, time.Now()
	n.state.Cases[c.ID] = r
	delete(n.state.Crashes, c.ID)
	if c.ID != "build" || r.Result == "red" {
		n.ran = append(n.ran, c.ID)
	}
	if err := save(n.path("state.json"), n.state); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
	}
}

var available = regexp.MustCompile(`MemAvailable:\s+(\d+)`)

func freeMiB() (mib int) {
	b, _ := os.ReadFile("/proc/meminfo")
	if m := available.FindSubmatch(b); m != nil {
		fmt.Sscan(string(m[1]), &mib)
	}
	return mib >> 10
}

func tail(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}
