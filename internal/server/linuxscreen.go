package server

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// The screen of the Linux that a machine boots, as text; picture.go has the graphical one. Every image that can show
// it does, unless the setting says no (watchLine): the menu puts watcher/pxechamp-screen into the initramfs (Entry.ipxe). It connects to /client/linux;
// inside that connection runs SSH, with PXEChamp as the client: rows come out, keys go in.

const (
	watcherConfig = 256 // bytes at the end of its file, see watcher.c
	watcherWaits  = 900 // seconds without a connection until it ends
	screenKeyFile = "linuxscreen.pem"
	winScreen     = "pxechamp-screen.exe" // in pxechamp.cmd, too
)

// linuxState is what else there is to know of the screen of a Linux.
type linuxState struct {
	TTY      int       `json:"tty"`
	Graphics bool      `json:"graphics"`
	Chars    bool      `json:"chars,omitempty"`   // graphical, but it takes characters as a text console does
	Login    *sshLogin `json:"login,omitempty"`   // from one's own terminal
	Problem  string    `json:"problem,omitempty"` // why there is no picture
	Windows  bool      `json:"windows,omitempty"` // it is Windows Setup: the picture, mouse and keys, nothing else
	Files    bool      `json:"files,omitempty"`   // it takes files (dropfile.go)

	seen time.Time // it tells every second that it is there
	gold bool      // its yellow is the gold of PXEChamp (install.sh), which the watcher does not tell
}

// pass lets the watcher of one boot in. The token only says which boot it is: the first connection
// has to come from the address of the machine, and all later ones have to have its host key.
type pass struct {
	Token      string
	Password   string // for a login from one's own terminal
	Sent       bool   // the machine has its program
	HostKey    string
	Windows    bool   // it is for Windows Setup
	Unattended string // the ID of the Windows that shall be installed without somebody at the machine
	Soon       bool   // our program lends the image a network, so its screen comes at once
}

// sshKeyFile gives the key in a file of the data directory: that for the logins to the watchers, or the
// host key for those from a terminal. Without the file there is `without` until PXEChamp starts again.
func sshKeyFile(data, name, without string) func() ssh.Signer {
	return sync.OnceValue(func() ssh.Signer {
		k, err := loadSSHKey(filepath.Join(data, name))
		if err != nil {
			slog.Error(without+" until this is repaired and PXEChamp restarted", "err", err)
			return nil
		}
		return k
	})
}

// loadSSHKey reads a private key, made at the first start.
func loadSSHKey(file string) (ssh.Signer, error) {
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		_, key, _ := ed25519.GenerateKey(rand.Reader)
		var block *pem.Block
		if block, err = ssh.MarshalPrivateKey(key, "PXEChamp"); err == nil {
			b = pem.EncodeToMemory(block)
			err = writeSynced(file, b) // only its owner can read it
		}
	}
	if err != nil {
		return nil, err
	}
	return ssh.ParsePrivateKey(b)
}

// linuxScreen is the setting for the screen of Linux, on until somebody turns it off.
func linuxScreen(db *sql.DB) bool { return settingOr(db, "linux_screen", "true") == "true" }

// watchLine says whether the image id shows its screen when c starts it: when it can, and the setting is on.
// The answer sets ${watch} in iPXE, which loads the watcher then, and ${watchargs}, kernel arguments of the
// image for that. The caller holds mu.
func (app *webApp) watchLine(c *client, id string, t target) string {
	id, choice, _ := strings.Cut(id, "/")
	e := app.upd.entry(id)
	alone := e != nil && e.unattends() && choice == unattended
	if e != nil && e.Boot != nil && len(t.files) == 0 { // its submenu comes first
		return ""
	}
	if app.consoles.get(c.MAC).lives() { // somebody else says this MAC: the Linux there keeps its place
		return ""
	}
	c.pass = nil
	if e == nil || e.Screen == "" || e.Screen == "no" || !linuxScreen(app.db) && !alone { // that one needs the program for more
		return ""
	}
	password, _ := app.randomPassword() // "" = no login from a terminal
	c.pass = &pass{Token: rand.Text(), Password: password, Windows: e.Windows, Soon: e.ScreenNet}
	if alone {
		c.pass.Unattended = id
	}
	return "set watch 1\nset watchargs " + e.ScreenArgs + "\n"
}

