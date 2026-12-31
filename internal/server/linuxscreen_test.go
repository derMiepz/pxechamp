package server

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/net/websocket"
)

func newHostKey(t *testing.T) ssh.Signer {
	t.Helper()
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	s, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (ts *testApp) get(t *testing.T, path string) string {
	t.Helper()
	status, body := ts.call(t, http.DefaultClient, "GET", path, "")
	if status != 200 {
		t.Fatalf("GET %s: %d", path, status)
	}
	return body
}

// linux connects as the watcher does and is the SSH server there; nil when PXEChamp does not log in.
func (ts *testApp) linux(t *testing.T, token string, own ssh.PublicKey, host ssh.Signer) ssh.Channel {
	t.Helper()
	conn, err := net.Dial("tcp", strings.TrimPrefix(ts.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	fmt.Fprintf(conn, "GET /client/linux?token=%s HTTP/1.1\r\nHost: x\r\n\r\n", token)
	b := make([]byte, 1)
	for head := ""; !strings.HasSuffix(head, "\r\n\r\n"); head += string(b) {
		if _, err := conn.Read(b); err != nil {
			t.Fatal(err)
		}
	}
	config := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if string(key.Marshal()) != string(own.Marshal()) {
			return nil, fmt.Errorf("another key")
		}
		return nil, nil
	}}
	config.AddHostKey(host)
	_, chans, reqs, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return nil
	}
	go ssh.DiscardRequests(reqs)
	for n := range chans {
		ch, reqs, _ := n.Accept()
		for r := range reqs {
			r.Reply(r.Type == "shell", nil)
			if r.Type == "shell" {
				go ssh.DiscardRequests(reqs)
				go fakeShells(chans)
				return ch
			}
		}
	}
	return nil
}

func frame(rows map[uint16]string) []byte {
	b := []byte{'S', 1, 0, byte(len(rows)), 4, 0, 2, 0, 0, 0, 1, 0} // 4x2 on tty1, the cursor at 0,1
	for y, text := range rows {
		b = binary.LittleEndian.AppendUint16(b, y)
		for _, r := range fmt.Sprintf("%-4s", text) {
			b = binary.LittleEndian.AppendUint32(b, uint32(r)|0x07<<24)
		}
	}
	return b
}

// A graphical screen that reads the console, as that of the Debian installer, takes characters.
func TestChars(t *testing.T) {
	c := &console{scr: newScreen(4, 2)}
	c.scr.linux = &linuxState{}
	for graphics, want := range []linuxState{{}, {Graphics: true}, {Graphics: true, Chars: true}} {
		b := frame(nil)
		b[2] = byte(graphics)
		if err := c.readFrame(bytes.NewReader(b)); err != nil || c.scr.linux.Graphics != want.Graphics || c.scr.linux.Chars != want.Chars {
			t.Errorf("%d: %v %+v", graphics, err, c.scr.linux)
		}
	}
}

// The yellow of the console is gold in Quick install, and only there.
func TestGold(t *testing.T) {
	b := bytes.ReplaceAll(frame(map[uint16]string{0: "x"}), []byte{0, 0, 7}, []byte{0, 0, 6})
	for gold, want := range map[bool]string{true: "232;176;32", false: "170;85;0"} {
		c := &console{scr: newScreen(4, 2)}
		c.scr.linux = &linuxState{gold: gold}
		if err := c.readFrame(bytes.NewReader(b)); err != nil || c.scr.cells[0][0].fg != want {
			t.Errorf("gold %v: %v %q, want %s", gold, err, c.scr.cells[0][0].fg, want)
		}
	}
}

// unpackCpio reads an archive as the kernel does; links are how many names a file has.
func unpackCpio(b []byte) (files []cpioFile, links []int) {
	for len(b) > 0 {
		var h [13]int
		for i := range h {
			fmt.Sscanf(string(b[6+8*i:][:8]), "%x", &h[i])
		}
		body := (110 + h[11] + 3) &^ 3
		files, links = append(files, cpioFile{string(b[110 : 110+h[11]-1]), h[1], h[0], b[body : body+h[6]]}), append(links, h[4])
		b = b[(body+h[6]+3)&^3:]
	}
	return files, links
}

