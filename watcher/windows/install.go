//go:build windows

package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	answerFile = `X:\pxechamp.xml` // in RAM
	idle       = 20                // percent: Setup is at 9 when it asks its first question
)

// install starts Windows Setup, and tells PXEChamp what disks there are. Once somebody has answered in the web UI, it
// ends that Setup and starts another one with the answer file. When somebody goes on at the machine, it only waits.
func install(addr, boot string, command []string) {
	setup := begin(command)
	defer setup.wait()
	token := rand.Text()
	had := disks()
	firmware := "bios"
	var kind uint32
	if ok, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetFirmwareType").Call(uintptr(unsafe.Pointer(&kind))); ok != 0 && kind == 2 {
		firmware = "uefi"
	}
	tell := func(more url.Values) (state, rest string) {
		more.Set("token", token)
		client := http.Client{Timeout: 20 * time.Second}
		res, err := client.PostForm("http://"+addr+"/client/install", more)
		if err != nil {
			return "", ""
		}
		defer res.Body.Close()
		b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		switch {
		case res.StatusCode == http.StatusForbidden:
			return "refused", ""
		case err != nil || res.StatusCode != http.StatusOK:
			return "", ""
		}
		state, rest, _ = strings.Cut(string(b), "\n")
		return strings.TrimPrefix(state, "state="), rest
	}
	all := func() string { return hex.EncodeToString([]byte(had)) }
	hello := func() string {
		state, _ := tell(url.Values{"new": {"1"}, "boot": {boot}, "firmware": {firmware}, "disks": {all()}})
		return state
	}
	for known := false; ; time.Sleep(2 * time.Second) {
		if setup.ended() {
			return
		}
		if !known {
			switch hello() {
			case "":
			case "refused": // not for this Windows
				return
			default:
				known = true
			}
			continue
		}
		if at, has := progress(), disks(); at > idle || has != had { // somebody has clicked on in Setup
			tell(url.Values{"keyboard": {"1"}, "text": {hex.EncodeToString([]byte(fmt.Sprintf("%d %% %s", at, has)))}})
			return
		}
		state, answers := tell(url.Values{})
		switch state {
		case "gone": // PXEChamp was started again
			token, known = rand.Text(), false
		case "start":
			if disks() != had {
				tell(url.Values{"state": {"failed"}, "text": {hex.EncodeToString([]byte("The disks have changed. Nothing was erased."))}})
				return
			}
			if err := os.WriteFile(answerFile, []byte(answers), 0o600); err != nil {
				tell(url.Values{"state": {"failed"}, "text": {hex.EncodeToString([]byte(err.Error()))}})
				return
			}
			setup.kill()
			setup = begin(append(command, "/unattend:"+answerFile))
			for !setup.ended() {
				tell(url.Values{"state": {"writing"}, "percent": {fmt.Sprint(progress())}})
				time.Sleep(3 * time.Second)
			}
			return
		}
	}
}

// progress is how far Setup is, in percent.
func progress() uint64 {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\Setup\MoSetup\Volatile`, registry.QUERY_VALUE)
	if err != nil {
		return 0
	}
	defer k.Close()
	n, _, _ := k.GetIntegerValue("SetupProgress")
	return n
}

// program is Setup with all that it starts.
type program struct {
	job  windows.Handle
	done chan struct{}
}

func begin(command []string) *program {
	p := &program{done: make(chan struct{})}
	p.job, _ = windows.CreateJobObject(nil, nil)
	cmd := exec.Command(command[0], command[1:]...)
	if err := cmd.Start(); err != nil {
		close(p.done)
		return p
	}
	if h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid)); err == nil {
		windows.AssignProcessToJobObject(p.job, h)
		windows.CloseHandle(h)
	}
	go func() {
		cmd.Wait()
		close(p.done)
	}()
	return p
}

func (p *program) wait() { <-p.done }

func (p *program) ended() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

func (p *program) kill() {
	windows.TerminateJobObject(p.job, 1)
	p.wait()
}
