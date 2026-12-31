package server

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"
	"golang.org/x/net/websocket"
	"golang.org/x/sys/unix"
)

// The screen of the machines that run our iPXE (ipxe/src/net/tcp/remotecon.c): the boot script makes iPXE
// connect to /client/console, then what it prints comes in and the keys pressed in the web UI
// go out.

const maxConsoles = 64 // anyone in the LAN can connect

type console struct {
	conn    net.Conn
	client  *ssh.Client // of a Linux
	keys    io.Writer   // of a Linux, nil = conn
	mu      sync.Mutex
	scr     *screen
	version int           // counts the changes of the screen
	news    chan struct{} // closed when there is something new, see changed

	pic     *picture   // of a graphical Linux
	lookMu  sync.Mutex // for viewers, see look
	viewers int

	over atomic.Bool // an iPXE that has loaded all: the kernel it starts closes no connection
}

type consoles struct {
	mu    sync.Mutex
	byMAC map[string]*console
}

func (cs *consoles) get(mac string) *console {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return cs.byMAC[mac]
}

// menu: the machine is in its boot menu.
func (cs *consoles) menu(mac string) bool {
	c := cs.get(mac)
	return c != nil && c.scr.linux == nil && !c.over.Load()
}

// add makes c the console of mac. The one before it goes: a machine that was reset says no goodbye.
func (cs *consoles) add(mac string, c *console) bool {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	old := cs.byMAC[mac]
	if old == nil && len(cs.byMAC) >= maxConsoles {
		return false
	}
	if old.lives() && c.scr.linux == nil {
		return false // anyone can say a MAC, but only a watcher has the token
	}
	if old != nil {
		old.conn.Close()
	}
	cs.byMAC[mac] = c
	return true
}

func (cs *consoles) remove(mac string, c *console) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.byMAC[mac] == c {
		delete(cs.byMAC, mac)
	}
}

// lives: a Linux that shows its screen. A machine that starts again needs longer than this.
func (c *console) lives() bool {
	if c == nil || c.scr.linux == nil { // before the lock: an iPXE console holds it while it waits for clients.mu
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Since(c.scr.linux.seen) < 3*time.Second
}

// close ends the console of a machine that was reset: until it is back in the menu it has none.
func (cs *consoles) close(mac string) {
	if c := cs.get(mac); c != nil {
		c.conn.Close()
	}
}

func (c *console) press(keys string) error {
	c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	defer c.conn.SetWriteDeadline(time.Time{}) // SSH writes on its own later
	if c.keys != nil {
		_, err := io.WriteString(c.keys, keys)
		return err
	}
	_, err := io.WriteString(c.conn, keys)
	return err
}

// the answers of PXEChamp that begin or end the loading of an image (menu.go)
var startsImage = regexp.MustCompile(`/client/(next|picked|failed)\.\.\. ok$`)

// handleConsole takes over the connection of an iPXE until it ends. No login, as with the menu:
// a machine can only show its own screen, and gets the keys that somebody presses there.
func (app *webApp) handleConsole(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	mac := parseMAC(q.Get("mac"))
	cols, _ := strconv.Atoi(q.Get("cols"))
	rows, _ := strconv.Atoi(q.Get("rows"))
	if mac == "" || cols < 1 || cols > 300 || rows < 1 || rows > 150 {
		http.Error(w, "no mac, cols or rows", http.StatusBadRequest)
		return
	}
	conn, buf, err := http.NewResponseController(w).Hijack()
	if err != nil {
		slog.Error("console", "err", err)
		return
	}
	defer conn.Close()
	conn.SetDeadline(time.Time{})
	noticeEnd(conn)
	c := &console{conn: conn, scr: newScreen(cols, rows)}
	name, pixie := app.splashOn(mac, cols), false
	fetched := false // the last line says that a file has come
	c.scr.line = func(text string) {
		fetched = strings.HasSuffix(text, "... ok")
		switch { // it has fetched a picture (menu.go)
		case strings.HasSuffix(text, "/loading.png... ok"):
			pixie = true
		case strings.HasSuffix(text, "/splash.png... ok"):
			name, pixie = app.splashOn(mac, cols), false
		case textMode(cols) && startsImage.MatchString(text): // it fetches no picture then, but asks what to start
			pixie = app.clients.loads(mac)
		}
		if strings.Contains(text, "https://ipxe.org/") {
			app.clients.noteAt(mac, "iPXE", strings.TrimSpace(text))
		}
	}
	if !app.clients.known(mac) || !app.consoles.add(mac, c) {
		return
	}
	app.clients.tellNow(mac)
	// all is there and it says nothing more: it starts. What it writes after that brings its screen back
	quiet := func(version int) {
		if !app.clients.loaded(mac) {
			return
		}
		c.mu.Lock()
		ok := c.version == version
		if ok {
			c.over.Store(true)
			c.changed()
		}
		c.mu.Unlock()
		if ok {
			app.clients.tellNow(mac)
		}
	}
	timer := time.AfterFunc(time.Hour, func() {})
	defer func() { timer.Stop() }()
	b := make([]byte, 4096)
	for {
		n, err := buf.Read(b)
		timer.Stop()
		c.mu.Lock()
		c.scr.write(b[:n])
		if c.scr.picture = ""; name != "" {
			c.scr.picture = "/api/splash/" + name + map[bool]string{false: "?menu", true: "?loading"}[pixie]
		}
		c.version++
		version, back := c.version, c.over.Swap(false)
		if fetched && len(c.scr.text) == 0 {
			timer = time.AfterFunc(300*time.Millisecond, func() { quiet(version) })
		}
		c.changed()
		c.mu.Unlock()
		if back {
			app.clients.tellNow(mac)
		}
		if err != nil {
			break
		}
	}
	app.consoles.remove(mac, c)
	app.clients.tellNow(mac)
}

// noticeEnd ends the connection when the other side says nothing for 30 seconds: a machine that is turned off in its menu
// closes none, and that is quiet, too, while it waits. So the kernel asks every 5 seconds, and iPXE answers.
func noticeEnd(conn net.Conn) {
	c, ok := conn.(*net.TCPConn)
	if !ok {
		return
	}
	c.SetKeepAliveConfig(net.KeepAliveConfig{Enable: true, Idle: 10 * time.Second, Interval: 5 * time.Second, Count: 4})
	if raw, err := c.SyscallConn(); err == nil { // it also counts while keys are on the way, unlike giveUp not a minute
		raw.Control(func(fd uintptr) { unix.SetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_USER_TIMEOUT, 30_000) })
	}
}

