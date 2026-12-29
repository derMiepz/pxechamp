package server

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/wubbl0rz/pxechamp/internal/ui"
)

const stopUsage = `Usage: pxechamp stop [options]

Stop the server that uses the data in DIR, and wait until it has ended.

Options:
  --data DIR    the data of the server (default /var/lib/pxechamp)
  -h, --help    show this help

Examples:
  sudo pxechamp stop
  sudo pxechamp stop --data /srv/pxechamp
`

const (
	serveLock = "serve.lock"
	daemonLog = "pxechamp.log"
)

// dataLock is open for as long as serve runs. The kernel knows who has the lock, so there is no
// file with an old process id. No other code may open the file: closing it would end the lock.
var dataLock *os.File

// lockData makes sure that only one serve uses data.
func lockData(data string) error {
	if err := os.MkdirAll(data, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(data, serveLock), os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	if uid, gid, ok := dataOwner(data); ok && os.Geteuid() == 0 {
		f.Chown(uid, gid) // a service without root can still use it
	}
	if err := unix.FcntlFlock(f.Fd(), unix.F_SETLK, &unix.Flock_t{Type: unix.F_WRLCK}); err != nil {
		pid, _ := lockHolder(f)
		f.Close()
		if pid == 0 {
			return fmt.Errorf("%s: %w", f.Name(), err)
		}
		return fmt.Errorf("PXEChamp runs already with the data in %s\n  %s", data, stopCommand(data))
	}
	dataLock = f
	return nil
}

// lockHolder is the process that has the lock, 0 = nobody, below 0 = one that can not be seen from here.
func lockHolder(f *os.File) (int, error) {
	l := unix.Flock_t{Type: unix.F_WRLCK}
	if err := unix.FcntlFlock(f.Fd(), unix.F_GETLK, &l); err != nil || l.Type == unix.F_UNLCK {
		return 0, err
	}
	return cmp.Or(int(l.Pid), -1), nil
}

func stopCommand(data string) string {
	c := os.Args[0] + " stop"
	if os.Geteuid() == 0 {
		c = "sudo " + c
	}
	if data != defaultData {
		c += " --data " + data
	}
	return c
}

func stop(args []string) error {
	var data string
	rest, err := parseFlags(os.Stdout, "stop", stopUsage, args, func(fs *flag.FlagSet) {
		fs.StringVar(&data, "data", defaultData, "")
	})
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return usageError{"stop", "stop takes no arguments, not " + rest[0]}
	}
	root := func(err error) error {
		if errors.Is(err, fs.ErrPermission) && os.Geteuid() != 0 {
			return ui.Fix(err, "sudo "+stopCommand(data))
		}
		return err
	}
	pid := 0
	f, err := os.Open(filepath.Join(data, serveLock))
	if err == nil {
		defer f.Close()
		pid, err = lockHolder(f)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return root(err)
	}
	if pid == 0 {
		fmt.Printf("PXEChamp is not running%s\n", ui.Aside("data in "+data))
		return nil
	}
	if pid < 0 {
		return errors.New("PXEChamp runs in a container: stop that")
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil && err != syscall.ESRCH {
		return root(fmt.Errorf("process %d: %w", pid, err))
	}
	for range 300 {
		if now, err := lockHolder(f); err != nil || now != pid {
			fmt.Printf("stopped PXEChamp%s\n", ui.Aside(fmt.Sprintf("process %d", pid)))
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("process %d has not ended after 30 seconds\n  sudo kill -9 %d", pid, pid)
}

var containerFiles = []string{"/.dockerenv", "/run/.containerenv"} // of Docker and Podman

// managed: systemd or a container runs this.
func managed() bool {
	return os.Getenv("NOTIFY_SOCKET") != "" || slices.ContainsFunc(containerFiles, func(f string) bool {
		_, err := os.Stat(f)
		return err == nil
	})
}

// daemonize runs serve with args in the background. It returns when that one serves, or with the
// error it ended with. hint: see dataHint.
func daemonize(data string, args []string, hint string) error {
	if managed() {
		return errors.New("systemd and containers run pxechamp serve: without --daemon, and not pxechamp start")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(data, 0o755); err != nil {
		return err
	}
	path := filepath.Join(data, daemonLog)
	log, err := openLog(path)
	if err != nil {
		return err
	}
	defer log.Close()
	start, err := log.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	// it says that it serves as it does to systemd (ready)
	socket := &net.UnixAddr{Name: fmt.Sprintf("@pxechamp-%d", os.Getpid()), Net: "unixgram"}
	l, err := net.ListenUnixgram("unixgram", socket)
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, args...)
	cmd.Args[0] = os.Args[0]
	cmd.Dir = "/"
	cmd.Env = append(os.Environ(), "NOTIFY_SOCKET="+socket.Name)
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		cmd.Wait()
		l.Close()
	}()
	_, failed := l.Read(make([]byte, 64))
	b, err := io.ReadAll(io.NewSectionReader(log, start, 1<<20))
	if err != nil {
		return err
	}
	if failed != nil {
		if _, why, ok := strings.Cut("\n"+string(b), "\nerror: "); ok {
			return errors.New(strings.TrimSpace(why))
		}
		return errors.New("PXEChamp has ended, the log says why: " + path)
	}
	fmt.Printf("started PXEChamp in the background%s\n", ui.Aside(fmt.Sprintf("process %d", cmd.Process.Pid)))
	var kv ui.KV
	if link := regexp.MustCompile(`(?m)^http://\S+/#setup=\S+$`).Find(b); link != nil {
		fmt.Print(hint)
		kv.Add("web UI", "%s%s", link, ui.Aside("open it to set the admin password"))
	} else if m := regexp.MustCompile(`msg=starting .* ip=(\S+) http=\S*(:\d+) `).FindSubmatch(b); m != nil {
		kv.Add("web UI", "http://%s%s/", m[1], m[2])
	}
	kv.Add("log", "%s", path)
	kv.Add("stop", "%s", ui.Cyan(stopCommand(data)))
	kv.Write(os.Stdout)
	return nil
}

func openLog(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDWR|os.O_APPEND|os.O_CREATE|syscall.O_NOFOLLOW, 0o600) // it can have the link for the first setup
}

// limitLog begins the log of a daemon anew at max bytes, the one before stays as pxechamp.log.old.
// Without --daemon stderr is something else, and nothing happens.
func limitLog(data string, max int64) error {
	path := filepath.Join(data, daemonLog)
	now, err := os.Stderr.Stat()
	if err != nil {
		return err
	}
	if fi, err := os.Stat(path); err != nil || !os.SameFile(fi, now) || fi.Size() < max {
		return nil
	}
	if err := os.Rename(path, path+".old"); err != nil {
		return err
	}
	f, err := openLog(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return errors.Join(unix.Dup3(int(f.Fd()), 1, 0), unix.Dup3(int(f.Fd()), 2, 0))
}
