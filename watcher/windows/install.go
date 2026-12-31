//go:build windows

package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

const (
	answerFile = `X:\pxechamp.xml` // in RAM, as the next one
	tokenFile  = `X:\pxechamp.txt`
)

// installer talks to handleInstaller in install.go of the server.
type installer struct{ addr, token string }

func (i *installer) tell(more url.Values) (state, rest string) {
	more.Set("token", i.token)
	client := http.Client{Timeout: 20 * time.Second}
	res, err := client.PostForm("http://"+i.addr+"/client/install", more)
	if err != nil {
		return "", ""
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil || res.StatusCode != http.StatusOK {
		return "", ""
	}
	state, rest, _ = strings.Cut(string(b), "\n")
	return strings.TrimPrefix(state, "state="), rest
}

func (i *installer) failed(why string) {
	i.tell(url.Values{"state": {"failed"}, "text": {hex.EncodeToString([]byte(why))}})
}

// ask tells PXEChamp what disks there are, and waits until somebody has answered in the web UI, at page. The answer file is the
// answer; setup runs next. When somebody has answered beforehand (zerotouch.go), it counts down until then, and any key stops it.
func ask(addr, boot, page string) {
	firmware := "bios"
	var kind uint32
	if ok, _, _ := kernel32.NewProc("GetFirmwareType").Call(uintptr(unsafe.Pointer(&kind))); ok != 0 && kind == 2 {
		firmware = "uefi"
	}
	i, had, known := installer{addr: addr}, "", false
	c := countdown{page: page}
	for wait := time.Duration(0); ; wait = 2 * time.Second {
		c.wait(wait)
		more, now := url.Values{}, disks()
		isNew := !known
		if isNew {
			i.token = rand.Text()
			more = url.Values{"new": {"1"}, "boot": {boot}, "firmware": {firmware}}
		}
		if isNew || now != had {
			more.Set("disks", hex.EncodeToString([]byte(now)))
		}
		c.look()
		if c.pressed && !isNew {
			more = url.Values{"keyboard": {"1"}}
			now = had // it tells them the next time
		}
		state, rest := i.tell(more)
		if state == "" { // no answer, or a refusal
			continue
		}
		c.look()
		switch {
		case state == "gone": // PXEChamp was started again
			known = false
			c.stop("PXEChamp has restarted. Nothing was erased.")
			continue
		case state == "start" && now != had:
			i.failed("The disks have changed. Nothing was erased.")
			known = false
			c.stop("The disks have changed. Nothing was erased.")
			continue
		case state == "start" && c.pressed: // in the last moment
			i.failed("Somebody pressed a key. Nothing was erased.")
			known, c.pressed = false, false
			c.stop("Cancelled. Nothing was erased.")
			continue
		case state == "start":
			if err := errors.Join(os.WriteFile(answerFile, []byte(rest), 0o600), os.WriteFile(tokenFile, []byte(i.token), 0o600)); err != nil {
				i.failed(err.Error())
				continue
			}
			return
		case isNew && strings.Contains(state+"\n"+rest, "auto=1\n"), state == "auto":
			c.show(state + "\n" + rest)
			c.soon = isNew // the time counts from the next word on
		case c.pressed:
			c.pressed = false
			c.stop("Cancelled. Nothing was erased.")
		default:
			c.stop(strings.TrimSpace(value(rest, "note") + ". Nothing was erased."))
		}
		known, had = true, now
	}
}

// setup runs Windows Setup with the answer file, and tells PXEChamp how far it is.
func setup(addr string, command []string) {
	token, _ := os.ReadFile(tokenFile)
	i := installer{addr, string(token)}
	cmd := exec.Command(command[0], append(command[1:], "/unattend:"+answerFile)...)
	if err := cmd.Start(); err != nil {
		i.failed(err.Error())
		return
	}
	done := make(chan struct{})
	go func() {
		cmd.Wait()
		close(done)
	}()
	for {
		i.tell(url.Values{"state": {"writing"}, "percent": {fmt.Sprint(progress())}})
		select {
		case <-done:
			return
		case <-time.After(3 * time.Second):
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
