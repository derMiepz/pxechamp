package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

// ready is a check of some seconds before the first VM: does each test find its files?
func (n *night) ready() bool {
	c := kase{ID: "ready", Run: "^TestNightReady$", Limit: 60}
	folder := filepath.Join(n.started.Format("2006-01-02-1504"), c.ID)
	result, steps := n.one(c, n.path("reports/"+folder))
	if result == "red" {
		n.left = append(n.left, [2]string{"everything else", "the tests do not find their files"})
	}
	if result != "" {
		n.note(c, n.commit, record{Result: result, Steps: steps, Folder: folder})
	}
	return result != "red"
}

// run goes through the queue, one case at a time. What is red runs once more at the end.
func (n *night) run(queue []kase) {
	again := map[string][][2]string{}
	for i := 0; i < len(queue); i++ {
		c := queue[i]
		if n.over(); n.stopped != "" {
			n.left = append(n.left, [2]string{c.ID, n.stopped})
			continue
		}
		if free := freeMiB(); free < c.Mem+n.config.FreeMiB {
			n.left = append(n.left, [2]string{c.ID, fmt.Sprintf("it needs %d MiB, only %d are free, %d stay free", c.Mem, free, n.config.FreeMiB)})
			continue
		}
		if why := n.fetch(c); why != "" {
			n.sources = append(n.sources, [2]string{cmp.Or(c.Image, c.Needs), why})
			n.left = append(n.left, [2]string{c.ID, "its image could not be downloaded"})
			queue = slices.DeleteFunc(queue, func(q kase) bool { return q.ID == c.ID || q.Image == c.Image && c.Image != "" })
			i--
			continue
		}
		folder := filepath.Join(n.started.Format("2006-01-02-1504"), c.ID)
		first, second := again[c.ID]
		if second {
			folder += "-again"
		}
		start := time.Now()
		fmt.Printf("%s %d/%d %s\n", start.Format("15:04"), i+1, len(queue), c.ID)
		result, steps := n.one(c, n.path("reports/"+folder))
		switch {
		case result == "":
			n.left = append(n.left, [2]string{c.ID, steps[0][1]})
			continue
		case result == "red" && !second:
			again[c.ID] = steps
			queue = append(queue, c)
			continue
		}
		fmt.Printf("      %s\n", result)
		n.note(c, n.wanted(c), record{Result: result, Steps: steps, First: first, Seconds: int(time.Since(start).Seconds()), Folder: folder})
		n.keep("", 0)
	}
	for id, steps := range again { // red once, and the night was over before the second try
		if !slices.Contains(n.ran, id) {
			n.left = append(n.left, [2]string{id, "it was red once: " + failures(steps)})
		}
	}
}

// over sets why nothing more starts.
func (n *night) over() {
	select {
	case <-n.stop:
		n.stopped = "the run was stopped"
	default:
		if n.stopped == "" && time.Now().After(n.until) {
			n.stopped = "it was " + n.until.Format("15:04")
		}
	}
}

// fetch downloads the newest version of the image of c when it is not there, and says what went wrong.
// PXEChamp deletes the old version. Images of others go when there is no room: they are tested.
func (n *night) fetch(c kase) string {
	if c.Needs != "" {
		if why := n.fetch(kase{Image: c.Needs}); why != "" {
			return why
		}
	}
	id := n.files(c.Image)
	if id == "" || id == "quick-install" {
		return ""
	}
	if v, _ := os.Readlink(n.path("data/entries/" + id + "/current")); v == n.version[id] {
		return ""
	}
	for used(n.path("data"))+used(n.path("quick")) > n.config.DiskGiB<<30 {
		dirs, _ := filepath.Glob(n.path("data/entries/*"))
		dirs = slices.DeleteFunc(dirs, func(d string) bool { return filepath.Base(d) == id || filepath.Base(d) == c.Needs })
		if len(dirs) == 0 {
			break
		}
		oldest := slices.MinFunc(dirs, func(a, b string) int { return changed(a).Compare(changed(b)) })
		exec.Command("sudo", "rm", "-rf", "--one-file-system", oldest).Run()
	}
	out, err := exec.Command("sudo", "timeout", "7200", n.path("bin/pxechamp"), "update", "--data", n.path("data"), id).CombinedOutput()
	if err != nil {
		return cmp.Or(tail(string(out), 5), err.Error())
	}
	if v, _ := os.Readlink(n.path("data/entries/" + id + "/current")); v != "" {
		n.version[id], n.version[c.Image] = v, v // a newer one since the check
	}
	return ""
}

func changed(file string) time.Time {
	st, err := os.Stat(file)
	if err != nil {
		return time.Time{}
	}
	return st.ModTime()
}

func used(dir string) (size int64) {
	out, _ := exec.Command("sudo", "du", "-sB1", dir).Output()
	fmt.Sscan(string(out), &size)
	return size
}