// screenArchive is what comes behind the initramfs of the image. The kernel starts our program because it
// is /init. An argument (rdinit) would do that, too, but the installers of Proxmox VE and openSUSE copy it
// into the installed system, which then does not start.
// The /init of the image stays as /pxechamp-init, a file as well as a link, also one from an initramfs
// inside the kernel; our program puts it back. The kernel unpacks one name after the other, and the second
// name of a file becomes a hard link to the first one: here to /pxechamp/init, which is /init by then. As a
// pipe, because the kernel would open a file, and so follow a link. Its first name can not be made, as there
// is no /pxechamp yet, but the kernel remembers it.
func screenArchive(program []byte) []byte {
	return cpio(cpioFile{"pxechamp/init", 0o010644, 1, nil}, cpioFile{"pxechamp", 0o120777, 2, []byte("/")}, cpioFile{"pxechamp-init", 0o010644, 1, nil},
		cpioFile{"init", 0o120777, 3, []byte("x")}, // cuts the two apart
		cpioFile{"init", 0o100755, 4, program})
}

type cpioFile struct {
	name  string
	mode  int
	inode int // two with the same one are one file
	data  []byte
}

// cpio writes an archive as the kernel reads it (Documentation/driver-api/early-userspace/buffer-format.rst).
func cpio(files ...cpioFile) []byte {
	var b bytes.Buffer
	pad := func() { b.Write(make([]byte, -b.Len()&3)) }
	for _, f := range append(files, cpioFile{name: "TRAILER!!!"}) {
		links := 0
		for _, o := range files {
			if o.inode == f.inode {
				links++
			}
		}
		fmt.Fprintf(&b, "070701%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%s\x00",
			f.inode, f.mode, 0, 0, links, 0, len(f.data), 0, 0, 0, 0, len(f.name)+1, 0, f.name)
		pad()
		b.Write(f.data)
		pad()
	}
	return b.Bytes()
}

// handleWatcher gives a machine the watcher for this boot, once.
func (app *webApp) handleWatcher(w http.ResponseWriter, r *http.Request) {
	cs := app.clients
	cs.mu.Lock()
	var p pass
	c := cs.byMAC[parseMAC(r.URL.Query().Get("mac"))]
	ok := c != nil && c.pass != nil && !c.pass.Sent && c.IP == remoteIP(r)
	if ok {
		c.pass.Sent = true
		p = *c.pass
		if err := cs.flush(c.MAC); err != nil {
			slog.Error("clients", "mac", c.MAC, "err", err)
		}
	}
	cs.mu.Unlock()
	key := app.screenKey()
	if !ok || key == nil {
		http.NotFound(w, r)
		return
	}
	own := ssh.MarshalAuthorizedKey(key.PublicKey())
	host, port, _ := net.SplitHostPort(r.Context().Value(http.LocalAddrContextKey).(net.Addr).String())
	config := make([]byte, watcherConfig)
	w.Header().Set("Cache-Control", "no-store")
	if p.Windows {
		copy(config, fmt.Sprintf("%s %s %s", net.JoinHostPort(host, port), p.Token, own))
		z, _ := gzip.NewReader(bytes.NewReader(embedded("watcher/pxechamp-screen.exe.gz")))
		program, err := io.ReadAll(z)
		if err != nil {
			slog.Error("the screen of Windows Setup", "err", err)
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(program)+len(config)))
		w.Write(append(program, config...))
		return
	}
	watcher, dropbear := embedded("watcher/pxechamp-screen"), embedded("watcher/dropbear")
	copy(config, fmt.Sprintf("%s %s %d %s %d/%d/%d", host, port, watcherWaits, p.Token, len(watcher), len(dropbear), len(own))+
		lentNet(r.URL.Query().Get("mac"), r.URL.Query().Get("net"), host, remoteIP(r)))
	program := screenArchive(slices.Concat(watcher, dropbear, own, config))
	w.Header().Set("Content-Length", fmt.Sprint(len(program)))
	w.Write(program)
}

