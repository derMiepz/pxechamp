package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	reportWaits   = 24 * time.Hour
	scriptsResult = "scripts" // of the log that has their output
)

// scriptReport is how the post-install scripts of a new system went. It tells once (install.sh), when cloud-init is
// through. The output of the scripts can have secrets in it: it is a log, for the web UI only.
type scriptReport struct {
	At        int64
	Failed    []string `json:",omitempty"`
	Restarted bool     `json:",omitempty"` // while they ran, so nobody knows the end
}

var (
	runParts   = regexp.MustCompile(`Runparts: \d+ failures \(([^)]*)\)`)
	partNumber = regexp.MustCompile(`^part-(\d+)$`)
	escapes    = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
)

// failedScripts reads the result.json of cloud-init: the names of the scripts that failed, and all errors.
func failedScripts(result string, names []string) (failed, errs []string) {
	var r struct{ V1 struct{ Errors []string } }
	json.Unmarshal([]byte(result), &r)
	for _, e := range r.V1.Errors {
		m := runParts.FindStringSubmatch(e)
		if m == nil {
			failed = append(failed, map[bool]string{true: "packages", false: "cloud-init"}[strings.HasPrefix(e, "('package")])
			continue
		}
		for _, part := range strings.Split(m[1], ",") {
			if n := partNumber.FindStringSubmatch(part); n != nil { // the first one is part-001
				if i, _ := strconv.Atoi(n[1]); i > 0 && i <= len(names) {
					part = names[i-1]
				}
			}
			failed = append(failed, plainText(part, 64))
		}
	}
	return slices.Compact(failed), r.V1.Errors
}

type scriptsJSON struct {
	State  string   `json:"state"`  // waiting, ok, failed, restarted (while they ran), silent (no report came)
	Failed []string `json:"failed"` // their names
}

func (i *installedOS) scripts() *scriptsJSON {
	s := &scriptsJSON{"ok", []string{}}
	switch r := i.Report; {
	case len(i.Scripts) == 0:
		return nil
	case r == nil && time.Since(time.Unix(i.At, 0)) < reportWaits:
		s.State = "waiting"
	case r == nil:
		s.State = "silent"
	case len(r.Failed) > 0:
		s.State, s.Failed = "failed", r.Failed
	case r.Restarted:
		s.State = "restarted"
	}
	return s
}

// handleReport takes the report of a new system, once: the token is that of its installer.
func (app *webApp) handleReport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10) // 32 KB of output, each sign can take three
	token := r.PostFormValue("token")
	cs, now := app.clients, time.Now()
	cs.mu.Lock()
	defer cs.mu.Unlock()
	var c *client
	for _, o := range cs.byMAC {
		if i := o.Installed; token != "" && i != nil && i.Token == sha(token) && now.Sub(time.Unix(i.At, 0)) < reportWaits {
			c = o
		}
	}
	if c == nil {
		http.Error(w, "nobody waits for this report", http.StatusForbidden)
		return
	}
	i := *c.Installed
	failed, errs := failedScripts(r.PostFormValue("result"), i.Scripts)
	i.Token, i.Report = "", &scriptReport{At: now.Unix(), Failed: failed, Restarted: r.PostFormValue("state") == "restarted"}
	c.Installed = &i
	if len(failed) > 0 || i.Report.Restarted {
		var lines []logLine
		for _, e := range errs {
			lines = append(lines, logLine{At: now, Source: "ERROR", Text: plainText(e, 500), Bad: true})
		}
		for line := range strings.Lines(escapes.ReplaceAllString(r.PostFormValue("output"), "")) {
			line = strings.TrimRight(line, "\r\n")
			line = line[strings.LastIndex(line, "\r")+1:] // a bar that is drawn again and again
			if line = plainText(line, 500); line != "" {
				lines = append(lines, logLine{At: now, Source: "OUTPUT", Text: line})
			}
		}
		b, _ := json.Marshal(lines)
		cs.logs = append(cs.logs, startLog{c.MAC, now.UnixMilli(), now.Unix(), "First start of " + i.System, scriptsResult, "", b})
	}
	err := cs.flush(c.MAC)
	if err == nil {
		err = cs.writeLogs()
	}
	if err != nil {
		slog.Error("post-install scripts", "mac", c.MAC, "err", err)
	}
	slog.Info("post-install scripts", "mac", c.MAC, "failed", len(failed), "restarted", i.Report.Restarted)
	cs.tell(c.MAC)
	w.WriteHeader(http.StatusNoContent)
}
