package server

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/net/websocket"
)

func init() { sshPort = "0" }

// fakeShells answers as shell in watcher.c: it says how it was started, then what comes in. "exit" ends it with 3.
func fakeShells(chans <-chan ssh.NewChannel) {
	for n := range chans {
		ch, reqs, _ := n.Accept()
		go func() {
			defer ch.Close()
			r := <-reqs
			go ssh.DiscardRequests(reqs)
			r.Reply(true, nil)
			if string(r.Payload[4:]) == "restart" {
				io.WriteString(ch, "restart network\n")
				return
			}
			if string(r.Payload[4:]) == "file" { // it has 1000 bytes free
				io.WriteString(ch, "file\n")
				head := make([]byte, 9)
				io.ReadFull(ch, head)
				name, b := make([]byte, head[8]), make([]byte, binary.LittleEndian.Uint64(head))
				io.ReadFull(ch, name)
				if len(b) > 1000 {
					io.WriteString(ch, "full 1000\n")
					return
				}
				io.WriteString(ch, "go\n")
				if n, _ := io.ReadFull(ch, b); n == len(b) {
					fmt.Fprintf(ch, "done /root/%s=%s\n", name, b)
				}
				return
			}
			fmt.Fprintf(ch, "%s %s|", r.Type, r.Payload[4:])
			for {
				size, b := make([]byte, 1), make([]byte, 255)
				if _, err := io.ReadFull(ch, size); err != nil {
					return
				}
				if size[0] == 0 {
					io.ReadFull(ch, b[:4])
					fmt.Fprintf(ch, "%dx%d|", binary.LittleEndian.Uint16(b), binary.LittleEndian.Uint16(b[2:]))
					continue
				}
				io.ReadFull(ch, b[:size[0]])
				ch.Write(b[:size[0]])
				if string(b[:4]) == "exit" {
					ch.SendRequest("exit-status", false, ssh.Marshal(struct{ N uint32 }{3}))
					return
				}
			}
		}()
	}
}

