package server

import (
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

const hwTestSilent = time.Minute // it reports every 10 seconds

// hwTest is a hardware test of a machine, as entries/hwtest/autorun reported it.
type hwTest struct {
	State    string    `json:"state"`   // running, passed, warnings, failed, stopped, ended (by itself, without a result)
	At       time.Time `json:"at"`      // of the last report
	Silent   bool      `json:"silent"`  // it runs, but there was no report for a while
	Minutes  int       `json:"minutes"` // how long it shall run
	Seconds  int       `json:"seconds"` // how long it has run
	Temp     int       `json:"temp"`    // of the CPU in °C, 0 = not reported
	Hottest  int       `json:"hottest"`
	Failures []string  `json:"failures"`
	Warnings []string  `json:"warnings"`
	Disks    []hwDisk  `json:"disks"`
}

type hwDisk struct {
	Health string `json:"health"` // fail, warn, ok, "" = not reported
	Name   string `json:"name"`
	Model  string `json:"model"`
	Values string `json:"values"`
}

// readHWTest reads a report: lines of a name and a value. Anyone in the LAN can send one, so it takes
// only what it knows, as short plain text. nil: it is none.
func readHWTest(body string) (mac string, h *hwTest) {
	h = &hwTest{At: time.Now(), Failures: []string{}, Warnings: []string{}, Disks: []hwDisk{}}
	add := func(list *[]string, v string) {
		if v = plainText(v, 300); v != "" && len(*list) < 20 {
			*list = append(*list, v)
		}
	}
	number := func(v string, most int) int {
		n, _ := strconv.Atoi(v)
		return min(max(n, 0), most)
	}
	for line := range strings.Lines(body) {
		name, v, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch name {
		case "mac":
			mac = parseMAC(v)
		case "state":
			h.State = v
		case "minutes":
			h.Minutes = number(v, 99999)
		case "seconds":
			h.Seconds = number(v, 99999*60)
		case "temp":
			h.Temp = number(v, 200)
		case "hottest":
			h.Hottest = number(v, 200)
		case "failure":
			add(&h.Failures, v)
		case "warning":
			add(&h.Warnings, v)
		case "disk":
			if f := strings.Split(v, "|"); len(f) == 4 && len(h.Disks) < 100 {
				health := map[string]string{"0": "fail", "1": "warn", "2": "ok"}[f[0]]
				h.Disks = append(h.Disks, hwDisk{health, plainText(f[1], 20), plainText(f[2], 40), plainText(f[3], 80)})
			}
		}
	}
	if mac == "" || !slices.Contains([]string{"running", "passed", "warnings", "failed", "stopped", "ended"}, h.State) {
		return "", nil
	}
	return mac, h
}

// handleHWTest takes a report, only of a machine that is in the list. A test runs for hours: to spare
// an SD card, it is written only when there is news, and every 10 minutes.
func (app *webApp) handleHWTest(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<10))
	mac, h := readHWTest(string(body))
	if err != nil || h == nil {
		http.Error(w, "no report of a hardware test", http.StatusBadRequest)
		return
	}
	cs := app.clients
	cs.mu.Lock()
	defer cs.mu.Unlock()
	c := cs.byMAC[mac]
	if c == nil {
		http.NotFound(w, r)
		return
	}
	old := c.hwTest
	c.LastSeen, c.hwTest = h.At.Unix(), h
	another := old != nil && h.another(old)
	if another {
		c.Tests = slices.Insert(c.Tests, 0, old)
		c.Tests = c.Tests[:min(len(c.Tests), maxTests)]
	}
	if old == nil || another || old.State != h.State || !slices.Equal(old.Failures, h.Failures) || !slices.Equal(old.Warnings, h.Warnings) || old.At.Unix()/600 != h.At.Unix()/600 {
		cs.dirty[mac] = true
	}
	cs.tell(mac)
	w.WriteHeader(http.StatusNoContent)
}

// another: h is not of the same test as old, the report before it. The last report of a test can come twice.
func (h *hwTest) another(old *hwTest) bool {
	return h.Seconds < old.Seconds || h.Minutes != old.Minutes || old.State != "running" && (h.State != old.State || h.Seconds != old.Seconds)
}

// shown is the test for the web UI, nil = there was none.
func (h *hwTest) shown() *hwTest {
	if h == nil {
		return nil
	}
	s := *h
	s.Silent = s.State == "running" && time.Since(s.At) > hwTestSilent
	return &s
}