// TestScreenArchive: what the kernel makes a hard link of has the same number, a type that it does not open, and
// a first name that is not there.
func TestScreenArchive(t *testing.T) {
	b := screenArchive([]byte("12345"))
	if string(b[:6]) != "070701" || len(b)%4 != 0 {
		t.Errorf("%q, %d bytes", b[:6], len(b))
	}
	var got []string
	files, links := unpackCpio(b)
	for i, f := range files {
		got = append(got, fmt.Sprintf("%s %o %d %d %s", f.name, f.mode, f.inode, links[i], f.data))
	}
	if want := "pxechamp/init 10644 1 2 |pxechamp 120777 2 1 /|pxechamp-init 10644 1 2 |init 120777 3 1 x|init 100755 4 1 12345|TRAILER!!! 0 0 0 "; strings.Join(got, "|") != want {
		t.Errorf("got %q", got)
	}
}

func TestLentNet(t *testing.T) {
	for net, want := range map[string]string{
		"10.0.0.7/255.255.255.0/10.0.0.1/7200": " 52:54:00:99:00:01 10.0.0.7 0.0.0.0 7200",
		"10.0.0.7/255.255.255.0//":             " 52:54:00:99:00:01 10.0.0.7 0.0.0.0 3600",
		"10.0.0.7/255.255.255.248/10.0.0.1/60": " 52:54:00:99:00:01 10.0.0.7 10.0.0.1 60",
		"10.0.0.8/255.255.255.0/10.0.0.1/7200": "", // not the one that asks
		"10.0.0.7/x/10.0.0.1/7200":             "",
		"":                                     "",
	} {
		if got := lentNet(mac1, net, "10.0.0.99", "10.0.0.7"); got != want {
			t.Errorf("%s: %q, want %q", net, got, want)
		}
	}
}

