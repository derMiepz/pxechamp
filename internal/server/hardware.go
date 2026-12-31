package server

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

// hardware is what is in a machine, as entries/quick-install/hardware read it, in the hardware test, Quick install or entries/hwinfo.
type hardware struct {
	At   int64
	Rows []hardwareRow
}

// keep takes from old the rows that h cannot tell: a tool failed, or the small Linux of Quick install lacks it.
func (h *hardware) keep(old *hardware, told map[string]bool) {
	var rows []hardwareRow
	for _, f := range hardwareFields {
		from := h
		if !told[f.label] {
			from = old
		}
		for _, r := range from.Rows {
			if r.Label == f.label {
				rows = append(rows, r)
			}
		}
	}
	h.Rows = rows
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
// what it knows, as short plain text. told: the labels it has something to say about, also that there is none.
// nil: it is no report.
func readHardware(body string) (mac string, h *hardware, told map[string]bool) {
	values := map[string][]string{}
	for line := range strings.Lines(body) {
		name, v, _ := strings.Cut(strings.TrimSpace(line), " ")
		if name == "mac" {
			mac = parseMAC(v)
		} else if v = strings.Trim(plainText(v, 120), " ,"); v != "" {
			values[name] = append(values[name], v)
		} else {
			values[name] = values[name] // there is none
		}
	}
	h, told = &hardware{At: time.Now().Unix()}, map[string]bool{}
	for _, f := range hardwareFields {
		_, told[f.label] = values[f.name]
		for _, v := range values[f.name][:min(len(values[f.name]), f.most)] {
			h.Rows = append(h.Rows, hardwareRow{f.label, v})
		}
	}
	if h.Rows == nil {
		h = nil
	}
	return mac, h, told
}

// handleHardware takes a report, only of a machine that is in the list.
func (app *webApp) handleHardware(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<10))
	mac, h, told := readHardware(string(body))
	cs := app.clients
	cs.mu.Lock()
	defer cs.mu.Unlock()
	c := cs.byMAC[mac]
	if err != nil || mac == "" || h == nil {
		if c != nil {
			cs.note(c, "LINUX", "The hardware could not be read", false)
		}
		http.Error(w, "no report of the hardware", http.StatusBadRequest)
		return
	}
	if c == nil {
		http.NotFound(w, r)
		return
	}
	cs.setDisks(c, readDiskIDs(string(body)))
	if c.Hardware != nil {
		h.keep(c.Hardware, told)
	}
	if c.Hardware == nil || !slices.Equal(c.Hardware.Rows, h.Rows) || h.At-c.Hardware.At > 3600 { // spares an SD card
		c.Hardware = h
		cs.changed(mac)
	}
	w.WriteHeader(http.StatusNoContent)
}
