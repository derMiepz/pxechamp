package server

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Another process has the data: a second one can not take it, stop ends the first.
func TestStop(t *testing.T) {
	if data := os.Getenv("LOCK_DATA"); data != "" { // the process of its own, below
		if err := lockData(data); err != nil {
			t.Fatal(err)
		}
		os.Stdout.WriteString("locked\n")
		time.Sleep(time.Minute)
		return
	}
	data := t.TempDir()
	if err := stop([]string{"--data", data}); err != nil {
		t.Errorf("nothing runs: %v", err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestStop$")
	cmd.Dir = "internal/server" // where TestMain starts
	cmd.Env = append(os.Environ(), "LOCK_DATA="+data)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	if l, _ := bufio.NewReader(out).ReadString('\n'); l != "locked\n" {
		t.Fatalf("the other process says %q", l)
	}
	if err := lockData(data); err == nil || !strings.Contains(err.Error(), "runs already") {
		t.Errorf("a second server: %v", err)
	}
	if err := stop([]string{"--data", data}); err != nil {
		t.Error(err)
	}
	if err := cmd.Wait(); err == nil || !strings.Contains(err.Error(), "terminated") {
		t.Errorf("the other process: %v", err)
	}
}

func TestLimitLog(t *testing.T) {
	if data := os.Getenv("LIMIT_LOG"); data != "" { // the process of its own, below
		for range 3 {
			os.Stderr.WriteString("0123456789")
			if err := limitLog(data, 20); err != nil {
				t.Fatal(err)
			}
		}
		os.Exit(0)
	}
	data := t.TempDir()
	path := filepath.Join(data, daemonLog)
	f, err := openLog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestLimitLog$")
	cmd.Dir = "internal/server" // where TestMain starts
	cmd.Env = append(os.Environ(), "LIMIT_LOG="+data)
	cmd.Stdout, cmd.Stderr = f, f
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]int{path: 10, path + ".old": 20} {
		if b, _ := os.ReadFile(file); len(b) != want {
			t.Errorf("%s has %d bytes, want %d", filepath.Base(file), len(b), want)
		}
	}
}

// start and serve --daemon are the same command: both refuse in a service, and name themselves in an error.
func TestStart(t *testing.T) {
	t.Setenv("NOTIFY_SOCKET", "@test")
	data := t.TempDir()
	for _, err := range []error{start([]string{"--data", data}), serve([]string{"--daemon", "--data", data})} {
		if err == nil || !strings.Contains(err.Error(), "systemd and containers run pxechamp serve") {
			t.Errorf("not in the background: %v", err)
		}
	}
	if err := start([]string{"now"}); err == nil || err.Error() != "start takes no arguments, not now\n  pxechamp start --help" {
		t.Error(err)
	}
}