func TestLinuxScreen(t *testing.T) {
	ts := withTool(t)
	c := ts.loggedIn(t)
	path, file := "/api/clients/"+mac1, "/client/watcher?mac="+mac1
	http.Get(ts.URL + "/client/next?platform=efi&mac=" + mac1)
	ts.want(t, http.DefaultClient, "GET", file, "", 404, "") // nobody wants it
	settings := func(on string) {
		t.Helper()
		ts.want(t, c, "PUT", "/api/settings", `{"update_time":"04:00","menu_timeout":5,"linux_screen":`+on+`}`, 204, "")
		ts.want(t, c, "GET", "/api/state", "", 200, `"linux_screen":`+on)
	}
	picked := "/client/picked?entry=tool&mac=" + mac1
	none := func(what string) {
		t.Helper()
		if got := ts.get(t, picked); strings.Contains(got, "watch") {
			t.Errorf("%s: %q", what, got)
		}
		ts.want(t, http.DefaultClient, "GET", file, "", 404, "")
	}
	none("an image that can not show it")
	tool := ts.app.upd.entry("tool")
	tool.Screen, tool.ScreenArgs, tool.ScreenNet = "yes", "fb=false", true

	// boot returns the token and the key of PXEChamp in the file for the machine
	boot := func() (string, ssh.PublicKey) {
		t.Helper()
		if got := ts.get(t, picked); got != "#!ipxe\nset watch 1\nset watchargs fb=false\n"+loading {
			t.Fatalf("picked: %q", got)
		}
		b := []byte(ts.get(t, file))
		ts.want(t, http.DefaultClient, "GET", file, "", 404, "") // once
		files, _ := unpackCpio(b)
		b = files[len(files)-2].data // before the end: our program
		f := strings.Fields(strings.TrimRight(string(b[len(b)-watcherConfig:]), "\x00"))
		var program, bear, key int
		fmt.Sscanf(f[4], "%d/%d/%d", &program, &bear, &key)
		if len(b) != program+bear+key+watcherConfig {
			t.Fatalf("config: %q, %d bytes", f, len(b))
		}
		own, _, _, _, err := ssh.ParseAuthorizedKey(b[program+bear:][:key])
		if err != nil {
			t.Fatal(err)
		}
		return f[3], own
	}
	awaits := func(want string) {
		t.Helper()
		ts.want(t, c, "GET", "/api/v1/machines", "", 200, want)
	}
	token, own := boot()
	awaits(`"seen":false,"here":false,"soon":true}`)
	ts.want(t, http.DefaultClient, "GET", "/client/linux?token="+token+"x", "", 403, "")
	ts.want(t, http.DefaultClient, "GET", "/client/linux", "", 403, "")
	cl, _ := ts.app.clients.whose(token)
	host := newHostKey(t)
	at := func(ip string) {
		ts.app.clients.mu.Lock()
		defer ts.app.clients.mu.Unlock()
		cl.IP, cl.addr = ip, ""
	}
	at("10.9.9.9")
	if ts.linux(t, token, own, host) != nil {
		t.Error("a first connection from another address")
	}
	at("127.0.0.1")
	conn := ts.linux(t, token, own, host)
	conn.Write(frame(map[uint16]string{0: "Grüß"}))

	ws, shows := ts.watch(t, c, path+"/screen")
	shows("Grüß")
	awaits(`"seen":true,"here":true,"soon":true}`)
	conn.Write(frame(map[uint16]string{1: "b"}))
	shows(`170mb"],"x":0,"y":1`)                                        // the cursor
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"screen":false`) // not in the menu
	b := make([]byte, 100)
	io.ReadFull(conn, b[:6]) // somebody looks
	for body, want := range map[string]string{`{"keys":"ü"}`: "ü", `{"tty":2}`: "\xff\x02"} {
		ts.want(t, c, "POST", path+"/keys", body, 204, "")
		if n, _ := conn.Read(b); string(b[:n]) != want {
			t.Errorf("%s: %q", body, b[:n])
		}
	}

	// anyone can say this MAC, or have heard the token, but not take the place of a Linux that is there
	forged := ts.remote(t, mac1)
	if _, err := forged.Read(b); err != io.EOF {
		t.Errorf("forged: %v", err)
	}
	if ts.linux(t, token, own, newHostKey(t)) != nil {
		t.Error("another host key")
	}
	conn.Write(frame(map[uint16]string{0: "stil"}))
	shows("stil")
	none("a start under the MAC of a Linux that is there")

	// a graphical screen: 2x1 pixels, both of one color
	conn.Write([]byte{'S', 1, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	shows(`"graphics":true`)
	conn.Write([]byte{'P', 0, 0, 1, 2, 0, 1, 0, 0, 0, 0, 0, 5, 0, 0, 0, 0xea, 255, 0, 0, 0x40, 'P', 0, 0, 0, 2, 0, 1, 0, 0, 0, 0, 0})
	shows("02000100" + "0000" + "01" + "eaff000040")
	other, later := ts.watch(t, c, path+"/screen")
	later("eaff000040") // somebody who comes later gets all of it
	messages.Send(ws, message{websocket.BinaryFrame, []byte("k\x1e\x00\x01\x00p\xff\xff\x02\x01")})
	if _, err := io.ReadFull(conn, b[:12]); err != nil || string(b[:12]) != "\xfek\x1e\x00\x01\x00\xfep\xff\xff\x02\x01" {
		t.Errorf("input: %q %v", b[:12], err)
	}
	conn.Write(append([]byte{'E', 0, 0, 0, 9, 0, 0, 0, 0, 0, 0, 0}, "too large"...))
	shows(`"problem":"too large"`)
	messages.Send(other, message{websocket.BinaryFrame, []byte("v\x00\x00\x00\x00")}) // not for a browser
	for other.SetDeadline(time.Now().Add(5 * time.Second)); ; {
		var m message
		if err := messages.Receive(other, &m); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
	}

	// after a restart of PXEChamp it comes back
	ts.app.clients.mu.Lock()
	err := ts.app.clients.flush(mac1)
	ts.app.clients.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	cs, err := newClients(ts.app.db, ts.app.clients.ev)
	if err != nil {
		t.Fatal(err)
	}
	if _, p := cs.whose(token); p.HostKey != ssh.FingerprintSHA256(host.PublicKey()) || p.Password == "" {
		t.Errorf("after a restart: %+v", p)
	}

	o := ts.app.consoles.get(mac1) // a machine that starts again is silent for longer than this
	o.mu.Lock()
	o.scr.linux.seen = time.Now().Add(-4 * time.Second)
	o.mu.Unlock()
	token2, own2 := boot()
	if string(own2.Marshal()) != string(own.Marshal()) {
		t.Error("PXEChamp has another key")
	}
	host = newHostKey(t)
	second := ts.linux(t, token2, own2, host) // the next boot ends the last one
	if _, err := conn.Read(b); err != io.EOF {
		t.Errorf("the old boot: %v", err)
	}
	second.Write(frame(map[uint16]string{0: "two"}))
	shows("two")
	ts.want(t, http.DefaultClient, "GET", "/client/linux?token="+token, "", 403, "")
	second.Write([]byte("no frame, but garbage"))
	shows("null")
	ts.want(t, c, "GET", path+"/shell", "", 404, "no Linux that shows its screen")
	if port := ts.app.serveSSH(); port != "" {
		t.Error("the port for logins is open, but there is nothing to log in to")
	}

	http.Get(ts.URL + "/client/next?platform=efi&mac=" + mac1) // back in the menu: nothing more to wait for
	if res, _ := c.Get(ts.URL + "/api/v1/machines"); res != nil {
		if b, _ := io.ReadAll(res.Body); strings.Contains(string(b), "awaits") {
			t.Errorf("in the menu: %s", b)
		}
	}

	settings("false")
	none("off for all")
}

// TestOldWish: a database from when the screen of Linux was a wish for one start.
func TestOldWish(t *testing.T) {
	file := filepath.Join(t.TempDir(), "db")
	db, err := openDB(file)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`ALTER TABLE clients ADD COLUMN watch TEXT NOT NULL DEFAULT ''`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO clients (mac, hostname, ip, arch, last_seen, next, watch, last_entry, last_at, last_result, last_reason, pass) VALUES (?, 'a', '', 'efi', ?, 'tool', 'look ssh', '', 0, '', '', '{"Token":"x","Type":true}')`, mac1, time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if db, err = openDB(file); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cs, err := newClients(db, nil)
	if err != nil || cs.byMAC[mac1] == nil || cs.byMAC[mac1].Next != "tool" || cs.byMAC[mac1].pass.Token != "x" {
		t.Fatalf("%v %+v", err, cs)
	}
	if err := cs.flush(); err != nil {
		t.Error(err)
	}
}

