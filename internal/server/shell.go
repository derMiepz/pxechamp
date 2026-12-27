package server

import (
	"cmp"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/net/websocket"
)

// A console of one's own in the Linux that a machine booted, as root: in the browser (handleShell), or in
// one's own terminal, for which PXEChamp is an SSH server. Both go through the SSH connection that the
// machine has made for its screen (linuxscreen.go), so no port is open there.

type shell struct {
	*ssh.Session
	in  io.Writer
	out io.Reader
	mu  sync.Mutex // for in
}

var termName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+_-]{0,40}$`)

// shell starts one, Close ends it.
func (c *console) shell(term string, cols, rows uint16) (*shell, error) {
	s, err := c.client.NewSession()
	if err != nil {
		return nil, err
	}
	in, _ := s.StdinPipe()
	out, _ := s.StdoutPipe()
	if !termName.MatchString(term) {
		term = "xterm"
	}
	if err := s.Start(fmt.Sprintf("%s %d %d", term, cmp.Or(cols, 80), cmp.Or(rows, 24))); err != nil {
		s.Close()
		return nil, err
	}
	return &shell{Session: s, in: in, out: out}, nil
}

// Write types b. It goes in parts of up to 255 bytes, each after its length: 0 is a new size.
func (s *shell) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for part := range slices.Chunk(b, 255) {
		if _, err := s.in.Write(append([]byte{byte(len(part))}, part...)); err != nil {
			return 0, err
		}
	}
	return len(b), nil
}

func (s *shell) resize(cols, rows uint16) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.in.Write([]byte{0, byte(cols), byte(cols >> 8), byte(rows), byte(rows >> 8)})
}

// message is one of the WebSocket. From the browser: binary = keys, "COLS ROWS" = the new size, "" = it has
// shown one of ours. To it: binary = output.
type message struct {
	kind byte
	data []byte
}

var messages = websocket.Codec{
	Marshal: func(v any) ([]byte, byte, error) { return v.(message).data, v.(message).kind, nil },
	Unmarshal: func(b []byte, kind byte, v any) error {
		*v.(*message) = message{kind, b}
		return nil
	},
}

// ownPage says whether a page of PXEChamp asks for a WebSocket, else it answers.
func ownPage(w http.ResponseWriter, r *http.Request) bool {
	post := r.Clone(r.Context())
	post.Method = http.MethodPost // a GET is no danger else, but any page can open a WebSocket
	err := http.NewCrossOriginProtection().Check(post)
	if err != nil {
		problem(w, http.StatusForbidden, err.Error())
	}
	return err == nil
}

// socket makes a WebSocket of r. It ends when serve returns, with the page, or when its login ends.
func (app *webApp) socket(w http.ResponseWriter, r *http.Request, serve func(ws *websocket.Conn)) {
	websocket.Server{Handler: func(ws *websocket.Conn) {
		ws.MaxPayloadBytes = 1 << 16
		gone := make(chan struct{})
		defer close(gone)
		go func() {
			tick := time.NewTicker(9 * time.Second) // a proxy ends what is silent
			defer tick.Stop()
			for {
				select {
				case <-gone:
					return
				case <-tick.C:
				}
				if app.auth.session(r) == "" || messages.Send(ws, message{websocket.PingFrame, nil}) != nil {
					ws.Close()
					return
				}
			}
		}()
		serve(ws)
	}}.ServeHTTP(w, r)
}

// handleShell is a console for the browser.
func (app *webApp) handleShell(w http.ResponseWriter, r *http.Request) {
	if !ownPage(w, r) {
		return
	}
	mac := parseMAC(r.PathValue("mac"))
	c := app.consoles.linux()[mac]
	if c == nil || c.scr.linux.Windows {
		problem(w, http.StatusNotFound, "there is no Linux that shows its screen")
		return
	}
	size := func(s string) (cols, rows uint16) {
		fmt.Sscan(s, &cols, &rows)
		return
	}
	cols, rows := size(r.URL.Query().Get("size"))
	sh, err := c.shell("xterm-256color", cols, rows)
	if err != nil {
		slog.Error("console", "mac", mac, "err", err)
		problem(w, http.StatusBadGateway, "the machine does not answer")
		return
	}
	defer sh.Close()
	app.clients.logLinux(mac, "Console opened in the web UI")
	app.socket(w, r, func(ws *websocket.Conn) {
		room := make(chan struct{}, 16) // else a flood of text fills the memory of the browser
		gone := make(chan struct{})
		go func() {
			defer ws.Close()
			for b := make([]byte, 1<<15); ; {
				n, err := sh.out.Read(b)
				if err != nil {
					return
				}
				select {
				case room <- struct{}{}:
				case <-gone:
					return
				}
				if messages.Send(ws, message{websocket.BinaryFrame, b[:n]}) != nil {
					return
				}
			}
		}()
		defer close(gone)
		for {
			var m message
			if messages.Receive(ws, &m) != nil {
				return
			}
			switch {
			case m.kind == websocket.BinaryFrame:
				if _, err := sh.Write(m.data); err != nil {
					return
				}
			case len(m.data) > 0:
				sh.resize(size(string(m.data)))
			default:
				select {
				case <-room:
				default:
				}
			}
		}
	})
}

// sshPort is that of the login from one's own terminal.
var sshPort = "2222"

const sshHostFile = "ssh_host.pem"

// sshLogin is what somebody needs for it. The password holds for this boot.
type sshLogin struct {
	User        string `json:"user"`
	Host        string `json:"host"`
	Port        string `json:"port"`
	Password    string `json:"password"`
	Fingerprint string `json:"fingerprint"` // of PXEChamp, always the same one
}

// linux are the machines whose Linux shows its screen.
func (cs *consoles) linux() map[string]*console {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	found := map[string]*console{}
	for mac, c := range cs.byMAC {
		if c.scr.linux != nil {
			found[mac] = c
		}
	}
	return found
}

// serveSSH listens as long as there is a machine to log in to. It returns the port, "" = it can not.
func (app *webApp) serveSSH() string {
	app.sshMu.Lock()
	defer app.sshMu.Unlock()
	need := false
	for _, c := range app.consoles.linux() {
		need = need || !c.scr.linux.Windows
	}
	if !need && app.sshOn != nil {
		app.sshOn.Close()
		app.sshOn = nil
	}
	if need && app.sshOn == nil && app.sshHost() != nil {
		host, _, _ := net.SplitHostPort(app.about.Listen)
		l, err := net.Listen("tcp", net.JoinHostPort(host, sshPort))
		if err != nil {
			slog.Error("no login from a terminal", "err", err)
			return ""
		}
		app.sshOn = l
		go func() {
			for {
				conn, err := l.Accept()
				if errors.Is(err, net.ErrClosed) {
					return
				}
				if err != nil { // too many open files
					time.Sleep(time.Second)
					continue
				}
				go app.handleSSH(conn)
			}
		}()
	}
	if app.sshOn == nil {
		return ""
	}
	_, port, _ := net.SplitHostPort(app.sshOn.Addr().String())
	return port
}

var hostName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*$`) // the machine says it, and it ends in a command to copy