// one runs a case. No result: it was stopped, and the first step says why.
func (n *night) one(c kase, folder string) (result string, steps [][2]string) {
	os.MkdirAll(folder, 0o755)
	defer n.clean()
	cmd := exec.Command(n.path("bin/e2e.test"), "-test.v", "-test.timeout=0", "-test.parallel=1", "-test.run="+c.Run)
	cmd.Dir = n.path("src/e2e")
	switch {
	case c.Shell != "":
		cmd = exec.Command("sh", "-exc", c.Shell)
		cmd.Dir = n.path("src")
	case c.Run == "":
		cmd.Args[len(cmd.Args)-1] = "-test.run=^TestNight$"
	}
	os.RemoveAll(n.path("src/e2e/out")) // the pictures go there
	defer func() { os.Rename(n.path("src/e2e/out"), filepath.Join(folder, "out")) }()
	data := n.path("data")
	if c.Image == "quick-install" {
		data = n.path("quick")
	}
	b, _ := json.Marshal(c)
	cmd.Env = append(os.Environ(), "TMPDIR="+n.path("tmp"), "PXECHAMP_E2E_DATA="+data, "NIGHT_CASE="+string(b), "NIGHT_DIR="+n.dir, "NIGHT_FOLDER="+folder)
	log, err := os.Create(filepath.Join(folder, "log"))
	if err != nil {
		return "red", [][2]string{{"start", "FAIL " + err.Error()}}
	}
	defer log.Close()
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return "red", [][2]string{{"start", "FAIL " + err.Error()}}
	}
	n.keep(c.ID, cmd.Process.Pid)
	defer n.keep("", 0)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	why, late := "", false
	for start := time.Now(); why == ""; {
		select {
		case err = <-done:
			steps = readSteps(folder, log.Name())
			b, _ := os.ReadFile(log.Name())
			if name := strings.NewReplacer("^", "", "$", "", "\\", "").Replace(c.Run); c.Run != "" && c.Run != "." && err == nil && !strings.Contains(string(b), "--- PASS: "+name+" (") {
				steps = append(steps, [2]string{"test", "FAIL there is no test " + name})
			}
			if err != nil && failures(steps) == "" {
				steps = append(steps, [2]string{"test", "FAIL " + err.Error()})
			}
			if failures(steps) != "" {
				return "red", steps
			}
			return "green", steps
		case <-time.After(time.Second):
		}
		n.over()
		switch free := freeMiB(); {
		case n.stopped != "":
			why = n.stopped
		case free < n.config.FreeMiB:
			why = fmt.Sprintf("stopped, only %d MiB of memory were free", free)
		case time.Since(start) > time.Duration(c.Limit)*time.Second:
			why, late = fmt.Sprintf("FAIL not done within %d minutes", c.Limit/60), true
		}
	}
	if c.Shell != "" {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	}
	killVMs(cmd.Process.Pid) // the test ends by itself then, and removes its network
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
		killVMs(cmd.Process.Pid)
	}
	if late {
		return "red", append(readSteps(folder, log.Name()), [2]string{"time", why})
	}
	return "", [][2]string{{"stopped", why}}
}

var failed = regexp.MustCompile(`(?m)^ *--- FAIL: (\S+)|^panic: .*|^\s+\w+_test\.go:\d+: (?:no|not|FAIL) .*|^FAIL\s+\S+/.*`)

// readSteps returns the steps that TestNight wrote, or what the log of another test says.
func readSteps(folder, log string) (steps [][2]string) {
	if load(filepath.Join(folder, "result.json"), &steps) == nil && failures(steps) != "" {
		return steps
	}
	b, _ := os.ReadFile(log)
	for i, m := range failed.FindAllString(string(b), -1) {
		if i == 6 || strings.HasSuffix(string(b), "\nPASS\n") { // a green test may log "not erased: ok"
			break
		}
		steps = append(steps, [2]string{"log", "FAIL " + strings.TrimSpace(m)})
	}
	if len(steps) == 0 && strings.Contains(string(b), "--- SKIP") {
		return [][2]string{{"test", "FAIL it was skipped, see the log"}}
	}
	if len(steps) == 0 {
		return [][2]string{{"test", "ok"}}
	}
	return steps
}

// failures returns the red steps in one line, "" when there are none.
func failures(steps [][2]string) string {
	var red []string
	for _, s := range steps {
		if strings.HasPrefix(s[1], "FAIL") {
			red = append(red, s[0]+": "+strings.TrimPrefix(s[1], "FAIL "))
		}
	}
	return strings.Join(red, "; ")
}

// killVMs ends what runs in the network of the test with this process id, and removes that network.
func killVMs(pid int) {
	ns := fmt.Sprintf("pxechamp-e2e-%d", pid)
	for _, name := range []string{ns, ns + "-server", ns + "-router"} {
		if _, err := os.Stat("/run/netns/" + name); err != nil {
			continue
		}
		for _, sig := range []string{"-TERM", "-KILL"} {
			out, _ := exec.Command("sudo", "ip", "netns", "pids", name).Output()
			if pids := strings.Fields(string(out)); len(pids) > 0 {
				exec.Command("sudo", append([]string{"kill", sig}, pids...)...).Run()
				time.Sleep(2 * time.Second)
			}
		}
		exec.Command("sudo", "ip", "netns", "del", name).Run()
	}
}

// clean empties tmp/, where the disks of the VMs are.
func (n *night) clean() {
	if _, err := os.Stat(n.path("tmp")); err == nil {
		exec.Command("sudo", "find", n.path("tmp"), "-mindepth", "1", "-xdev", "-delete").Run()
	}
}