// lentNet is what the watcher needs to give the machine its address of iPXE again, net is
// IP/NETMASK/GATEWAY/SECONDS. "" = it waits for the network of the system.
func lentNet(mac, net_, server, client string) string {
	f := strings.Split(net_, "/")
	if len(f) != 4 || f[0] != client {
		return ""
	}
	ip, mask, gateway := net.ParseIP(f[0]).To4(), net.ParseIP(f[1]).To4(), net.ParseIP(f[2]).To4()
	if ip == nil || mask == nil {
		return ""
	}
	if gateway == nil || net.ParseIP(server).Mask(net.IPMask(mask)).Equal(ip.Mask(net.IPMask(mask))) {
		gateway = net.IPv4zero // PXEChamp is in the same net
	}
	lease, _ := strconv.Atoi(f[3])
	if lease <= 0 {
		lease = 3600
	}
	return fmt.Sprintf(" %s %s %s %d", parseMAC(mac), ip, gateway, lease)
}

// whose finds the machine and the boot of a token.
func (cs *clients) whose(token string) (c *client, p pass) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	for _, o := range cs.byMAC {
		if o.pass != nil && subtle.ConstantTimeCompare([]byte(token), []byte(o.pass.Token)) == 1 {
			c, p = o, *o.pass
		}
	}
	return c, p
}

// hostKey checks the host key of a machine, the first one of a boot stays.
func (cs *clients) hostKey(c *client, token, ip, key string) error {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	switch {
	case c.pass == nil || c.pass.Token != token:
		return errors.New("another boot has begun")
	case c.pass.HostKey == key:
		return nil
	case c.pass.HostKey != "":
		return errors.New("another host key than before")
	case ip != c.IP && ip != c.addr:
		return errors.New("not the address of the machine")
	}
	c.pass.HostKey = key
	if !c.loadedAt.IsZero() {
		if c.Usual == nil {
			c.Usual = map[string]int64{}
		}
		c.Usual[c.image] = time.Since(c.loadedAt).Milliseconds()
	}
	return cs.flush(c.MAC)
}

// handleLinux takes over the connection of a watcher until it ends.
func (app *webApp) handleLinux(w http.ResponseWriter, r *http.Request) {
	cl, p := app.clients.whose(r.URL.Query().Get("token"))
	key := app.screenKey()
	if cl == nil || key == nil {
		http.Error(w, "no such token", http.StatusForbidden) // it ends then
		return
	}
	mac := cl.MAC
	conn, _, err := http.NewResponseController(w).Hijack()
	if err != nil {
		slog.Error("linux screen", "err", err)
		return
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(30 * time.Second))
	io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: ssh\r\n\r\n")
	state := &linuxState{seen: time.Now(), Windows: p.Windows}
	sc, chans, reqs, err := ssh.NewClientConn(conn, mac, &ssh.ClientConfig{User: "root", Auth: []ssh.AuthMethod{ssh.PublicKeys(key)},
		HostKeyCallback: func(_ string, _ net.Addr, host ssh.PublicKey) error {
			return app.clients.hostKey(cl, p.Token, remoteIP(r), ssh.FingerprintSHA256(host))
		}})
	if err != nil {
		slog.Error("linux screen", "mac", mac, "ip", remoteIP(r), "err", err)
		return
	}
	client := ssh.NewClient(sc, chans, reqs)
	defer client.Close()
	s, err := client.NewSession()
	if err != nil {
		slog.Error("linux screen", "mac", mac, "err", err)
		return
	}
	keys, _ := s.StdinPipe()
	rows, _ := s.StdoutPipe()
	if err := s.Shell(); err != nil {
		slog.Error("linux screen", "mac", mac, "err", err)
		return
	}
	conn.SetDeadline(time.Time{})
	app.clients.mu.Lock()
	state.gold = cl.quickInstall()
	state.Files = !p.Windows && !strings.HasPrefix(cl.LastEntry, "ShredOS") // that one is only for erasing
	app.clients.mu.Unlock()
	c := &console{conn: conn, client: client, keys: keys, scr: newScreen(80, 25)}
	c.scr.linux = state
	if !app.consoles.add(mac, c) {
		return
	}
	host, _, _ := net.SplitHostPort(conn.LocalAddr().String())
	system := "Windows Setup"
	if !p.Windows {
		system = "Linux"
		app.login(mac, c, host, p.Password)
	}
	app.clients.logLinux(mac, "Screen of "+system+" connected")
	for in := bufio.NewReader(rows); err == nil; {
		conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		err = c.readFrame(in)
	}
	slog.Info("linux screen ended", "mac", mac, "err", err)
	app.consoles.remove(mac, c)
	app.serveSSH() // it may have been the last one
	app.clients.mu.Lock()
	cl.since, cl.LastSeen = time.Now(), time.Now().Unix()
	app.clients.changed(mac)
	app.clients.mu.Unlock()
	app.clients.logLinux(mac, "Screen of "+system+" ended")
}

