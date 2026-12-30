package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"
	"golang.org/x/net/websocket"
)

// remote connects as the console of our iPXE does.
func (ts *testApp) remote(t *testing.T, mac string) net.Conn {
	t.Helper()
	return ts.remoteSize(t, mac, 20, 4)
}

func (ts *testApp) remoteSize(t *testing.T, mac string, cols, rows int) net.Conn {
	t.Helper()
	conn, err := net.Dial("tcp", strings.TrimPrefix(ts.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	fmt.Fprintf(conn, "GET /client/console?mac=%s&cols=%d&rows=%d HTTP/1.1\r\nHost: pxechamp\r\nConnection: Upgrade\r\nUpgrade: ipxe-console\r\n\r\n", mac, cols, rows)
	return conn
}

// watch opens the screen of a machine as its page does. shows reads on until something has want in it: the text, or
// the bytes of a picture as hex.
func (ts *testApp) watch(t *testing.T, c *http.Client, path string) (ws *websocket.Conn, shows func(want string)) {
	t.Helper()
	cfg, _ := websocket.NewConfig(strings.Replace(ts.URL, "http", "ws", 1)+path, ts.URL)
	at, _ := url.Parse(ts.URL)
	for _, k := range c.Jar.Cookies(at) {
		cfg.Header.Add("Cookie", k.String())
	}
	ws, err := websocket.DialConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.Close() })
	return ws, func(want string) {
		t.Helper()
		ws.SetDeadline(time.Now().Add(5 * time.Second))
		for {
			var m message
			if err := messages.Receive(ws, &m); err != nil {
				t.Fatalf("the screen never shows %s: %v", want, err)
			}
			messages.Send(ws, message{websocket.TextFrame, nil})
			if got := string(m.data); m.kind == websocket.TextFrame && strings.Contains(got, want) || m.kind == websocket.BinaryFrame && strings.Contains(fmt.Sprintf("%x", got), want) {
				return
			}
		}
	}
}

