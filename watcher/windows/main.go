//go:build windows

// The screen of Windows Setup in the web UI: pxechamp.cmd starts this program in WinPE. It connects to PXEChamp as
// watcher.c does for a Linux and is the SSH server on that connection, for PXEChamp alone. All it can do is send
// the picture of the desktop, take mouse and keys, and restart the machine: no shell, no files. It ends with WinPE. As
// "pxechamp-screen.exe ask PAGE" and "pxechamp-screen.exe setup PROGRAM" it is Windows Unattended (install.go).
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	configSize = 256 // bytes at the end of this file, written by the server: IP:PORT TOKEN KEY, that of PXEChamp
	waits      = 15 * time.Minute
)

func main() {
	self, err := os.ReadFile(os.Args[0])
	if err != nil {
		return
	}
	addr, rest, _ := strings.Cut(strings.TrimRight(string(self[len(self)-configSize:]), "\x00"), " ")
	token, line, _ := strings.Cut(rest, " ")
	key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil {
		return
	}
	switch {
	case len(os.Args) == 3 && os.Args[1] == "ask":
		ask(addr, token, os.Args[2])
		return
	case len(os.Args) > 2 && os.Args[1] == "setup":
		setup(addr, os.Args[2:])
		return
	}
	config := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if !bytes.Equal(k.Marshal(), key.Marshal()) {
			return nil, errors.New("not PXEChamp")
		}
		return nil, nil
	}}
	_, host, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(host)
	config.AddHostKey(signer)
	for last := time.Now(); time.Since(last) < waits; time.Sleep(2 * time.Second) {
		conn, refused := connect(addr, token)
		if refused {
			return
		}
		if conn != nil {
			serve(conn, config)
			conn.Close()
			last = time.Now()
		}
	}
}

// connect returns a connection that the server accepted. refused: another boot has begun.
func connect(addr, token string) (conn net.Conn, refused bool) {
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return nil, false
	}
	conn.SetDeadline(time.Now().Add(30 * time.Second)) // the login, too
	fmt.Fprintf(conn, "GET /client/linux?token=%s HTTP/1.1\r\nHost: %s\r\n\r\n", token, addr)
	var head []byte
	for b := make([]byte, 1); !bytes.HasSuffix(head, []byte("\r\n\r\n")) && len(head) < 1000; head = append(head, b...) {
		if _, err := io.ReadFull(conn, b); err != nil {
			conn.Close()
			return nil, false
		}
	}
	if !bytes.HasPrefix(head, []byte("HTTP/1.1 101")) {
		conn.Close()
		return nil, bytes.HasPrefix(head, []byte("HTTP/1.1 403"))
	}
	return conn, false
}

func serve(conn net.Conn, config *ssh.ServerConfig) {
	sc, chans, reqs, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return
	}
	defer sc.Close()
	conn.SetDeadline(time.Time{})
	go ssh.DiscardRequests(reqs)
	for c := range chans {
		if c.ChannelType() != "session" {
			c.Reject(ssh.Prohibited, "only the screen")
			continue
		}
		ch, reqs, err := c.Accept()
		if err != nil {
			return
		}
		go func() {
			for r := range reqs {
				again := r.Type == "exec" && string(r.Payload[min(4, len(r.Payload)):]) == "restart" // its length comes first
				r.Reply(r.Type == "shell" || again, nil)
				if r.Type == "shell" {
					go stream(ch)
				} else if again {
					fmt.Fprintf(ch, "restart %s\n", bootNext())
					restart()
				} else if r.Type == "exec" {
					ch.Close()
				}
			}
		}()
	}
}

type frame struct { // struct frame in watcher/picture.h
	Type, TTY, Graphics, Rows uint8
	Cols, Lines, X, Y         uint16
}

// stream sends the tiles that change while somebody looks, and each second that it is there.
func stream(ch ssh.Channel) {
	defer ch.Close()
	var looking, used atomic.Int64 // looking: 0, or a new number each time that all of the picture is wanted
	news := make(chan struct{}, 1)
	go func() {
		defer ch.Close()
		for b := make([]byte, 6); ; {
			if _, err := io.ReadFull(ch, b[:1]); err != nil {
				return
			}
			if b[0] != 0xfe { // text, which nobody sends to a picture
				continue
			}
			if _, err := io.ReadFull(ch, b[1:]); err != nil {
				return
			}
			x, y := binary.LittleEndian.Uint16(b[2:]), binary.LittleEndian.Uint16(b[4:])
			if b[1] == 'v' {
				looking.Store(int64(x) * time.Now().UnixNano())
			} else {
				input(b[1], x, y)
				used.Store(time.Now().UnixNano())
			}
			select {
			case news <- struct{}{}:
			default:
			}
		}
	}()
	s := newScreen()
	defer s.close()
	var alive time.Time
	var seen int64
	for {
		start := time.Now()
		var out bytes.Buffer
		if start.Sub(alive) >= time.Second {
			alive = start
			binary.Write(&out, binary.LittleEndian, frame{Type: 'S', Graphics: 1})
		}
		v := looking.Load()
		if v != 0 {
			s.grab(&out, v != seen)
		}
		seen = v
		took := time.Since(start)
		if _, err := ch.Write(out.Bytes()); err != nil {
			return
		}
		// as in watcher.c: 10 pictures a second and 10 % of a CPU, 2 while nothing changes, 25 and 30 % while somebody uses it
		busy := func() bool { return time.Since(time.Unix(0, used.Load())) < 2*time.Second }
		rest, least := 10*took, 100*time.Millisecond
		switch {
		case v == 0:
			least = time.Second
		case busy():
			rest, least = 3*took, 40*time.Millisecond
		case s.still >= 20:
			least = 500 * time.Millisecond
		}
		select {
		case <-time.After(max(rest, least)):
		case <-news:
			if s.still = 0; v != 0 {
				time.Sleep(time.Until(start.Add(max(3*took, 40*time.Millisecond))))
			}
		}
	}
}
