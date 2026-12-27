package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"
)

const (
	maxLogBytes = 20 << 20 // of all logs, however long they are kept
	maxStarts   = 100      // that the page of a machine lists

	localDisk = "Boot from local disk" // entries/local
)

// startLog is a row of the table logs: one start of a machine.
type startLog struct {
	mac                   string
	at                    int64 // of its first line, in ms: its key, with the MAC
	started               int64 // when the image was picked, 0 = none was
	label, result, reason string
	lines                 []byte // JSON of []logLine, nil = not worth keeping
}

// keepLog puts what is new in the log of c on the list for writeLogs. The caller holds mu.
func (cs *clients) keepLog(c *client) {
	if !c.unsaved || len(c.log) == 0 {
		return
	}
	c.unsaved = false
	if c.logAt == 0 {
		c.logAt = c.log[0].At.UnixMilli()
	}
	s := startLog{mac: c.MAC, at: c.logAt}
	if c.started {
		s.started, s.label, s.result, s.reason = c.LastAt, c.LastEntry, c.LastResult, c.LastReason
	}
	if s.label != localDisk || slices.ContainsFunc(c.log, func(l *logLine) bool { return l.Bad }) {
		s.lines, _ = json.Marshal(c.log)
	}
	cs.logs = append(cs.logs, s)
}

// endLog keeps the log of c and begins an empty one. The caller holds mu.
func (cs *clients) endLog(c *client) {
	cs.keepLog(c)
	c.log, c.logAt, c.unsaved, c.started = nil, 0, false, false
}

// saveLogs writes the logs that are over, or quiet for a minute: to spare an SD card, not while they grow. all: every one.
func (cs *clients) saveLogs(all bool) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	for _, c := range cs.byMAC {
		if all || time.Since(c.logged) > bootPause {
			cs.keepLog(c)
		}
	}
	if len(cs.logs) == 0 && time.Since(cs.pruned) < time.Hour {
		return
	}
	if err := cs.writeLogs(); err != nil {
		slog.Error("logs", "err", err)
	}
}

