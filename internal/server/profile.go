package server

import (
	"cmp"
	"net/http"
	"slices"
	"strings"
	"time"
)

// profile is what is known of a machine for good, in the database as JSON.
type profile struct {
	Name  string `json:",omitempty"` // its own one, from the web UI
	Notes string `json:",omitempty"`
	Added bool   `json:",omitempty"` // by hand, until it boots from here (find.go)

	ID     string   `json:",omitempty"` // of its firmware, "" = not certain (readMachine)
	MACs   []string `json:",omitempty"` // of its other network cards that it booted from
	Shared bool     `json:",omitempty"` // another machine has the same ID, so that says nothing

	Unattended bool `json:",omitempty"` // the last boot was Windows Unattended: its label does not tell, an ISO can have any name

	Boots     []bootedImage `json:",omitempty"` // before the last one, the newest first
	Installed *installedOS  `json:",omitempty"` // by Quick install
	Hardware  *hardware     `json:",omitempty"`
	Disks     *knownDisks   `json:",omitempty"`
	Tests     []*hwTest     `json:",omitempty"` // before the last one (client.hwTest), the newest first
}

type bootedImage struct {
	Entry, Result string
	At            int64
}

type installedOS struct {
	System, Hostname string
	At               int64

	Scripts []string      `json:",omitempty"` // the names of the post-install scripts
	Token   string        `json:",omitempty"` // the hash of that for their report, "" = it has come
	Report  *scriptReport `json:",omitempty"`
}

const (
	maxMACs  = 8 // of one machine
	maxBoots = 4 // and the last one
	maxTests = 4 // and the last one
)

// remember puts the last boot into the history, before next starts. The same again is no news, and a submenu
// is no boot of its own: the label of its choice begins with it.
func (c *client) remember(next string) {
	if c.LastEntry != "" && !strings.HasPrefix(next, c.LastEntry) {
		c.Boots = slices.Insert(c.Boots, 0, bootedImage{c.LastEntry, c.LastResult, c.LastAt})
		c.Boots = c.Boots[:min(len(c.Boots), maxBoots)]
	}
}

type detailsJSON struct {
	Boots     []bootJSON     `json:"boots"` // before the last one
	Installed *installedJSON `json:"installed"`
	Hardware  *hardwareJSON  `json:"hardware"`
	HWTests   []*hwTest      `json:"hwtests"` // before the last one
}

type installedJSON struct {
	System   string     `json:"system"`
	Hostname string     `json:"hostname"`
	At       *time.Time `json:"at"`

	Scripts *scriptsJSON `json:"scripts"` // null = it has none
}

type hardwareJSON struct {
	At   *time.Time    `json:"at"`
	Rows []hardwareRow `json:"rows"`
}

// handleClientDetails gives what only the page of a machine shows.
func (app *webApp) handleClientDetails(w http.ResponseWriter, r *http.Request) {
	cs := app.clients
	cs.mu.Lock()
	defer cs.mu.Unlock()
	c := cs.find(parseMAC(r.PathValue("mac")))
	if c == nil {
		problem(w, http.StatusNotFound, "no machine "+r.PathValue("mac"))
		return
	}
	boots, err := cs.boots(c)
	if err != nil {
		internal(w, err)
		return
	}
	d := detailsJSON{Boots: boots, HWTests: []*hwTest{}}
	if i := c.Installed; i != nil {
		d.Installed = &installedJSON{i.System, i.Hostname, unixTime(i.At), i.scripts()}
	}
	if h := c.Hardware; h != nil {
		d.Hardware = &hardwareJSON{unixTime(h.At), h.Rows}
	}
	for _, t := range c.Tests {
		d.HWTests = append(d.HWTests, t.shown())
	}
	writeJSON(w, d)
}

