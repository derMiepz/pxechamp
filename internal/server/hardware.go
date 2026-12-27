package server

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

// hardware is what is in a machine, as entries/hwtest/autorun reported it.
type hardware struct {
	At   int64
	Rows []hardwareRow
}

type hardwareRow struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// hardwareFields are the names in a report, in the order of the page, and how many of each at most.
var hardwareFields = []struct {
	name, label string
	most        int
}{
	{"cpu", "CPU", 1}, {"ram", "RAM", 1}, {"slot", "RAM slots", 32}, {"disk", "Disks", 32}, {"graphics", "Graphics", 8}, {"network", "Network", 16},
	{"board", "Mainboard", 1}, {"bios", "BIOS", 1}, {"secureboot", "Secure Boot", 1}, {"tpm", "TPM", 1},
}

// readHardware reads a report: lines of a name and a value. Anyone in the LAN can send one, so it takes only
// what it knows, as short plain text. nil: it is none.
func readHardware(body string) (mac string, h *hardware) {
	values := map[string][]string{}
	for line := range strings.Lines(body) {
		name, v, _ := strings.Cut(strings.TrimSpace(line), " ")
		if name == "mac" {
			mac = parseMAC(v)
		} else if v = strings.Trim(plainText(v, 120), " ,"); v != "" {
			values[name] = append(values[name], v)
		}
	}
	h = &hardware{At: time.Now().Unix()}
	for _, f := range hardwareFields {
		for _, v := range values[f.name][:min(len(values[f.name]), f.most)] {
			h.Rows = append(h.Rows, hardwareRow{f.label, v})
		}
	}
	if mac == "" || h.Rows == nil {
		return "", nil
	}
	return mac, h
}

// handleHardware takes a report, only of a machine that is in the list.
func (app *webApp) handleHardware(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<10))
	mac, h := readHardware(string(body))
	if err != nil || h == nil {
		http.Error(w, "no report of the hardware", http.StatusBadRequest)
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
	if c.Hardware == nil || !slices.Equal(c.Hardware.Rows, h.Rows) || h.At-c.Hardware.At > 3600 { // spares an SD card
		c.Hardware = h
		cs.changed(mac)
	}
	w.WriteHeader(http.StatusNoContent)
}