func TestConsole(t *testing.T) {
	ts := withTool(t)
	c := ts.loggedIn(t)
	path, inner := "/api/v1/machines/"+mac1, "/api/clients/"+mac1
	ts.want(t, http.DefaultClient, "POST", inner+"/keys", `{"keys":"x"}`, 401, "")
	ts.want(t, http.DefaultClient, "GET", inner+"/screen", "", 401, "")
	req, _ := http.NewRequest("GET", ts.URL+inner+"/screen", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	if res, err := c.Do(req); err != nil || res.StatusCode != 403 {
		t.Errorf("another page: %v %v", res, err)
	}
	ts.want(t, c, "POST", inner+"/keys", `{"keys":"x"}`, 404, "not in the boot menu")
	ts.want(t, http.DefaultClient, "GET", "/client/console?mac="+mac1, "", 400, "")

	_, shows := ts.watch(t, c, inner+"/screen")
	shows("null")
	old := ts.remote(t, mac1)
	io.WriteString(old, "one\n")
	shows("one")
	conn := ts.remote(t, mac1) // the machine was reset
	if _, err := old.Read(make([]byte, 1)); err != io.EOF {
		t.Errorf("the old connection: %v", err)
	}
	io.WriteString(conn, "\x1b[2J\x1b[2;3Htwo\r\nNo such file (https://ipxe.org/2d0c)\n")
	shows("two")
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"screen":true`)
	ts.want(t, c, "GET", path+"/log", "", 200, "No such file")
	ts.want(t, c, "POST", inner+"/keys", `{"keys":"ab"}`, 204, "")
	b := make([]byte, 100)
	if n, _ := conn.Read(b); string(b[:n]) != "ab" {
		t.Errorf("keys: %q", b[:n])
	}
	ts.want(t, c, "POST", inner+"/keys", `{"keys":"`+strings.Repeat("x", 33)+`"}`, 400, "too many")

	ts.want(t, c, "POST", path+"/now", "", 409, "pick the next boot first")
	ts.want(t, c, "PUT", path, `{"next":"tool"}`, 204, "")
	go func() {
		conn.Read(b[:1])
		http.Get(ts.URL + "/client/next?mac=" + mac1 + "&platform=efi&now=1")
	}()
	ts.want(t, c, "POST", path+"/now", "", 204, "")
	ts.want(t, c, "GET", path+"/log", "", 200, "No such file") // still the log of this boot
	hw, _ := net.ParseMAC(mac1)
	discover, _ := dhcpv4.NewDiscovery(hw)
	ts.app.clients.sawDHCP(discover, "snponly.efi") // it was reset: the firmware asks
	shows("null")
	conn = ts.remote(t, mac1)
	shows(`"rows"`)
	io.WriteString(conn, "the last words")
	conn.Close()
	shows("the last words")
	shows("null")
}

// TestSlowBrowser: one that does not draw gets two messages and then the newest, not all in between.
func TestSlowBrowser(t *testing.T) {
	ts := withTool(t)
	c := ts.loggedIn(t)
	conn := ts.remote(t, mac1)
	ws, _ := ts.watch(t, c, "/api/clients/"+mac1+"/screen")
	next := func() string {
		t.Helper()
		var m message
		ws.SetDeadline(time.Now().Add(5 * time.Second))
		if err := messages.Receive(ws, &m); err != nil {
			t.Fatal(err)
		}
		return string(m.data)
	}
	for i := range 20 {
		fmt.Fprintf(conn, "\rnumber %d.", i)
		time.Sleep(30 * time.Millisecond)
	}
	next()
	if got := next(); strings.Contains(got, "number 19.") {
		t.Fatalf("it waits for nobody: %s", got)
	}
	messages.Send(ws, message{websocket.TextFrame, nil})
	if got := next(); !strings.Contains(got, "number 19.") {
		t.Errorf("not the newest: %s", got)
	}
}

type deadlineConn struct {
	net.Conn
	until time.Time
}

func (c *deadlineConn) SetWriteDeadline(t time.Time) error { c.until = t; return nil }
func (c *deadlineConn) Write(b []byte) (int, error) {
	if c.until.IsZero() {
		return 0, errors.New("no deadline")
	}
	return len(b), nil
}

func TestPressDeadline(t *testing.T) {
	conn := &deadlineConn{}
	for _, c := range []*console{{conn: conn}, {conn: conn, keys: conn}} { // iPXE, Linux
		if err := c.press("x"); err != nil || !conn.until.IsZero() {
			t.Errorf("%v, the deadline that stays: %s", err, conn.until)
		}
	}
}

func TestScreen(t *testing.T) {
	for in, want := range map[string]string{
		"a\r\nb":                               "a|b|",
		"abcdef":                               "abcde|f|",
		"1\r\n2\r\n3\r\n4":                     "2|3|4",
		"x\x1b[2J\x1b[3;2Hü\b.":                "|| .",
		"\x1b[1m\x1b[36ma\x1b[0;22m\x1b[49mb":  "\x1b[0;1;38;2;0;170;170ma\x1b[0mb||",
		"\x1b[1ma\x1b[37mb":                    "\x1b[0;1;38;2;255;255;255ma\x1b[0;1;38;2;255;255;255mb||",
		"\x1b[38;2;1;2;255ma\x1b[39m\x1b[41m ": "\x1b[0;38;2;1;2;255ma\x1b[0;48;2;170;0;0m ||",
		"\x1b[0;1m\x1b[39m\x1b[38;2;26;20;8m\x1b[49m\x1b[48;2;232;176;32ma": "\x1b[0;38;2;26;20;8;48;2;232;176;32ma||", // the bar of the menu
		"\x1b[99;99Hz\x1b[?25l": "|    z|",
		"\xc2\x9b2Ja\x7f":       " 2Ja ||", // no sequence that the page would follow
	} {
		s := newScreen(5, 3)
		for i := range len(in) { // whatever the packets are
			s.write([]byte{in[i]})
		}
		var got struct {
			Cols, X, Y int
			Rows       []string
		}
		b, _ := json.Marshal(s)
		if json.Unmarshal(b, &got); strings.Join(got.Rows, "|") != want || got.Cols != 5 || got.X != s.x || got.Y != s.y {
			t.Errorf("%q: %+q", in, got.Rows)
		}
	}
}

func FuzzScreen(f *testing.F) {
	f.Add([]byte("\x1b[2;3Ha\x1b[38;2;1mb\n\b"))
	f.Fuzz(func(t *testing.T, b []byte) {
		s := newScreen(5, 3)
		s.write(b)
		json.Marshal(s)
	})
}

// The kernel that an iPXE starts does not close its connection: its screen is over when all is loaded and it says
// nothing more, and back when it goes on.
func TestLoadedAll(t *testing.T) {
	ts := withTool(t)
	c := ts.loggedIn(t)
	ts.next(t, mac1, "efi")
	conn := ts.remote(t, mac1)
	_, shows := ts.watch(t, c, "/api/clients/"+mac1+"/screen")
	ts.pick(t, "tool")
	set := func(result string, p *pass) {
		ts.app.clients.mu.Lock()
		defer ts.app.clients.mu.Unlock()
		ts.app.clients.byMAC[mac1].LastResult, ts.app.clients.byMAC[mac1].pass = result, p
	}
	says := func(text string, menu bool) {
		t.Helper()
		io.WriteString(conn, text)
		time.Sleep(500 * time.Millisecond)
		if got := ts.app.consoles.menu(mac1); got != menu {
			t.Errorf("after %q it shows its screen: %v, want %v", text, got, menu)
		}
	}
	says("k... ok\r\n", true) // there is more to come
	set("loaded", &pass{})
	says("i... ok\r\n", true) // the watcher
	set("loaded", &pass{Sent: true})
	says("w... 42%", true)
	says("\rw... ok\r\n", false)
	shows("null")
	if _, body := ts.call(t, c, "GET", "/api/v1/machines", ""); !strings.Contains(body, `"screen":false`) || !strings.Contains(body, `"here":false`) {
		t.Errorf("no Linux is there yet: %s", body)
	}
	says("no kernel\r\n", true)
	shows("no kernel")
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, "\"screen\":true")
	set("loaded", nil) // an image that shows no screen
	says("x... ok\r\n", false)
}

// TestMenuAfterLoaded: a menu after a boot that has loaded all is a menu, however long it says nothing.
func TestMenuAfterLoaded(t *testing.T) {
	ts := withTool(t)
	c := ts.loggedIn(t)
	ts.next(t, mac1, "efi")
	ts.pick(t, "tool")
	for _, f := range []string{"boot/vmlinuz", "boot/initrd.img"} {
		ts.want(t, http.DefaultClient, "GET", "/files/tool/"+f, "", 200, "")
	}
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"result":"loaded"`)

	ts.next(t, mac1, "efi") // it was reset
	conn := ts.remote(t, mac1)
	for start := time.Now(); !ts.app.consoles.menu(mac1); time.Sleep(10 * time.Millisecond) { // a busy computer takes its time
		if time.Since(start) > 5*time.Second {
			t.Fatal("no menu")
		}
	}
	stays := func(text string) {
		t.Helper()
		io.WriteString(conn, text)
		for range 8 {
			time.Sleep(50 * time.Millisecond)
			if !ts.app.consoles.menu(mac1) {
				t.Errorf("after %q the menu is gone", text)
				return
			}
		}
	}
	stays("http://10.0.0.1/client/next... ok\r\n")
	stays("\x1b[2J\x1b[1;1HPXEChamp\x1b[2;1HTool")
	stays("\x1b[2;8H(578)\x1b[2;1H") // the countdown
	stays("\x1b[2;8H     \x1b[2;1H") // a key ends it

	ts.pick(t, "tool") // the next image: the old one was loaded, this one is not
	stays("k... ok\r\n")
	for _, f := range []string{"boot/vmlinuz", "boot/initrd.img"} {
		ts.want(t, http.DefaultClient, "GET", "/files/tool/"+f, "", 200, "")
	}
	stays("i... ok\r\n\x1b[2J\x1b[1;1Han error page")
}
