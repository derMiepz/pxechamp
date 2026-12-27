package server

import (
	"io"
	"net/http"
	"slices"
	"sync"
)

const maxServerLines = 500

// lastLines keeps the last lines of the log of the server for the web UI. slog writes one at a time.
type lastLines struct {
	mu    sync.Mutex
	lines []string
}

var serverLog lastLines

func (l *lastLines) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	line := string(b)
	if len(line) > 2000 {
		line = line[:2000] + "…\n"
	}
	l.lines = append(l.lines, line)
	if n := len(l.lines) - maxServerLines; n > 0 {
		l.lines = slices.Delete(l.lines, 0, n)
	}
	return len(b), nil
}

// handleServerLog gives the last lines since the start of the server, the oldest first.
func handleServerLog(w http.ResponseWriter, r *http.Request) {
	serverLog.mu.Lock()
	lines := slices.Clone(serverLog.lines)
	serverLog.mu.Unlock()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	for _, line := range lines {
		io.WriteString(w, line)
	}
}
