package main

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func testNight(t *testing.T) *night {
	entries, err := readEntries("../../entries")
	if err != nil {
		t.Fatal(err)
	}
	n := &night{dir: t.TempDir(), commit: "c1", started: time.Now(), until: time.Now().Add(time.Hour), entries: entries, stop: make(chan os.Signal, 1),
		version: map[string]string{"alpine": "1", "fedora": "45", "fedora-rawhide": "a", "parrot": "7"}, state: state{Cases: map[string]record{}}}
	n.config.VMMiB, n.config.Weekly = 8192, []string{"fedora-rawhide"}
	return n
}

func ids(queue []kase) string {
	var s []string
	for _, c := range queue {
		s = append(s, c.ID)
	}
	return strings.Join(s, " ")
}

func TestDue(t *testing.T) {
	n := testNight(t)
	plan := slices.DeleteFunc(n.plan(), func(c kase) bool { return c.Release })
	first := n.due(plan, false)
	got := ids(first)
	for _, want := range []string{"go ", "TestMenu", "alpine-uefi alpine-bios", "fedora-secure", "fedora-text-installer-uefi", "fedora-rawhide-uefi"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
	if strings.Contains(got, "graphical") || strings.Contains(got, "parrot") || len(n.left) != 2 {
		t.Errorf("the default as an option, or Parrot, which needs 12 GB: %s %v", got, n.left)
	}
	for _, c := range first {
		n.state.Cases[c.ID] = record{Version: n.wanted(c), Commit: "c1", Result: "green", When: time.Now()}
	}
	if got := ids(n.due(plan, false)); got != "" {
		t.Errorf("nothing is new, but %s", got)
	}
	n.version["alpine"], n.version["fedora-rawhide"] = "2", "b"
	if got := ids(n.due(plan, false)); got != "alpine-uefi alpine-bios" {
		t.Errorf("Alpine is new, and Rawhide has to wait a week: %s", got)
	}
	n.state.Cases["fedora-uefi"] = record{Version: "45", Commit: "c1", Result: "red"}
	n.version["alpine"] = "1"
	if got := ids(n.due(plan, false)); got != "" {
		t.Errorf("a red one again without a new commit: %s", got)
	}
	n.commit = "c2"
	if got := ids(n.due(plan, false)); !strings.HasPrefix(got, "go ") || !strings.HasSuffix(got, "TestLinuxShell TestRestart TestShutdown fedora-uefi") {
		t.Errorf("a new commit: %s", got)
	}
	if got := ids(n.due(plan, true)); !strings.Contains(got, "alpine-uefi alpine-bios") {
		t.Errorf("by name: %s", got)
	}
}

// Each image that has a version is in nightImages or has a run of TestBoot.
func TestPlanKnowsImages(t *testing.T) {
	b, _ := os.ReadFile("../night_test.go")
	boot, _ := os.ReadFile("../boot_test.go")
	for _, c := range testNight(t).plan() {
		if in := string(b); c.Image != "" && c.Run == "" && !strings.Contains(in, "\""+c.Image+"\":") || strings.HasPrefix(c.Run, "^TestBoot") && !strings.Contains(string(boot), "{id: \""+c.Image+"\"") {
			t.Errorf("%s: no test knows %s", c.ID, c.Image)
		}
	}
}

// A red case runs twice, a stop ends the run, and the report names each.
func TestRun(t *testing.T) {
	n := testNight(t)
	os.MkdirAll(n.path("src/e2e"), 0o755)
	n.run([]kase{{ID: "good", Limit: 9, Shell: "true"}, {ID: "bad", Limit: 9, Shell: "echo '--- FAIL: TestX'; false"},
		{ID: "flaky", Limit: 9, Shell: "[ -e ../once ] || { touch ../once; false; }"}, {ID: "slow", Limit: 1, Shell: "sleep 30"},
		{ID: "words", Limit: 9, Shell: "printf '    a_test.go:1: not erased: ok\\nPASS\\n'"}})
	for id, want := range map[string]string{"good": "green", "bad": "red", "flaky": "green", "slow": "red", "words": "green"} {
		if r := n.state.Cases[id]; r.Result != want || (id == "flaky") != (r.Result == "green" && r.First != nil) {
			t.Errorf("%s: %+v", id, r)
		}
	}
	n.stop <- os.Interrupt
	n.run([]kase{{ID: "late", Limit: 9, Shell: "true"}})
	if err := n.report(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(n.path("reports/latest.html"))
	for _, want := range []string{"2 red, 3 green", "TestX", "Red at the first try", "not done within", "late<td>the run was stopped"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %q in the report", want)
		}
	}
	n.stopped, n.left = "", nil
	n.run([]kase{{ID: "no-download", Needs: "alpine", Limit: 9, Shell: "true"}, {ID: "after", Limit: 9, Shell: "true"}})
	if len(n.sources) != 1 || len(n.left) != 1 || n.state.Cases["after"].Result != "green" {
		t.Errorf("a source that fails: %v %v", n.sources, n.left)
	}
	n.config.FreeMiB = 1 << 30
	n.run([]kase{{ID: "big", Limit: 9, Shell: "true"}})
	if _, ran := n.state.Cases["big"]; ran {
		t.Error("it ran without memory")
	}
}

// Tests that do not find their files end the night before the first case.
func TestReady(t *testing.T) {
	n := testNight(t)
	os.MkdirAll(n.path("bin"), 0o755)
	os.MkdirAll(n.path("src/e2e"), 0o755)
	for script, want := range map[string]bool{"echo '--- PASS: TestNightReady (0.00s)'; echo PASS": true, "echo '    a_test.go:1: FAIL no x.mjs'; exit 1": false} {
		os.WriteFile(n.path("bin/e2e.test"), []byte("#!/bin/sh\n"+script+"\n"), 0o755)
		if got := n.ready(); got != want || (n.state.Cases["ready"].Result == "green") != want {
			t.Errorf("%s: %v %+v", script, got, n.state.Cases["ready"])
		}
	}
}

func TestMajor(t *testing.T) {
	for v, want := range map[string]string{"13.8": "13", "12.15": "12", "8.10": "8", "45": "45", "26.04.1": "26.04", "26.10": "26.10", "2026.12.01": "rolling", "20261222": "rolling", "2026-12-24": "rolling"} {
		if got := major(v); got != want {
			t.Errorf("%s: %s, want %s", v, got, want)
		}
	}
}

// After a crash the next night reports it with the results until then, goes on with the rest, and does
// not start for ever the case that takes the machine down.
func TestCrash(t *testing.T) {
	n := testNight(t)
	n.state.Crashes = map[string]int{}
	os.MkdirAll(n.path("src/e2e"), 0o755)
	n.run([]kase{{ID: "good", Limit: 9, Shell: "true"}})
	n.keep("alpine-uefi", 1<<30)

	next := func() *night {
		m := testNight(t)
		m.dir = n.dir
		if err := load(n.path("state.json"), &m.state); err != nil {
			t.Fatal(err)
		}
		if m.state.Crashes == nil {
			m.state.Crashes = map[string]int{}
		}
		m.afterCrash()
		return m
	}
	next() // the program from before the build
	m := next()
	if !strings.Contains(m.crash, "alpine-uefi was running") || !slices.Contains(m.ran, "good") || m.state.Crashes["alpine-uefi"] != 1 {
		t.Errorf("%q %v %v", m.crash, m.ran, m.state.Crashes)
	}
	plan := []kase{{ID: "alpine-uefi", Image: "alpine"}, {ID: "alpine-bios", Image: "alpine"}}
	if got := ids(m.due(plan, false)); got != "alpine-bios alpine-uefi" {
		t.Error("what ran at the crash comes last:", got)
	}
	m.keep("alpine-uefi", 1<<30)
	m = next()
	if got := ids(m.due(plan, false)); got != "alpine-bios" || m.state.Cases["alpine-uefi"].Result != "red" {
		t.Error("after two crashes:", got, m.state.Cases["alpine-uefi"])
	}
	if err := m.report(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(n.path("reports/latest.html")); !strings.Contains(string(b), "ended in the middle") || !strings.Contains(string(b), "<td>good") {
		t.Error("the report does not say it")
	}
	if m = next(); m.crash != "" {
		t.Error("reported again:", m.crash)
	}
}

func TestSmall(t *testing.T) {
	now := time.Date(2026, 12, 24, 23, 0, 0, 0, time.UTC)
	if got, _ := clock("07:00", now); got.Day() != 25 || got.Hour() != 7 {
		t.Error(got)
	}
	if got := versionIn("  entry   version  files\n  alpine  3.25.1   a.iso sha256\n", "alpine"); got != "3.25.1" {
		t.Error(got)
	}
	if got := optionID("Rescue mode"); got != "rescue-mode" {
		t.Error(got)
	}
}