// known adds the machine when it is new.
func (cs *clients) known(mac string) bool {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return cs.seen(mac, "") != nil
}

func (cs *clients) tellNow(mac string) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	cs.tell(mac)
}

func (cs *clients) noteAt(mac, source, text string) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if c := cs.byMAC[mac]; c != nil {
		cs.note(c, source, text, true)
	}
}

// changed wakes the browsers that look. The caller holds mu.
func (c *console) changed() {
	if c.news != nil {
		close(c.news)
		c.news = nil
	}
}

// handleScreen sends the screen of a machine over a WebSocket: as JSON all of it after each change, null while there
// is none, and the picture of a graphical one as binary messages (tiles.go). The browser answers "" when it has drawn
// one. So a slow one gets the newest state next, and nothing waits on the line. Its binary messages are mouse and keys.
func (app *webApp) handleScreen(w http.ResponseWriter, r *http.Request) {
	if !ownPage(w, r) {
		return
	}
	mac := parseMAC(r.PathValue("mac"))
	app.socket(w, r, func(ws *websocket.Conn) {
		drawn, gone := make(chan struct{}, 4), make(chan struct{})
		stop := make(chan struct{})
		defer close(stop)
		go func() {
			defer close(gone)
			for {
				var m message
				if messages.Receive(ws, &m) != nil {
					return
				}
				if m.kind != websocket.BinaryFrame {
					select {
					case drawn <- struct{}{}:
					case <-stop:
						return
					}
				} else if c := app.consoles.linux()[mac]; c != nil && c.input(m.data) != nil {
					return
				}
			}
		}()
		var last *console
		version, seen, room := -1, 0, 2 // room for messages on the way
		defer func() {
			if last != nil {
				last.look(-1)
			}
		}()
		send := func(kind byte, data []byte) bool {
			room--
			return messages.Send(ws, message{kind, data}) == nil
		}
		for {
			if room <= 0 {
				select {
				case <-gone:
					return
				case <-drawn:
					room++
				}
				continue
			}
			start := time.Now()
			c, state, now := app.consoles.get(mac), []byte("null"), 0
			var news chan struct{}
			if c != nil && c.over.Load() {
				c = nil
			}
			if c != nil {
				c.mu.Lock()
				if now = c.version; c != last || now != version {
					state, _ = json.Marshal(c.scr)
				}
				if c.news == nil {
					c.news = make(chan struct{})
				}
				news = c.news
				c.mu.Unlock()
			}
			if c != last {
				if last != nil {
					last.mu.Lock()
					end, _ := json.Marshal(last.scr)
					more := last.version != version // it ended right after its last words
					last.mu.Unlock()
					last.look(-1)
					if more && !send(websocket.TextFrame, end) {
						last = nil
						return
					}
				}
				if c != nil {
					c.look(1)
				}
				seen = 0
			}
			if c != last || now != version {
				last, version = c, now
				if !send(websocket.TextFrame, state) {
					return
				}
			}
			if c != nil {
				var pic []byte
				if pic, seen = c.picture(seen); pic != nil && !send(websocket.BinaryFrame, pic) {
					return
				}
			}
			took := time.Since(start)
			select {
			case <-gone:
				return
			case <-drawn:
				room++
			case <-news: // at most 50 a second and half a core
				time.Sleep(time.Until(start.Add(max(20*time.Millisecond, 2*took))))
			case <-time.After(100 * time.Millisecond): // another console
			}
		}
	})
}