// typedLinux connects a Linux that takes keys, as the machine mac with this name.
func (ts *testApp) typedLinux(t *testing.T, mac, name string) (ssh.Channel, *sshLogin) {
	t.Helper()
	http.Get(ts.URL + "/client/next?platform=efi&mac=" + mac)
	key := newHostKey(t)
	cs := ts.app.clients
	cs.mu.Lock()
	cl := cs.byMAC[mac]
	cl.IP, cl.Hostname = "127.0.0.1", name
	cl.pass = &pass{Token: mac, Password: "one-two-" + mac[15:]}
	cs.mu.Unlock()
	conn := ts.linux(t, mac, ts.app.screenKey().PublicKey(), key)
	for range 100 {
		if c := ts.app.consoles.get(mac); c != nil {
			c.mu.Lock()
			l := c.scr.linux.Login
			c.mu.Unlock()
			if l != nil {
				return conn, l
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no login")
	return nil, nil
}

func until(t *testing.T, r io.Reader, want string) string {
	t.Helper()
	got, b := "", make([]byte, 1)
	for !strings.HasSuffix(got, want) {
		if _, err := r.Read(b); err != nil {
			t.Fatalf("%q, then %v, want %q", got, err, want)
		}
		got += string(b)
	}
	return got
}

func dialSSH(l *sshLogin, user string, auth ...ssh.AuthMethod) (*ssh.Client, error) {
	return ssh.Dial("tcp", net.JoinHostPort("127.0.0.1", l.Port), &ssh.ClientConfig{User: user, Auth: auth, Timeout: 5 * time.Second,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			if ssh.FingerprintSHA256(key) != l.Fingerprint {
				return fmt.Errorf("another host key")
			}
			return nil
		}})
}

func TestMessages(t *testing.T) {
	ts := withTool(t)
	c := ts.loggedIn(t)
	ts.typedLinux(t, mac1, "nas")
	ts.want(t, c, "GET", "/api/clients/"+mac1+"/messages", "", 200, "exec messages|")
	ts.want(t, c, "GET", "/api/clients/52:54:00:99:00:02/messages", "", 404, "")
	ts.want(t, http.DefaultClient, "GET", "/api/clients/"+mac1+"/messages", "", 401, "")
	if r, err := c.Get(ts.URL + "/api/clients/" + mac1 + "/messages"); err != nil || r.Header.Get("X-Content-Type-Options") != "nosniff" || r.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("a browser could take it for a page: %v %v", r, err)
	}
	if _, err := (&limited{io.Discard, 3}).Write([]byte("four")); err == nil {
		t.Error("no limit")
	}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(b)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestSSHLogin(t *testing.T) {
	ts := withTool(t)
	c := ts.loggedIn(t)
	conn, l := ts.typedLinux(t, mac1, "nas")
	_, l2 := ts.typedLinux(t, "52:54:00:99:00:02", "$(id)")
	if l.User != "nas" || l2.User != "525400990002" || l.Host != "127.0.0.1" || l.Port != l2.Port {
		t.Errorf("%+v %+v", l, l2)
	}
	for _, user := range []string{"nas", "525400990001", "52-54-00-99-00-01"} {
		sc, err := dialSSH(l, user, ssh.Password(l.Password))
		if err != nil {
			t.Fatalf("%s: %v", user, err)
		}
		defer sc.Close()
		s, _ := sc.NewSession()
		in, _ := s.StdinPipe()
		out, _ := s.StdoutPipe()
		s.RequestPty("vt100; x", 30, 100, nil) // rows first
		if err := s.Shell(); err != nil {
			t.Fatal(err)
		}
		until(t, out, "exec xterm 100 30|")
		s.WindowChange(40, 300)
		until(t, out, "300x40|")
		long := strings.Repeat("long", 200) + "."
		io.WriteString(in, long)
		if got := until(t, out, "."); got != long {
			t.Errorf("%d bytes came back, %d went in", len(got), len(long))
		}
		io.WriteString(in, "exit")
		if err, ok := s.Wait().(*ssh.ExitError); !ok || err.ExitStatus() != 3 {
			t.Errorf("%s: ended with %v", user, err)
		}
		s, _ = sc.NewSession()
		if s.Run("id") == nil {
			t.Error("a single command")
		}
		if _, err := sc.Dial("tcp", "127.0.0.1:80"); err == nil {
			t.Error("a forwarded port")
		}
	}

	mine := newHostKey(t)
	keys := []ssh.Signer{}
	for range 8 { // an agent with many
		keys = append(keys, newHostKey(t))
	}
	if _, err := dialSSH(l, "nas", ssh.PublicKeys(mine)); err == nil {
		t.Error("an unknown key")
	}
	ts.want(t, c, "POST", "/api/install/keys", fmt.Sprintf(`{"key":%q,"name":"me"}`, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(mine.PublicKey())))), 204, "")
	if sc, err := dialSSH(l, "nas", ssh.PublicKeys(append(keys, mine)...)); err != nil {
		t.Error(err)
	} else {
		sc.Close()
	}
	if sc, err := dialSSH(l, "nas", ssh.PublicKeys(keys...), ssh.Password(l.Password)); err != nil {
		t.Errorf("a password after 8 keys: %v", err)
	} else {
		sc.Close()
	}
	ts.want(t, c, "GET", "/api/v1/machines/"+mac1+"/log", "", 200, "Login over SSH from 127.0.0.1")

	var log lockedBuffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	for _, user := range []string{"nas:" + l.Password, "52:54:00:99:00:01:" + l.Password} { // all in one line
		if sc, err := dialSSH(l, user); err != nil {
			t.Errorf("%s: %v", user, err)
		} else {
			sc.Close()
		}
	}
	for _, user := range []string{"nas:" + l2.Password, "nas:", "other:" + l.Password, l.Password + ":nas"} {
		if _, err := dialSSH(l, user); err == nil {
			t.Errorf("a login as %s", user)
		}
	}
	if sc, err := dialSSH(l, "nas:wrong", ssh.Password(l.Password)); err != nil { // asked after that
		t.Error(err)
	} else {
		sc.Close()
	}
	slog.SetDefault(old)
	time.Sleep(100 * time.Millisecond)
	if s := log.String(); strings.Contains(s, l.Password) || strings.Contains(s, l2.Password) || strings.Count(s, "wrong name or password") != 4 {
		t.Errorf("the log: %s", s)
	}
	ts.app.sshMu.Lock()
	ts.app.sshFails = nil
	ts.app.sshMu.Unlock()

	for user, password := range map[string]string{"nas": l2.Password, "525400990002": l.Password, "root": l.Password, "": ""} {
		if _, err := dialSSH(l, user, ssh.Password(password)); err == nil {
			t.Errorf("%q with %q", user, password)
		}
	}
	for range maxFails {
		dialSSH(l, "nas", ssh.Password("x"))
	}
	if _, err := dialSSH(l, "nas", ssh.Password(l.Password)); err == nil {
		t.Error("no limit for wrong passwords")
	}

	sc, err := dialSSH(l, "nas", ssh.PublicKeys(mine))
	if err != nil {
		t.Fatal(err)
	}
	s, _ := sc.NewSession()
	s.Shell()
	conn.Close() // the machine is gone, the other one is there
	s.Wait()
	if _, err := dialSSH(l, "nas", ssh.PublicKeys(mine)); err == nil {
		t.Error("a login to a machine that is gone")
	}
	ts.app.consoles.close("52:54:00:99:00:02")
	for range 100 {
		if _, err := net.Dial("tcp", "127.0.0.1:"+l.Port); err != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("the port stays open without a machine")
}

func TestShell(t *testing.T) {
	ts := withTool(t)
	c := ts.loggedIn(t)
	conn, _ := ts.typedLinux(t, mac1, "nas")
	u, _ := url.Parse(ts.URL)
	open := func(client *http.Client, origin string) (*websocket.Conn, error) {
		cfg, _ := websocket.NewConfig("ws://"+u.Host+"/api/clients/"+mac1+"/shell?size=90+20", origin)
		if client.Jar != nil {
			for _, k := range client.Jar.(*cookiejar.Jar).Cookies(u) {
				cfg.Header.Add("Cookie", k.String())
			}
		}
		ws, err := cfg.DialContext(t.Context())
		if err == nil {
			ws.PayloadType = websocket.BinaryFrame
			ws.SetDeadline(time.Now().Add(10 * time.Second))
		}
		return ws, err
	}
	if _, err := open(http.DefaultClient, ts.URL); err == nil {
		t.Error("without a login")
	}
	if _, err := open(c, "http://evil.example"); err == nil {
		t.Error("from another page")
	}
	ws, err := open(c, ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	until(t, ws, "exec xterm-256color 90 20|")
	websocket.Message.Send(ws, "120 33")
	until(t, ws, "120x33|")
	ws.Write([]byte("grüße."))
	until(t, ws, "grüße.")
	ts.want(t, c, "GET", "/api/v1/machines/"+mac1+"/log", "", 200, "Console opened in the web UI")

	for range 30 { // nothing was shown yet, says the browser: so no more than 16 messages come
		ws.Write([]byte("x."))
		time.Sleep(10 * time.Millisecond)
	}
	ws.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	got, _ := io.ReadAll(ws)
	if n := strings.Count(string(got), "."); n > 16 {
		t.Errorf("%d messages without an answer", n)
	}
	ws.SetDeadline(time.Now().Add(10 * time.Second))
	for range 40 {
		websocket.Message.Send(ws, "")
	}
	ws.Write([]byte("exit"))
	if b, err := io.ReadAll(ws); err != nil || !strings.HasSuffix(string(b), "exit") {
		t.Errorf("after the end: %q %v", b, err)
	}

	ws, err = open(c, ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	until(t, ws, "|")
	conn.Close()
	if _, err := io.ReadAll(ws); err != nil {
		t.Errorf("the machine is gone: %v", err)
	}
}
