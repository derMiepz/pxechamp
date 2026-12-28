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

	"golang.org/x/sys/windows"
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

// ask tells PXEChamp what disks there are, and waits until somebody has answered in the web UI. The answer file is the
// answer; setup runs next.
func ask(addr, boot string) {
	firmware := "bios"
	var kind uint32
	if ok, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetFirmwareType").Call(uintptr(unsafe.Pointer(&kind))); ok != 0 && kind == 2 {
		firmware = "uefi"
	}
	i, had, known := installer{addr: addr}, "", false
	for ; ; time.Sleep(2 * time.Second) {
		more, now := url.Values{}, disks()
		if !known {
			i.token = rand.Text()
			more = url.Values{"new": {"1"}, "boot": {boot}, "firmware": {firmware}}
		}
		if !known || now != had {
			more.Set("disks", hex.EncodeToString([]byte(now)))
		}
		state, answers := i.tell(more)
		switch {
		case state == "": // no answer, or a refusal
			continue
		case state == "gone": // PXEChamp was started again
			known = false
			continue
		case state == "start" && now != had:
			i.failed("The disks have changed. Nothing was erased.")
			known = false
			continue
		case state == "start":
			if err := errors.Join(os.WriteFile(answerFile, []byte(answers), 0o600), os.WriteFile(tokenFile, []byte(i.token), 0o600)); err != nil {
				i.failed(err.Error())
				continue
			}
			return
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
