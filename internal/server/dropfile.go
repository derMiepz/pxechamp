package server

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/websocket"
)

// A file dropped on the screen of a machine goes to the Linux there (file in watcher.c), through the SSH
// connection of its screen. No shell sees its name.

// fileState is what the page gets on the way: how much the machine has, and one of the others at the end.
type fileState struct {
	Done  int64  `json:"done"`
	Free  *int64 `json:"free,omitempty"` // too big, only so much fits
	Error string `json:"error,omitempty"`
	Path  string `json:"path,omitempty"` // where it is
}

// fileName makes a name that is one on every Linux, and none that a command takes for an option.
func fileName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '/' || unicode.IsControl(r) {
			return '_'
		}
		return r
	}, strings.ToValidUTF8(s, "_"))
	if s == "" || s == "." || s == ".." {
		return "file"
	}
	if s[0] == '-' {
		s = "_" + s[1:]
	}
	if ext := path.Ext(s); len(s) > 200 { // of 255, some are for a number
		if len(ext) > 20 {
			ext = ""
		}
		n := 200 - len(ext)
		for !utf8.RuneStart(s[n]) {
			n--
		}
		s = s[:n] + ext
	}
	return s
}

// sendFile copies what next gives, size bytes in all, and tells how much went.
func (c *console) sendFile(name string, size int64, next func() ([]byte, error), tell func(fileState) error) error {
	s, err := c.client.NewSession()
	if err != nil {
		return err
	}
	defer s.Close()
	in, _ := s.StdinPipe()
	out, _ := s.StdoutPipe()
	lines := bufio.NewReaderSize(io.LimitReader(out, 8<<10), 8<<10)
	answer := func() (string, string) {
		defer time.AfterFunc(20*time.Second, func() { s.Close() }).Stop()
		line, _ := lines.ReadString('\n')
		word, rest, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		return word, strings.ToValidUTF8(rest, "?")
	}
	if err := s.Start("file"); err != nil {
		return err
	}
	if word, _ := answer(); word != "file" { // from before an update of PXEChamp: a shell, which would run what is in the file
		return errors.New("the program there is an older one")
	}
	head := append(binary.LittleEndian.AppendUint64(nil, uint64(size)), byte(len(name)))
	if _, err := in.Write(append(head, name...)); err != nil {
		return err
	}
	word, rest := answer()
	if word == "full" {
		free, _ := strconv.ParseInt(rest, 10, 64)
		return tell(fileState{Free: &free})
	}
	if word == "go" {
		if err := tell(fileState{}); err != nil {
			return err
		}
		for done := int64(0); done < size; {
			b, err := next()
			if err != nil {
				return err
			}
			if done += int64(len(b)); len(b) == 0 || done > size {
				return errors.New("not the size it had")
			}
			if _, err := in.Write(b); err != nil {
				break // it has said why
			}
			if err := tell(fileState{Done: done}); err != nil {
				return err
			}
		}
		word, rest = answer()
	}
	switch word {
	case "done":
		return tell(fileState{Done: size, Path: rest})
	case "error":
		return tell(fileState{Error: rest})
	}
	return errors.New("no answer")
}

// handleFile takes a file over a WebSocket: as many bytes as the page has said come in binary messages. So the
// page hears that it does not fit before it sends it, and no proxy has a limit for it.
func (app *webApp) handleFile(w http.ResponseWriter, r *http.Request) {
	if !ownPage(w, r) {
		return
	}
	mac, name := parseMAC(r.PathValue("mac")), fileName(r.URL.Query().Get("name"))
	size, err := strconv.ParseInt(r.URL.Query().Get("size"), 10, 64)
	if err != nil || size < 0 {
		problem(w, http.StatusBadRequest, "no size")
		return
	}
	c := app.consoles.linux()[mac]
	if c == nil || !c.scr.linux.Files {
		problem(w, http.StatusNotFound, "there is no Linux that takes a file")
		return
	}
	if i := app.installs.now(mac); i != nil && slices.Contains([]string{"started", "loading", "writing"}, i.State) {
		problem(w, http.StatusConflict, "Quick install is writing to the disk there") // it needs the memory
		return
	}
	app.socket(w, r, func(ws *websocket.Conn) {
		next := func() ([]byte, error) {
			var m message
			err := messages.Receive(ws, &m)
			return m.data, err
		}
		err := c.sendFile(name, size, next, func(f fileState) error {
			if f.Path != "" {
				slog.Info("file copied", "mac", mac, "path", f.Path, "size", size, "ip", remoteIP(r))
				app.clients.logLinux(mac, "File from the web UI: "+f.Path)
			}
			b, _ := json.Marshal(f)
			return messages.Send(ws, message{websocket.TextFrame, b})
		})
		if err != nil {
			slog.Error("file", "mac", mac, "name", name, "err", err)
		}
	})
}