// login makes the one for c, which has just connected at the address host of PXEChamp.
func (app *webApp) login(mac string, c *console, host, password string) {
	port := app.serveSSH()
	if port == "" || password == "" {
		return
	}
	user := strings.ReplaceAll(mac, ":", "")
	app.clients.mu.Lock()
	name, same := "", 0
	if cl := app.clients.byMAC[mac]; cl != nil {
		name = cl.Hostname
	}
	for _, o := range app.clients.byMAC {
		if strings.EqualFold(o.Hostname, name) {
			same++
		}
	}
	app.clients.mu.Unlock()
	if hostName.MatchString(name) && same == 1 {
		user = name
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.scr.linux.Login = &sshLogin{user, host, port, password, ssh.FingerprintSHA256(app.sshHost().PublicKey())}
	c.version++
}

// reach finds the machine of a login by its name on the page, or its MAC.
func (app *webApp) reach(user string) (mac string, c *console, l sshLogin) {
	for mac, c := range app.consoles.linux() {
		c.mu.Lock()
		l := c.scr.linux.Login
		c.mu.Unlock()
		if l != nil && (strings.EqualFold(user, l.User) || parseMAC(user) == mac) {
			return mac, c, *l
		}
	}
	return "", nil, l
}

// split takes NAME:PASSWORD apart, so that one line to copy is enough. A MAC may have colons itself.
func (app *webApp) split(user string) (name, password string) {
	if i := strings.LastIndex(user, ":"); i > 0 {
		if _, c, _ := app.reach(user); c == nil {
			return user[:i], user[i+1:]
		}
	}
	return user, ""
}

var sshWaiting = make(chan struct{}, 32) // connections without a login yet

// handleSSH is one connection of somebody's terminal. It leads to the boot that was there at the login.
func (app *webApp) handleSSH(conn net.Conn) {
	defer conn.Close()
	select {
	case sshWaiting <- struct{}{}:
	default:
		return
	}
	type to struct {
		mac string
		c   *console
	}
	allow := func(mac string, c *console) (*ssh.Permissions, error) {
		return &ssh.Permissions{ExtraData: map[any]any{"to": to{mac, c}}}, nil
	}
	ip, _, _ := net.SplitHostPort(conn.RemoteAddr().String())
	// the names are not in the log: they may hold a password
	check := func(name, password string) (*ssh.Permissions, error) {
		mac, c, l := app.reach(name)
		app.sshMu.Lock()
		defer app.sshMu.Unlock()
		if app.sshFails.tooMany() {
			return nil, errors.New("too many wrong passwords")
		}
		if c == nil || subtle.ConstantTimeCompare([]byte(password), []byte(l.Password)) != 1 {
			app.sshFails.add()
			slog.Warn("ssh login: wrong name or password", "ip", ip)
			return nil, errors.New("wrong name or password")
		}
		return allow(mac, c)
	}
	config := &ssh.ServerConfig{
		ServerVersion: "SSH-2.0-PXEChamp",
		MaxAuthTries:  20, // an agent offers all of its keys first; passwords have a limit of their own
		NoClientAuth:  true,
		NoClientAuthCallback: func(m ssh.ConnMetadata) (*ssh.Permissions, error) { // the first thing a client tries
			name, password := app.split(m.User())
			if password == "" {
				return nil, errors.New("no password in the name")
			}
			return check(name, password)
		},
		PasswordCallback: func(m ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			name, _ := app.split(m.User())
			return check(name, string(password))
		},
		PublicKeyCallback: func(m ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			d, _ := loadInstallDefaults(app.db)
			name, _ := app.split(m.User())
			if mac, c, _ := app.reach(name); c != nil {
				for line := range strings.Lines(d.Keys) {
					if own, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line)); err == nil && string(own.Marshal()) == string(key.Marshal()) {
						return allow(mac, c)
					}
				}
			}
			return nil, errors.New("not a key of the defaults of Quick install")
		},
	}
	config.AddHostKey(app.sshHost())
	conn.SetDeadline(time.Now().Add(2 * time.Minute))
	sc, chans, reqs, err := ssh.NewServerConn(conn, config)
	<-sshWaiting
	if err != nil {
		return
	}
	conn.SetDeadline(time.Time{})
	go ssh.DiscardRequests(reqs)
	t := sc.Permissions.ExtraData["to"].(to)
	slog.Info("ssh login", "mac", t.mac, "ip", ip)
	app.clients.logLinux(t.mac, "Login over SSH from "+ip)
	for n := range chans {
		if n.ChannelType() != "session" {
			n.Reject(ssh.Prohibited, "only a shell")
			continue
		}
		go t.c.session(n)
	}
}