// TestUsual: how long an image needs from being loaded to its screen, for the bar on the page.
func TestUsual(t *testing.T) {
	ts := withTool(t)
	c, cs := ts.loggedIn(t), ts.app.clients
	ts.app.upd.entry("tool").Screen = "yes"
	const mac2 = "52:54:00:99:00:02"
	awaits := func(mac string) (a awaitJSON) {
		t.Helper()
		res, err := c.Get(ts.URL + "/api/v1/machines")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var list []clientJSON
		if err := json.NewDecoder(res.Body).Decode(&list); err != nil {
			t.Fatal(err)
		}
		for _, m := range list {
			if m.MAC == mac && m.Awaits != nil {
				a = *m.Awaits
			}
		}
		return a
	}
	// load starts the image, loaded ago, and gives its machine
	load := func(mac string, ago time.Duration) *client {
		t.Helper()
		http.Get(ts.URL + "/client/next?platform=efi&mac=" + mac)
		ts.get(t, "/client/picked?entry=tool&mac="+mac)
		if a := awaits(mac); a.Usual != 0 || a.Loaded != 0 {
			t.Errorf("still loading: %+v", a)
		}
		ts.get(t, "/client/watcher?mac="+mac)
		cs.mu.Lock()
		cl := cs.byMAC[mac]
		files := slices.Clone(cl.loading)
		cs.mu.Unlock()
		for _, f := range files {
			cs.served("127.0.0.1", f, 1, 1)
		}
		cs.mu.Lock()
		defer cs.mu.Unlock()
		cl.loadedAt = cl.loadedAt.Add(-ago)
		return cl
	}
	arrives := func(cl *client) {
		t.Helper()
		if err := cs.hostKey(cl, cl.pass.Token, "127.0.0.1", "key"); err != nil {
			t.Fatal(err)
		}
	}
	about := func(what string, got, want int64) {
		t.Helper()
		if got < want || got > want+2000 {
			t.Errorf("%s: %d ms, want about %d", what, got, want)
		}
	}

	cl := load(mac1, 8*time.Second)
	if a := awaits(mac1); a.Usual != 0 || a.Loaded != 0 {
		t.Errorf("nobody knows how long it takes: %+v", a)
	}
	arrives(cl)

	other := load(mac2, 3*time.Second)
	a := awaits(mac2)
	about("on another machine", a.Usual, 8000)
	about("since it was loaded", a.Loaded, 3000)
	arrives(other)
	if a := awaits(mac2); a.Usual != 0 { // no console in this test: as if its screen was lost
		t.Errorf("its screen is lost: %+v", a)
	}

	load(mac1, 0)
	about("its own time comes first", awaits(mac1).Usual, 8000)
	load(mac2, 0)
	about("the other one, too", awaits(mac2).Usual, 3000)
	http.Get(ts.URL + "/client/next?platform=efi&mac=" + mac2)
	if a := awaits(mac2); a.Usual != 0 {
		t.Errorf("in the menu again: %+v", a)
	}

	again, err := newClients(ts.app.db, cs.ev)
	if err != nil {
		t.Fatal(err)
	}
	again.byMAC[mac2].LastAt++ // both have booted within this second
	about("after a restart of PXEChamp", again.usual(&client{image: cl.image}), 3000)
}