// find returns the machine with this MAC, also when it booted from another card since. The caller holds mu.
func (cs *clients) find(mac string) *client {
	if c := cs.byMAC[mac]; c != nil || mac == "" {
		return c
	}
	for _, c := range cs.byMAC {
		if slices.Contains(c.MACs, mac) {
			return c
		}
	}
	return nil
}

// identify notes the ID that c told in the menu. A machine that was known by another card becomes c, so that all
// that asks for the MAC of this boot finds it. A card that moved to another machine takes no history along.
func (cs *clients) identify(c *client, id string) {
	if c.ID != "" && c.ID != id {
		if c.plan != nil {
			cs.stopPlan(c, "another machine has its MAC address now")
		}
		if n := len(c.MACs); n > 0 { // the machine from before stays, with its other card
			old := *c
			old.MAC, old.MACs, old.maker, old.pass, old.log = c.MACs[n-1], c.MACs[:n-1], nil, nil, nil
			old.logAt, old.unsaved = 0, false
			if cs.byMAC[old.MAC] == nil {
				cs.byMAC[old.MAC] = &old
				cs.changed(old.MAC)
			}
			cs.moveLogs(c.MAC, old.MAC, c.logAt)
			c.Next, c.Name, c.Notes, c.stopped = "", "", "", ""
		} else {
			cs.moveLogs(c.MAC, "", c.logAt)
		}
		c.Hostname, c.LastEntry, c.LastAt, c.LastResult, c.LastReason, c.hwTest = "", "", 0, "", "", nil
		c.profile = profile{Name: c.Name, Notes: c.Notes}
	}
	c.ID = id
	for _, o := range cs.byMAC {
		if o == c || id == "" || o.ID != id || o.Shared || c.Shared || o.Name != "" && c.Name != "" && o.Name != c.Name {
			continue
		}
		if cs.consoles.get(o.MAC).lives() { // both run at the same time
			o.Shared, c.Shared = true, true
			cs.changed(o.MAC)
			break
		}
		cs.absorb(c, o)
		break
	}
}

// absorb: o is the same machine as c, which has just booted.
func (cs *clients) absorb(c, o *client) {
	macs := append(append(c.MACs, o.MACs...), o.MAC)
	name, notes := cmp.Or(c.Name, o.Name), cmp.Or(c.Notes, o.Notes)
	tests := slices.Concat([]*hwTest{c.hwTest, o.hwTest}, c.Tests, o.Tests)
	alone := c.Unattended
	c.profile = o.profile
	c.Name, c.Notes, c.hwTest, c.Tests = name, notes, nil, nil
	tests = slices.DeleteFunc(tests, func(t *hwTest) bool { return t == nil })
	slices.SortFunc(tests, func(a, b *hwTest) int { return b.At.Compare(a.At) })
	if len(tests) > 0 {
		c.hwTest, c.Tests = tests[0], tests[1:min(len(tests), maxTests+1)]
	}
	c.MACs = slices.DeleteFunc(macs, func(m string) bool { return m == c.MAC })
	c.MACs = c.MACs[max(len(c.MACs)-maxMACs, 0):]
	for _, m := range []*client{c, o} {
		if m.plan != nil { // whose it is, is not certain any more
			cs.stopPlan(m, "the machine booted from another network card")
		}
	}
	c.stopped = cmp.Or(c.stopped, o.stopped)
	c.Hostname, c.Next = cmp.Or(c.Hostname, o.Hostname), cmp.Or(c.Next, o.Next)
	if o.LastAt > c.LastAt {
		c.LastEntry, c.LastAt, c.LastResult, c.LastReason = o.LastEntry, o.LastAt, o.LastResult, o.LastReason
	} else {
		c.Unattended = alone // like LastEntry
	}
	if o.rebooted.After(c.rebooted) {
		c.rebooted = o.rebooted
	}
	cs.consoles.close(o.MAC)
	cs.keepLog(o)
	cs.moveLogs(o.MAC, c.MAC, 0)
	cs.drop(o.MAC)
}