// handleMessages gives what a Linux has said since its start (messages in watcher.c). Nothing of it is kept
// here: the system has all of it, also what came while it had no connection.
func (app *webApp) handleMessages(w http.ResponseWriter, r *http.Request) {
	c := app.consoles.get(parseMAC(r.PathValue("mac")))
	if c == nil || c.client == nil || c.scr.linux.Windows {
		problem(w, http.StatusNotFound, "no Linux of this machine is connected")
		return
	}
	s, err := c.client.NewSession()
	if err != nil {
		problem(w, http.StatusBadGateway, "the machine does not answer: "+err.Error())
		return
	}
	defer s.Close()
	stop := time.AfterFunc(time.Minute, func() { s.Close() })
	defer stop.Stop()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff") // the machine wrote it: never a page
	w.Header().Set("Cache-Control", "no-store")
	s.Stdout = &limited{w, 16 << 20}
	if err := s.Run("messages"); err != nil {
		slog.Error("messages of a Linux", "mac", r.PathValue("mac"), "err", err)
	}
}

// limited takes no more than n bytes.
type limited struct {
	io.Writer
	n int
}

func (l *limited) Write(b []byte) (int, error) {
	if l.n -= len(b); l.n < 0 {
		return 0, errors.New("too much")
	}
	return l.Writer.Write(b)
}

func (cs *clients) logLinux(mac, text string) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if c := cs.byMAC[mac]; c != nil {
		cs.note(c, "LINUX", text, false)
	}
}

// vgaColors are those of the Linux console, in the order of a VGA card.
var vgaColors = [16]string{"0;0;0", "0;0;170", "0;170;0", "0;170;170", "170;0;0", "170;0;170", "170;85;0", "170;170;170",
	"85;85;85", "85;85;255", "85;255;85", "85;255;255", "255;85;85", "255;85;255", "255;255;85", "255;255;255"}

// readFrame reads the rows that changed (struct frame of watcher.c).
func (c *console) readFrame(r io.Reader) error {
	var f struct {
		Type, TTY, Graphics, Rows uint8
		Cols, Lines, X, Y         uint16
	}
	if err := binary.Read(r, binary.LittleEndian, &f); err != nil {
		return err
	}
	if f.Type == 'P' || f.Type == 'J' || f.Type == 'E' {
		return c.readPicture(r, f.Type, int(f.Rows), int(f.Cols), int(f.Lines), int(f.X), int(f.Y))
	}
	if f.Type != 'S' || f.Cols > 500 || f.Lines > 200 {
		return fmt.Errorf("not a frame")
	}
	b := make([]byte, int(f.Rows)*(2+4*int(f.Cols)))
	if _, err := io.ReadFull(r, b); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	s, l := c.scr, c.scr.linux
	l.seen = time.Now()
	if len(b) == 0 && l.TTY == int(f.TTY) && l.Graphics == (f.Graphics != 0) && l.Chars == (f.Graphics == 2) && s.x == int(f.X) && s.y == int(f.Y) {
		return nil
	}
	if s.cols != int(f.Cols) || len(s.cells) != int(f.Lines) {
		s.cols, s.cells = int(f.Cols), make([][]cell, f.Lines)
		s.clear()
	}
	l.TTY, l.Graphics, l.Chars, s.x, s.y = int(f.TTY), f.Graphics != 0, f.Graphics == 2, int(f.X), int(f.Y)
	colors := vgaColors
	if l.gold {
		colors[6], colors[14] = "232;176;32", "232;176;32"
	}
	for len(b) > 0 {
		y := int(binary.LittleEndian.Uint16(b))
		if b = b[2:]; y >= len(s.cells) {
			return fmt.Errorf("no row %d", y)
		}
		for x := range s.cells[y] {
			v := binary.LittleEndian.Uint32(b[4*x:])
			fg, bg := v>>24&15, v>>28&7
			to := &s.cells[y][x]
			*to = cell{r: cmp.Or(rune(v&0x1fffff), ' '), style: style{fg: colors[fg]}}
			if to.r < ' ' {
				to.r = ' '
			}
			if bg != 0 {
				to.bg = colors[bg]
			}
		}
		b = b[4*s.cols:]
	}
	c.version++
	c.changed()
	return nil
}