// session is a shell for a terminal; no files, no single commands.
func (c *console) session(n ssh.NewChannel) {
	ch, reqs, err := n.Accept()
	if err != nil {
		return
	}
	defer ch.Close()
	pty := struct {
		Term                      string
		Cols, Rows, Width, Height uint32
		Modes                     string
	}{Term: "xterm"}
	var sh *shell
	for r := range reqs {
		ok := false
		switch r.Type {
		case "pty-req":
			ok = ssh.Unmarshal(r.Payload, &pty) == nil
		case "window-change":
			var size struct{ Cols, Rows, Width, Height uint32 }
			if ok = sh != nil && ssh.Unmarshal(r.Payload, &size) == nil; ok {
				sh.resize(uint16(size.Cols), uint16(size.Rows))
			}
		case "shell":
			if sh != nil {
				break
			}
			if sh, err = c.shell(pty.Term, uint16(pty.Cols), uint16(pty.Rows)); err != nil {
				fmt.Fprint(ch.Stderr(), "The machine does not answer.\r\n")
				return
			}
			defer sh.Close()
			ok = true
			go func() {
				io.Copy(sh, ch)
				sh.Write([]byte{4}) // the end of the input, as Ctrl+D
			}()
			go func() {
				io.Copy(ch, sh.out)
				var status struct{ Status uint32 }
				if err, ok := errors.AsType[*ssh.ExitError](sh.Wait()); ok {
					status.Status = uint32(err.ExitStatus())
				}
				ch.SendRequest("exit-status", false, ssh.Marshal(status))
				ch.Close()
			}()
		}
		if r.WantReply {
			r.Reply(ok, nil)
		}
	}
}