// consoleOr404 returns the console of the machine of the path, or answers 404.
func (app *webApp) consoleOr404(w http.ResponseWriter, r *http.Request) *console {
	c := app.consoles.get(parseMAC(r.PathValue("mac")))
	if c == nil {
		problem(w, http.StatusNotFound, "the machine is not in the boot menu")
	}
	return c
}

// handleKeys presses keys at a machine, as a terminal sends them.
func (app *webApp) handleKeys(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Keys string
		TTY  int // the console of Linux to switch to
	}
	c := app.consoleOr404(w, r)
	if c == nil || !readJSON(w, r, &req) {
		return
	}
	if len(req.Keys) > 32 { // iPXE keeps no more
		problem(w, http.StatusBadRequest, "too many keys at once")
		return
	}
	if c.scr.linux != nil && req.TTY > 0 && req.TTY < 64 {
		req.Keys = "\xff" + string(rune(req.TTY))
	}
	if err := c.press(req.Keys); err != nil {
		problem(w, http.StatusBadGateway, "the machine does not answer")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleBootNow starts the next boot of a machine that waits in the menu: Esc makes the menu ask
// for it (menu.go). Again when that did not help: a page of its own may have taken the key.
func (app *webApp) handleBootNow(w http.ResponseWriter, r *http.Request) {
	if app.planNeedsLogin(w, r) {
		return
	}
	mac := parseMAC(r.PathValue("mac"))
	wish := func() bool {
		app.clients.mu.Lock()
		defer app.clients.mu.Unlock()
		c := app.clients.byMAC[mac]
		return c != nil && c.Next != ""
	}
	c := app.consoleOr404(w, r)
	if c == nil {
		return
	}
	if c.scr.linux != nil {
		problem(w, http.StatusConflict, "Linux runs there now, reload the page")
		return
	}
	if !wish() {
		problem(w, http.StatusConflict, "pick the next boot first")
		return
	}
	for range 3 {
		if c.press("\x1b") != nil {
			break
		}
		for range 20 {
			time.Sleep(100 * time.Millisecond)
			if !wish() {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
	}
	problem(w, http.StatusGatewayTimeout, "the machine does not react, so it stays the next boot")
}

// screen is what a machine shows: as much of a terminal as iPXE uses (its core/fbcon.c).
type screen struct {
	cols  int
	cells [][]cell
	x, y  int
	style style
	rest  []byte // the start of a sequence whose end has not come yet
	text  []byte // the line so far, see line
	cr    bool
	line  func(string) // gets each line that is printed, "" for a page: what stands there is no list of files any more
	linux *linuxState  // nil = iPXE

	picture string // the path of the one behind the text, "" = none
}

type style struct {
	fg, bg string // R;G;B, "" = default
	bold   bool
}

type cell struct {
	r rune // 0 = nothing
	style
}

func newScreen(cols, rows int) *screen {
	s := &screen{cols: cols, cells: make([][]cell, rows), line: func(string) {}}
	s.clear()
	return s
}

func (s *screen) clear() {
	for y := range s.cells {
		s.cells[y] = make([]cell, s.cols)
	}
	s.x, s.y = 0, 0
}

var csi = regexp.MustCompile(`^\x1b\[([0-9;?]*)([@-~])`)

func (s *screen) write(b []byte) {
	b = append(s.rest, b...)
	s.rest = nil
	for len(b) > 0 {
		if b[0] == 0x1b {
			m := csi.FindSubmatch(b)
			switch {
			case m != nil:
				s.escape(string(m[1]), m[2][0])
				b = b[len(m[0]):]
			case len(b) > 1 && b[1] != '[' || len(b) > 64: // iPXE has such a slip, "\0330m"
				b = b[1:]
			default:
				s.rest = append(s.rest, b...)
				return
			}
			continue
		}
		if !utf8.FullRune(b) {
			s.rest = append(s.rest, b...)
			return
		}
		r, n := utf8.DecodeRune(b)
		s.put(r)
		b = b[n:]
	}
}

func (s *screen) put(r rune) {
	switch {
	case r == '\r':
		s.x, s.cr = 0, true
		return
	case r == '\n':
		s.line(string(s.text))
		s.text, s.cr = nil, false
		s.down()
		return
	case r == '\b':
		s.x = max(s.x-1, 0)
		s.text = s.text[:max(len(s.text)-1, 0)]
		return
	case r < ' ':
		return
	}
	if s.cr {
		s.text, s.cr = nil, false
	}
	if len(s.text) < 1000 {
		s.text = utf8.AppendRune(s.text, r)
	}
	s.cells[s.y][s.x] = cell{r, s.style}
	if s.x++; s.x == s.cols {
		s.x = 0
		s.down()
	}
}

func (s *screen) down() {
	if s.y++; s.y == len(s.cells) {
		s.y--
		s.cells = append(s.cells[1:], make([]cell, s.cols))
	}
}

func (s *screen) escape(params string, end byte) {
	var p []int
	for _, f := range strings.Split(params, ";") {
		n, _ := strconv.Atoi(f)
		p = append(p, n)
	}
	switch end {
	case 'J': // iPXE only clears all
		s.clear()
		s.text = nil
		s.line("") // a page begins
	case 'H':
		s.y, s.x = min(max(p[0], 1), len(s.cells))-1, 0
		if len(p) > 1 {
			s.x = min(max(p[1], 1), s.cols) - 1
		}
		s.text = nil
		s.line("")
	case 'm':
		s.color(p)
	}
}

// ansiColors are those of iPXE.
var ansiColors = [8]string{"0;0;0", "170;0;0", "0;170;0", "170;85;0", "0;0;170", "170;0;170", "0;170;170", "170;170;170"}

func (s *screen) color(p []int) {
	for i := 0; i < len(p); i++ {
		n := p[i]
		to := &s.style.fg
		if n >= 40 {
			to = &s.style.bg
		}
		switch {
		case n == 0:
			s.style = style{}
		case n == 1:
			s.style.bold = true
		case n == 22:
			s.style.bold = false
		case n < 30 || n > 49:
		case n == 39: // ends bold, too
			s.style.fg, s.style.bold = "", false
		case n%10 < 8:
			*to = ansiColors[n%10]
		case n%10 == 8 && i+4 < len(p) && p[i+1] == 2:
			*to = fmt.Sprintf("%d;%d;%d", p[i+2]&0xff, p[i+3]&0xff, p[i+4]&0xff)
			i += 4
		default:
			*to = ""
		}
	}
}

// MarshalJSON writes each row as text with the colors of a terminal, without its empty rest. So late viewers
// get all of the screen, and the page can show it as plain text, too.
func (s *screen) MarshalJSON() ([]byte, error) {
	rows := make([]string, len(s.cells))
	for y, row := range s.cells {
		if s.picture != "" && textMode(s.cols) {
			row = onPicture(row)
		}
		end := len(row)
		for end > 0 && row[end-1].bg == "" && (row[end-1].r == 0 || row[end-1].r == ' ') {
			end--
		}
		var b strings.Builder
		last := style{}
		for _, c := range row[:end] {
			if c.style != last {
				last = c.style
				b.WriteString(last.sequence())
			}
			if unicode.IsControl(c.r) { // 0, or the machine wants to write sequences of its own
				c.r = ' '
			}
			b.WriteRune(c.r)
		}
		rows[y] = b.String()
	}
	return json.Marshal(struct {
		Cols  int         `json:"cols"`
		Rows  []string    `json:"rows"`
		X     int         `json:"x"`
		Y     int         `json:"y"`
		Linux *linuxState `json:"linux,omitempty"`

		Picture string `json:"picture,omitempty"`
	}{s.cols, rows, s.x, s.y, s.linux, s.picture})
}

// onPicture gives a row of the text mode the colours of the menu on a picture: no blue ground, the marked line in gold.
func onPicture(row []cell) []cell {
	row = slices.Clone(row)
	for i := range row {
		switch c := &row[i]; c.bg {
		case ansiColors[4]:
			c.bg = ""
		case ansiColors[3]:
			c.style = style{fg: "26;20;8", bg: "232;176;32"}
		}
	}
	return row
}

func (t style) sequence() string {
	b := "\x1b[0"
	if t.bold {
		b += ";1"
		if t.fg == "" || t.fg == ansiColors[7] {
			t.fg = "255;255;255"
		}
	}
	if t.fg != "" {
		b += ";38;2;" + t.fg
	}
	if t.bg != "" {
		b += ";48;2;" + t.bg
	}
	return b + "m"
}