// writeLogs writes the list, and deletes what is too old or too much. The caller holds mu.
func (cs *clients) writeLogs() error {
	tx, err := cs.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, s := range cs.logs {
		if cs.byMAC[s.mac] == nil {
			continue
		}
		if s.lines == nil {
			_, err = tx.Exec(`DELETE FROM logs WHERE mac = ? AND at = ?`, s.mac, s.at)
		} else {
			_, err = tx.Exec(`INSERT OR REPLACE INTO logs (mac, at, started, label, result, reason, lines) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				s.mac, s.at, s.started, s.label, s.result, s.reason, s.lines)
		}
		if err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	cs.logs = nil
	return cs.pruneLogs(maxLogBytes)
}

// pruneLogs deletes the logs that are older than the setting, and above most bytes the oldest ones of the machine
// that has the most: one that restarts all the time does not push out the others.
func (cs *clients) pruneLogs(most int64) error {
	cs.pruned = time.Now()
	if days, _ := strconv.Atoi(settingOr(cs.db, "keep_logs", "30")); days > 0 {
		if _, err := cs.db.Exec(`DELETE FROM logs WHERE at < ?`, time.Now().AddDate(0, 0, -days).UnixMilli()); err != nil {
			return err
		}
	}
	for {
		if size, err := cs.logSize(); err != nil || size <= most {
			return err
		}
		if _, err := cs.db.Exec(`DELETE FROM logs WHERE rowid IN (SELECT rowid FROM logs WHERE mac =
			(SELECT mac FROM logs GROUP BY mac ORDER BY SUM(LENGTH(lines)) DESC LIMIT 1) ORDER BY at LIMIT 10)`); err != nil {
			return err
		}
	}
}

func (cs *clients) logSize() (size int64, err error) {
	err = cs.db.QueryRow(`SELECT COALESCE(SUM(LENGTH(lines)), 0) FROM logs`).Scan(&size)
	return size, err
}

// moveLogs gives the logs of a machine to another MAC, "" = deletes them; not the one of the start with the key but.
func (cs *clients) moveLogs(from, to string, but int64) {
	err := cs.writeLogs()
	if err == nil && to != "" {
		_, err = cs.db.Exec(`UPDATE OR REPLACE logs SET mac = ? WHERE mac = ? AND at <> ?`, to, from, but)
	} else if err == nil {
		_, err = cs.db.Exec(`DELETE FROM logs WHERE mac = ? AND at <> ?`, from, but)
	}
	if err != nil {
		slog.Error("logs", "mac", from, "err", err)
	}
}

// loadLogs brings back the log of the last boot of each machine.
func (cs *clients) loadLogs() error {
	rows, err := cs.db.Query(`SELECT l.mac, l.at, l.lines FROM logs l JOIN clients c ON c.mac = l.mac AND c.last_at = l.started WHERE l.started > 0 ORDER BY l.at`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var mac string
		var at int64
		var lines []byte
		if err := rows.Scan(&mac, &at, &lines); err != nil {
			return err
		}
		c := cs.byMAC[mac]
		c.log, c.logAt, c.started, c.inMenu = nil, at, true, true // in the menu, so that the next one begins another log
		json.Unmarshal(lines, &c.log)
	}
	return rows.Err()
}

type bootJSON struct {
	lastJSON
	Log int64 `json:"log,omitempty"` // its key, 0 = there is none
}

// boots lists the starts of c before the last one, the newest first: all that have a log, and those of the history.
func (cs *clients) boots(c *client) ([]bootJSON, error) {
	list, logged := []bootJSON{}, map[int64]bool{}
	rows, err := cs.db.Query(`SELECT at, started, label, result, reason FROM logs WHERE mac = ? AND at <> ? ORDER BY at DESC LIMIT ?`, c.MAC, c.logAt, maxStarts)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var b bootJSON
		var started int64
		if err := rows.Scan(&b.Log, &started, &b.Label, &b.Result, &b.Reason); err != nil {
			return nil, err
		}
		logged[started] = true
		if started == 0 {
			started = b.Log / 1000
		}
		b.At = unixTime(started)
		list = append(list, b)
	}
	for _, b := range c.Boots {
		if !logged[b.At] {
			list = append(list, bootJSON{lastJSON: lastJSON{Label: b.Entry, At: unixTime(b.At), Result: b.Result}})
		}
	}
	slices.SortStableFunc(list, func(a, b bootJSON) int { return b.At.Compare(*a.At) })
	return list, rows.Err()
}

// handleOldLog returns the log of an earlier start, the oldest line first.
func (app *webApp) handleOldLog(w http.ResponseWriter, r *http.Request) {
	cs, lines, result := app.clients, []byte(nil), ""
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if c := cs.find(parseMAC(r.PathValue("mac"))); c != nil {
		cs.db.QueryRow(`SELECT lines, result FROM logs WHERE mac = ? AND at = ?`, c.MAC, r.PathValue("log")).Scan(&lines, &result)
	}
	if result == scriptsResult && app.auth.session(r) == "" {
		problem(w, http.StatusForbidden, "the output of scripts is closed to tokens")
		return
	}
	if lines == nil {
		problem(w, http.StatusNotFound, "this log is deleted")
		return
	}
	writeJSON(w, json.RawMessage(lines))
}

// handleDeleteLogs deletes the logs of all machines. What they started stays in their history.
func (app *webApp) handleDeleteLogs(w http.ResponseWriter, r *http.Request) {
	cs := app.clients
	cs.mu.Lock()
	defer cs.mu.Unlock()
	_, err := cs.db.Exec(`DELETE FROM logs`)
	if err == nil {
		_, err = cs.db.Exec(`VACUUM`) // the file shrinks
	}
	if err != nil {
		internal(w, err)
		return
	}
	cs.logs = nil
	for _, c := range cs.byMAC {
		c.log, c.logAt, c.unsaved = nil, 0, false
	}
	slog.Info("logs deleted")
	w.WriteHeader(http.StatusNoContent)
}
