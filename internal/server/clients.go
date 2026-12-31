package server

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"
	"github.com/wubbl0rz/pxechamp/internal/oui"
	"github.com/wubbl0rz/pxechamp/internal/ui"
)

const (
	maxClients = 1000 // anyone in the LAN can make up MACs

	waitMenu = "/wait" // what takeNext says when the menu waits; no entry has this id
)

// client is a machine that asked for a PXE boot. Times are unix seconds, 0 = never.
type client struct {
	MAC, Hostname, IP string
	Arch              string // bios, efi
	Model, Serial     string // of the machine, "" = its firmware does not tell (machine.go)
	profile
	LastSeen   int64
	Next       string // the wish: entry or custom item to boot next time, once
	LastEntry  string // what it booted last, as the menu named it
	LastAt     int64
	LastResult string // loading, loaded, installed, broken, skipped; "" = boots no kernel of ours
	LastReason string // why it is broken or skipped; installed: "network" = that is not first in its boot order

	loading []string // ID/PATH of the kernel and initrds it has not fetched yet
	failed  bool     // this boot went wrong: the local disk that follows must not hide it

	maker     *string    // of its network card, nil = not looked up yet
	addr      string     // the IP it uses now, "" = not sure; IP is the one it last had in the menu
	log       []*logLine // of the current or last boot (bootlog.go)
	logged    time.Time  // when the log last changed
	logAt     int64      // its key in the database, 0 = not there yet (logs.go)
	unsaved   bool       // it has changed since it was written
	started   bool       // it has the start of LastEntry in it
	inMenu    bool       // the menu was reached in this log
	pass      *pass      // of the last boot that shows its screen
	since     time.Time  // when that began, was loaded, or its screen was lost: the page waits for it
	restart   string     // it restarts, asked for in the web UI: what decides what it boots from (restart.go)
	restarted *logLine   // of that, for the log of the next boot
	rebooted  time.Time  // when somebody asked for that in the browser, or woke it up there: the menu waits for them

	woken time.Time // when it was woken in the web UI, zero = it was not, or is in the menu since (wake.go)
	came  string    // see wakeJSON

	answered time.Time // Added: when it was in the network last, zero = not since the start of PXEChamp (find.go)

	found *found // what "Start a broken system" shows (startsystem.go)
	mute  bool   // its GRUB has not asked us since the last start of that
	alone bool   // nor the time before: this time it shall not try

	installer time.Time // when it booted into Quick install, zero = that has come up, or another boot

	hwTest *hwTest // the last hardware test, nil = none (hwtest.go); those before it: profile.Tests

	splash string      // the picture behind its menu, "" = not asked for since the start of the server
	ahead  chan []byte // gets that picture, painted before the machine asks for it (paintAhead)

	needsKey bool // Secure Boot is on there and our key is not enrolled

	plan    *plan     // it may install itself, once (zerotouch.go)
	taken   *plan     // the installer has it
	stopped string    // why it did not
	said    machineID // what its firmware told the menu last
	menuAt  time.Time // when that was
}

// clients holds the machines in memory. To spare an SD card, the database gets those that changed in batches
// (save); only what must not be lost, like a wish that is set or used up, is written at once.
type clients struct {
	db    *sql.DB
	ev    *events
	mu    sync.Mutex
	byMAC map[string]*client
	dirty map[string]bool // the MACs whose rows are not in the database yet
	told  map[string]bool // see tell

	devices map[string]*device // by MAC, what else is in the network (find.go)

	logs   []startLog // not in the database yet
	pruned time.Time  // when the old ones were last deleted

	consoles *consoles
}

func newClients(db *sql.DB, ev *events) (*clients, error) {
	cs := &clients{db: db, ev: ev, byMAC: map[string]*client{}, dirty: map[string]bool{}, told: map[string]bool{}, devices: map[string]*device{}, consoles: &consoles{byMAC: map[string]*console{}}}
	rows, err := db.Query(`SELECT mac, hostname, ip, arch, model, serial, last_seen, next, last_entry, last_at, last_result, last_reason, hwtest, pass, profile FROM clients`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		c, test, pass, more := &client{}, "", "", ""
		if err := rows.Scan(&c.MAC, &c.Hostname, &c.IP, &c.Arch, &c.Model, &c.Serial, &c.LastSeen, &c.Next, &c.LastEntry, &c.LastAt, &c.LastResult, &c.LastReason, &test, &pass, &more); err != nil {
			return nil, err
		}
		json.Unmarshal([]byte(test), &c.hwTest) // "" = none
		json.Unmarshal([]byte(pass), &c.pass)
		json.Unmarshal([]byte(more), &c.profile)
		cs.byMAC[c.MAC] = c
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return cs, cs.loadLogs()
}

// flush writes the machines that changed, and those of macs. The caller holds mu.
func (cs *clients) flush(macs ...string) error {
	for _, mac := range macs {
		cs.dirty[mac] = true
	}
	tx, err := cs.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for mac := range cs.dirty {
		c := cs.byMAC[mac]
		if c == nil {
			for _, table := range []string{"clients", "logs"} {
				if _, err := tx.Exec(`DELETE FROM `+table+` WHERE mac = ?`, mac); err != nil {
					return err
				}
			}
			continue
		}
		test := []byte{}
		if c.hwTest != nil {
			test, _ = json.Marshal(c.hwTest)
		}
		pass := []byte{}
		if c.pass != nil {
			pass, _ = json.Marshal(c.pass)
		}
		more, _ := json.Marshal(c.profile)
		next := c.Next
		if c.plan != nil { // a restart forgets both
			next = ""
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO clients (mac, hostname, ip, arch, model, serial, last_seen, next, last_entry, last_at, last_result, last_reason, hwtest, pass, profile)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, c.MAC, c.Hostname, c.IP, c.Arch, c.Model, c.Serial, c.LastSeen, next, c.LastEntry, c.LastAt, c.LastResult, c.LastReason, string(test), string(pass), string(more)); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	clear(cs.dirty)
	return nil
}

// save writes what has changed.
func (cs *clients) save() {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	for mac, c := range cs.byMAC {
		if cs.consoles.get(mac) != nil { // it shows its screen; written when that ends (handleLinux)
			c.LastSeen = time.Now().Unix()
		}
	}
	if len(cs.dirty) > 0 {
		if err := cs.flush(); err != nil {
			slog.Error("clients", "err", err)
		}
	}
}

func (cs *clients) drop(mac string) {
	delete(cs.byMAC, mac)
	cs.changed(mac)
}

// changed marks the list for the next save and tells the browsers. The caller holds mu.
func (cs *clients) changed(mac string) {
	cs.dirty[mac] = true
	cs.tell(mac)
}

// parseMAC returns a MAC as the key of a machine, "" when it is none of a network card.
func parseMAC(s string) string {
	hw, err := net.ParseMAC(s)
	if err != nil || len(hw) != 6 || hw[0]&1 == 1 || hw.String() == "00:00:00:00:00:00" {
		return ""
	}
	return hw.String()
}

// seen notes a sign of life of a machine, a new one is added. nil: not a MAC, or no room.
// The caller holds mu.
func (cs *clients) seen(mac, arch string) *client {
	if mac = parseMAC(mac); mac == "" {
		return nil
	}
	now := time.Now().Unix()
	c := cs.byMAC[mac]
	if c == nil {
		if len(cs.byMAC) >= maxClients && !cs.evict() {
			return nil
		}
		c = &client{MAC: mac}
		cs.byMAC[mac] = c
	}
	if c.Added { // from now on its IP is the one it had in the menu
		c.Added, c.IP = false, ""
	}
	c.LastSeen = now
	if arch != "" {
		c.Arch = arch
	}
	cs.changed(mac)
	return c
}

// evict drops a machine to make room, never one with a name or a wish, or that somebody added: first those that never got to the menu,
// then the one not seen for the longest time.
func (cs *clients) evict() bool {
	age := func(c *client) int64 {
		if c.IP == "" { // the menu tells it
			return c.LastSeen - 1<<40
		}
		return c.LastSeen
	}
	var old *client
	for _, c := range cs.byMAC {
		if c.Next == "" && c.Name == "" && !c.Added && (old == nil || age(c) < age(old)) {
			old = c
		}
	}
	if old != nil {
		cs.drop(old.MAC)
	}
	return old != nil
}

var hostnameRE = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]{0,62})$`)

// sawDHCP notes a machine whose PXE request was answered with file ("" = not answered). The
// system installed on a machine sends its hostname in its own requests: taken for machines that
// are known. A request for an address tells who has it from now on, when a server offered it.
func (cs *clients) sawDHCP(req *dhcpv4.DHCPv4, file string) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	c := cs.find(parseMAC(req.ClientHWAddr.String()))
	if file != "" {
		arch := "efi"
		if a := req.ClientArch(); len(a) == 0 {
			arch = ""
		} else if a[0] == 0 {
			arch = "bios"
		}
		known := c // maybe by another network card: it becomes one with that in the menu
		if c = cs.seen(req.ClientHWAddr.String(), arch); c != nil {
			c.installer = time.Time{}
			cs.noteDHCP(c, req, file)
			cs.cameBy(cmp.Or(known, c), "network")
		}
	} else if c != nil && !strings.HasPrefix(req.ClassIdentifier(), "PXEClient") && !strings.HasPrefix(req.ClassIdentifier(), "HTTPClient") {
		cs.cameBy(c, "disk")
	}
	if ip := req.RequestedIPAddress(); ip != nil && req.MessageType() == dhcpv4.MessageTypeRequest {
		if req.ServerIdentifier() == nil {
			cs.uses(nil, ip.String())
		} else {
			cs.uses(c, ip.String())
		}
	}
	if h := req.HostName(); c != nil && h != c.Hostname && hostnameRE.MatchString(h) {
		c.Hostname = h
		cs.changed(c.MAC)
	}
	if c == nil {
		cs.heard(req)
	} else {
		cs.answers(c, time.Now())
	}
}

// served notes how a GET of the file ID/PATH by ip ended, when it is the kernel or an initrd
// of what that machine boots now.
func (cs *clients) served(ip, file string, sent, size int64) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	var c *client
	for _, o := range cs.byMAC {
		if o.IP == ip && slices.Contains(o.loading, file) && (c == nil || o.LastSeen > c.LastSeen) {
			c = o
		}
	}
	if c == nil {
		return
	}
	reason := ""
	if size < 0 {
		reason = path.Base(file) + " is missing on the server"
	} else if sent < size {
		reason = fmt.Sprintf("%s: %s of %s", path.Base(file), ui.Bytes(sent), ui.Bytes(size))
	}
	c.loading = slices.DeleteFunc(c.loading, func(f string) bool { return f == file })
	if reason != "" {
		c.LastResult, c.LastReason, c.loading, c.failed = "broken", reason, nil, true
	} else if len(c.loading) == 0 {
		c.LastResult, c.since = "loaded", time.Now()
	}
	cs.changed(c.MAC)
}

// starts notes that c boots t now, picked in the menu or by a wish.
func (cs *clients) starts(c *client, t target) {
	c.remember(t.label)
	c.LastEntry, c.LastAt, c.LastResult, c.LastReason = t.label, time.Now().Unix(), "", ""
	c.Unattended = t.unattended
	c.loading, c.failed, c.installer, c.since = slices.Clone(t.files), false, time.Time{}, time.Now()
	c.restart, c.found, c.started = "", nil, true
	if t.label == startSystem {
		c.alone, c.mute = c.mute, true
		cs.finds(c, &found{State: "starting"}, 20*time.Second)
	}
	if c.quickInstall() {
		c.installer = time.Now()
	}
	if len(t.files) > 0 {
		c.LastResult = "loading"
	}
	cs.changed(c.MAC)
}

// loads: the machine has files of its image to fetch.
func (cs *clients) loads(mac string) bool {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	c := cs.byMAC[mac]
	return c != nil && len(c.loading) > 0
}

// loaded: the machine has all files of its image, and the program that shows its screen when it gets one. Not in the
// menu after that boot.
func (cs *clients) loaded(mac string) bool {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	c := cs.byMAC[mac]
	return c != nil && c.started && c.LastResult == "loaded" && (c.pass == nil || c.pass.Sent)
}

// quickInstall: it booted Quick install, a system of it that is an image of its own, or Windows Unattended.
func (c *client) quickInstall() bool {
	return strings.HasPrefix(c.LastEntry, "Quick install") || c.LastEntry == "Home Assistant OS" || c.Unattended
}

// installerCame notes that Quick install has come up on a machine.
func (cs *clients) installerCame(mac string) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if c := cs.seen(mac, ""); c != nil {
		c.installer = time.Time{}
	}
}

// installed notes that Quick install is through on a machine. late: its firmware starts the disk before
// the network, so the next boot from here does nothing.
func (cs *clients) installed(mac string, os installedOS, late bool) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if c := cs.byMAC[mac]; c != nil {
		os.At = time.Now().Unix()
		c.Installed, c.stopped = &os, ""
		if c.plan != nil {
			cs.stopPlan(c, "somebody has installed it meanwhile")
		}
		if c.quickInstall() { // Windows has started from its disk since then
			c.LastResult, c.LastReason = "installed", ""
			if late {
				c.LastReason = "network"
			}
		}
		c.unsaved = true
		cs.changed(mac)
	}
}

// quickInstallBoot is when this machine booted into Quick install, 0 = its last boot was another one,
// or more than an hour ago.
func (cs *clients) quickInstallBoot(mac string) int64 {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	c := cs.byMAC[mac]
	if c == nil || !c.quickInstall() || time.Since(time.Unix(c.LastAt, 0)) > time.Hour {
		return 0
	}
	return c.LastAt
}

// target is what a machine can boot.
type target struct {
	name    string   // of the image, as in the menu
	variant string   // the choice below it, "" = none
	label   string   // both, with the version
	files   []string // ID/PATH of its kernel and initrds
	problem string   // why it cannot boot, "" = it can

	unattended bool // it is Windows Unattended
}

// image is its name without the version.
func (t target) image() string {
	if t.variant == "" {
		return t.name
	}
	return t.name + " · " + t.variant
}

// startID is what an id starts without a question: that of a Windows its setup, as before it had a submenu, in
// its first language.
func (app *webApp) startID(id string) string {
	if e := app.upd.entry(id); e != nil && e.unattends() {
		states, _ := loadStates(app.db)
		if on := startable(app.upd.list(), states, e, app.about.Data); id == e.base() && len(on) > 0 {
			id = on[0].ID
		}
		return id + "/setup"
	}
	return id
}

// target looks up an id of the menu for a machine of arch ("" = unknown).
func (app *webApp) target(id, arch string) (target, bool) {
	e, variant := app.upd.entry(id), ""
	// ID/CHOICE is a variant or an option
	if base, v, _ := strings.Cut(id, "/"); v != "" {
		if b := app.upd.entry(base); b != nil && (b.Variants != "" || len(b.Options) > 0 || b.unattends()) {
			e, id, variant = b, base, v
		}
	}
	if e == nil {
		return target{name: id, label: id, problem: "is no longer in the menu"}, false
	}
	t := target{name: e.Name, label: e.Name}
	states, err := loadStates(app.db)
	v := installed(app.about.Data, id)
	switch {
	case err != nil:
		t.problem = err.Error()
	case !states[id].Enabled:
		t.problem = "is not in the menu"
	case e.missing(app.about.Data), e.systems() && len(e.ready(app.about.Data, states[id].Picked)) == 0:
		t.problem = "is not downloaded yet"
	case app.windowsProblem(e) != nil:
		t.problem = "needs the Windows share, which does not run"
	case arch != "" && len(e.Arch) > 0 && !slices.Contains(e.Arch, arch):
		t.problem = "does not boot on " + map[string]string{"bios": "BIOS", "efi": "UEFI"}[arch]
	}
	if e.Resolve != "" && v != "" {
		t.label += " " + v
	}
	dir := id
	langs := startable(app.upd.list(), states, e, app.about.Data)
	if !slices.Contains(langs, e) {
		langs = append(langs, e)
	}
	choices, def := allChoices(langs, states, app.about.Data)
	if variant != "" {
		i := slices.IndexFunc(choices, func(c choice) bool { return c.id == id+"/"+variant })
		if i < 0 {
			t.variant = strings.TrimSpace(e.Variants + " " + variant)
			t.label += " · " + t.variant
			t.problem = "is no longer in the menu"
			return t, false
		}
		t.variant = choices[i].name
		t.unattended = e.unattends() && variant == unattended
		t.label += " · " + t.variant
		dir += choices[i].dir
	}
	if len(choices) > 1 && def >= 0 && variant == "" && t.problem == "" { // nobody would be there to answer
		var ids []string
		for _, c := range choices {
			ids = append(ids, c.id)
		}
		t.problem = "asks which one to start (" + strings.Join(ids, ", ") + ")"
	}
	asks := e.Variants != "" || len(choices) > 0 && def >= 0
	if e.Boot != nil && (variant != "" || !asks) { // else the submenu comes first
		t.files = []string{dir + "/" + e.Boot.Kernel}
		for _, i := range e.Boot.Initrd {
			t.files = append(t.files, dir+"/"+i.File)
		}
	}
	return t, true
}

func remoteIP(r *http.Request) string {
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	return ip
}

// handleNext answers iPXE right before the menu: a script that sets ${target} when there is a
// wish for the machine, or ${hold}: how long the menu waits this time. The wish is used up here,
// on disk before it is handed out: an installer that starts twice does more harm than one that
// does not start. Not when the menu is fetched: a foreign iPXE fetches that, chains ours, and
// ours fetches it again.
func (app *webApp) handleNext(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	arch := map[string]string{"pcbios": "bios", "efi": "efi"}[q.Get("platform")]
	if !q.Has("now") {
		app.installs.restarted(parseMAC(q.Get("mac")))
		app.clients.sawMachine(q.Get("mac"), q.Get("smbios"))
	}
	w.Header().Set("Cache-Control", "no-store")
	io.WriteString(w, "#!ipxe\n")
	if id := app.startID(app.takeNext(q.Get("mac"), arch, remoteIP(r), q.Has("now"), q.Get("secure") == "signed")); id == waitMenu {
		io.WriteString(w, "set hold 600000\n") // not for ever: nobody may come
	} else if id != "" {
		app.clients.mu.Lock()
		defer app.clients.mu.Unlock()
		if c := app.clients.byMAC[parseMAC(q.Get("mac"))]; c != nil {
			t, _ := app.target(id, arch)
			io.WriteString(w, app.watchLine(c, id, t)+app.loadingLine(id, t))
		}
		fmt.Fprintf(w, "set target %s\n", id)
	}
}

// sawMachine notes the model of a machine. A foreign iPXE may not tell it: then the known one stays.
func (cs *clients) sawMachine(mac, smbios string) {
	model, serial, id := readMachine(smbios)
	cs.mu.Lock()
	defer cs.mu.Unlock()
	c := cs.seen(mac, "")
	if c == nil {
		return
	}
	c.said, c.menuAt = machineID{model, serial, id}, time.Now()
	if model != "" || serial != "" {
		cs.identify(c, id)
		if c.Model != model || c.Serial != serial { // its network adapter is in another machine
			c.Disks = nil
		}
		c.Model, c.Serial = model, serial
	}
}

// now: the machine is in the menu already, so without a wish nothing changes.
func (app *webApp) takeNext(mac, arch, ip string, now, needsKey bool) string {
	cs := app.clients
	cs.mu.Lock()
	defer cs.mu.Unlock()
	c := cs.seen(mac, arch)
	if c == nil {
		return ""
	}
	cs.checkPlan(c)
	if now && c.Next == "" {
		return ""
	}
	c.IP, c.loading, c.failed = ip, nil, false
	cs.uses(c, ip)
	waits := false
	if !now {
		c.installer, c.woken, c.found = time.Time{}, time.Time{}, nil
		cs.menuAsked(c)
		if p := c.taken; p != nil && p.stopped() == "" && p.stop("") {
			cs.stopPlan(c, "the machine restarted before the installation began")
		}
		c.taken = nil
		if l := c.restarted; l != nil && !slices.Contains(c.log, l) {
			c.log = slices.Insert(c.log, 0, l)
		}
		c.restarted = nil
		c.needsKey = needsKey
		if !cs.consoles.get(c.MAC).lives() {
			c.pass, c.restart = nil, ""                     // it is in the menu again
			waits = time.Since(c.rebooted) < 15*time.Minute // a server may take that long, and tomorrow nobody waits for it
			c.rebooted = time.Time{}
		}
	}
	id := c.Next
	if id == "" && waits {
		cs.note(c, "MENU", "The menu waits", false)
		return waitMenu
	}
	if id == "" {
		return ""
	}
	old := *c
	t, _ := app.target(app.startID(id), c.Arch)
	c.Next = ""
	cs.starts(c, t)
	if t.problem != "" {
		c.LastResult, c.LastReason, c.loading, c.failed = "skipped", t.image()+" "+t.problem, nil, true
	}
	if err := cs.flush(); err != nil {
		slog.Error("clients", "mac", c.MAC, "err", err)
		*c = old
		return ""
	}
	if c.plan != nil {
		if t.problem != "" {
			c.plan, c.stopped = nil, t.image()+" "+t.problem
		} else {
			c.plan.boot = c.LastAt
		}
	}
	slog.Info("next boot", "mac", c.MAC, "name", cmp.Or(c.Name, c.Hostname), "image", id, "skipped", t.problem)
	if t.problem != "" {
		cs.note(c, "MENU", "Next boot skipped: "+t.label+" "+t.problem, true)
		return ""
	}
	cs.note(c, "MENU", "Next boot: "+t.label, false)
	return id
}

// handlePicked notes what was chosen in the menu. The answer is an empty script.
func (app *webApp) handlePicked(w http.ResponseWriter, r *http.Request) {
	io.WriteString(w, "#!ipxe\n")
	t, ok := app.target(r.URL.Query().Get("entry"), "")
	if !ok {
		return
	}
	cs := app.clients
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if c := cs.seen(r.URL.Query().Get("mac"), ""); c != nil {
		if c.plan != nil {
			cs.stopPlan(c, "somebody has started something else there")
		}
		c.IP = remoteIP(r)
		cs.uses(c, c.IP)
		cs.note(c, "MENU", "Menu choice: "+t.label, false)
		if !c.failed || len(t.files) > 0 {
			cs.starts(c, t)
		}
		io.WriteString(w, app.watchLine(c, r.URL.Query().Get("entry"), t)+app.loadingLine(r.URL.Query().Get("entry"), t))
	}
}

// handleFailed notes that a machine could not start what it has loaded. A download that broke off
// is known already, with a better reason.
func (app *webApp) handleFailed(w http.ResponseWriter, r *http.Request) {
	io.WriteString(w, "#!ipxe\n")
	t, ok := app.target(r.URL.Query().Get("entry"), "")
	cs := app.clients
	cs.mu.Lock()
	defer cs.mu.Unlock()
	c := cs.byMAC[parseMAC(r.URL.Query().Get("mac"))]
	if !ok || c == nil || c.LastEntry != t.label || c.failed {
		return
	}
	c.LastResult, c.LastReason, c.loading, c.failed = "broken", "The machine could not start it, perhaps it has too little memory", nil, true
	c.mute = false
	cs.note(c, "MENU", "Boot failed: "+t.label, true)
	cs.changed(c.MAC)
}

type nextJSON struct {
	ID      string `json:"id"`
	Label   string `json:"label"`             // the image
	Variant string `json:"variant,omitempty"` // the choice below it
	Problem string `json:"problem"`           // why it would not boot now
}

type lastJSON struct {
	Label  string     `json:"label"`
	At     *time.Time `json:"at"`
	Result string     `json:"result"`
	Reason string     `json:"reason"`
}

type clientJSON struct {
	MAC      string      `json:"mac"`
	Hostname string      `json:"hostname"`
	IP       string      `json:"ip"`
	Arch     string      `json:"arch"`
	Maker    string      `json:"maker"` // of the network card, "" = unknown
	Model    string      `json:"model"` // of the machine, with its maker, "" = unknown
	Serial   string      `json:"serial"`
	LastSeen *time.Time  `json:"last_seen"`
	Next     *nextJSON   `json:"next"`
	Last     *lastJSON   `json:"last"`
	Screen   bool        `json:"screen"` // it runs our iPXE and is connected (console.go)
	NeedsKey bool        `json:"needs_key"`
	Install  *installNow `json:"install,omitempty"`
	HWTest   *hwTest     `json:"hwtest,omitempty"`
	Awaits   *awaitJSON  `json:"awaits,omitempty"`
	Found    *found      `json:"found,omitempty"`
	Name     string      `json:"name"` // its own one, from here
	Notes    string      `json:"notes"`
	MACs     []string    `json:"macs"`            // of its other network cards
	Added    bool        `json:"added,omitempty"` // by hand, and it has not booted from here yet (find.go)
	Off      bool        `json:"off"`             // most likely
	Wake     *wakeJSON   `json:"wake,omitempty"`
	Plan     *planJSON   `json:"plan,omitempty"`    // it installs itself at its next boot
	Stopped  string      `json:"stopped,omitempty"` // why it did not
}

// awaitJSON: what the machine booted last shows its screen, or will. Since is when it began to be away.
type awaitJSON struct {
	Since *time.Time `json:"since"`
	Seen  bool       `json:"seen"` // it was connected once
	Here  bool       `json:"here"` // a Linux is connected now
	// Windows: it is Windows Setup, whose screen is gone for good after its restart
	Windows bool `json:"windows,omitempty"`
	Setup   bool `json:"setup,omitempty"` // that one is connected now
	// Restart: it restarts, asked for here. "network", or "order": its firmware decides what it boots from
	Restart string `json:"restart,omitempty"`
	Soon    bool   `json:"soon,omitempty"` // its screen comes as soon as it has started
}

// findMakers looks up the machines that are new since the last time, all at once. The caller
// holds mu.
func (cs *clients) findMakers() {
	var macs []string
	for mac, c := range cs.byMAC {
		if c.maker == nil {
			macs = append(macs, mac)
		}
	}
	makers := oui.Makers(macs)
	for _, mac := range macs {
		maker := makers[mac]
		cs.byMAC[mac].maker = &maker
	}
}

// handleClients lists the machines, the one seen last first.
func (app *webApp) handleClients(w http.ResponseWriter, r *http.Request) {
	cs := app.clients
	cs.mu.Lock()
	defer cs.mu.Unlock()
	cs.findMakers()
	list := []clientJSON{}
	for _, c := range cs.byMAC {
		cs.expirePlan(c)
		j := clientJSON{c.MAC, c.Hostname, c.IP, c.Arch, *c.maker, c.Model, c.Serial, unixTime(c.LastSeen), nil, nil, app.consoles.menu(c.MAC), c.needsKey, app.installs.now(c.MAC), c.hwTest.shown(), nil, c.found, c.Name, c.Notes, append([]string{}, c.MACs...), c.Added, false, nil, c.plan.shown(), c.stopped}
		if p := c.pass; p != nil && !c.failed && (p.Sent || c.LastResult == "loading") {
			since := c.since.Unix()
			if c.since.IsZero() { // PXEChamp was restarted
				since = c.LastAt
			}
			o := cs.consoles.get(c.MAC)
			j.Awaits = &awaitJSON{unixTime(since), p.HostKey != "", o != nil && o.scr.linux != nil && !p.Windows, p.Windows, o != nil && o.scr.linux != nil && p.Windows, c.restart, p.Soon}
		}
		if c.Next != "" {
			id := app.startID(c.Next)
			t, _ := app.target(id, c.Arch)
			j.Next = &nextJSON{id, t.name, t.variant, t.problem}
		}
		if ago := time.Since(c.installer); ago < time.Hour && !c.failed {
			j.Install = &installNow{State: "starting", Seconds: int(ago.Seconds()), Unattended: c.Unattended}
		}
		j.Off = c.off(app.consoles.get(c.MAC), j.Install)
		if time.Since(c.woken) < wakeCounts {
			j.Wake = &wakeJSON{unixTime(c.woken.Unix()), c.came}
		}
		if c.LastAt != 0 {
			j.Last = &lastJSON{c.LastEntry, unixTime(c.LastAt), c.LastResult, c.LastReason}
		}
		list = append(list, j)
	}
	slices.SortFunc(list, func(a, b clientJSON) int {
		if n := b.LastSeen.Compare(*a.LastSeen); n != 0 {
			return n
		}
		return strings.Compare(a.MAC, b.MAC)
	})
	writeJSON(w, list)
}

// handleClient sets the wish of a machine ("" = none), or its name and notes.
func (app *webApp) handleClient(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Next  *string `json:"next"`
		Name  *string `json:"name"`
		Notes *string `json:"notes"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	cs := app.clients
	cs.mu.Lock()
	defer cs.mu.Unlock()
	c := cs.find(parseMAC(r.PathValue("mac")))
	if c == nil {
		problem(w, http.StatusNotFound, "no machine "+r.PathValue("mac"))
		return
	}
	if req.Next == nil && req.Name == nil && req.Notes == nil {
		problem(w, http.StatusBadRequest, "next, name or notes is missing")
		return
	}
	if req.Next != nil && *req.Next == "hwtest/info-only" { // its name in 0.1.0-beta.1
		*req.Next = "hwinfo"
	}
	if req.Next != nil && *req.Next != "" {
		if t, _ := app.target(app.startID(*req.Next), c.Arch); t.problem != "" {
			problem(w, http.StatusBadRequest, t.label+" "+t.problem+", so it can't be the next boot")
			return
		}
	}
	if req.Next != nil && !app.takeBackPlan(c) {
		problem(w, http.StatusConflict, tooLate)
		return
	}
	old := *c
	if req.Next != nil {
		c.Next = app.startID(*req.Next)
	}
	if req.Name != nil {
		c.Name = plainText(*req.Name, 64)
	}
	if req.Notes != nil {
		c.Notes = plainLines(*req.Notes, 1000)
	}
	if err := cs.flush(c.MAC); err != nil {
		*c = old
		internal(w, err)
		return
	}
	cs.tell(c.MAC)
	w.WriteHeader(http.StatusNoContent)
}

// takeBack: e has left the menu, so no machine boots it next time.
func (cs *clients) takeBack(e *Entry, name string) {
	cs.takeBackIf(func(id string) string {
		if id != e.ID {
			return ""
		}
		return name + " was deleted"
	})
}

// takeBackLost takes back the next boots of images that left the menu while PXEChamp did not run.
func (app *webApp) takeBackLost() {
	states, err := loadStates(app.db)
	if err != nil {
		slog.Error("clients", "err", err)
		return
	}
	app.clients.takeBackIf(func(id string) string {
		e, isISO := app.upd.entry(id), strings.HasPrefix(id, "iso-")
		switch {
		case e != nil && states[id].Enabled:
			return ""
		case e != nil:
			return e.Name + " is not in the menu"
		case isISO && app.isos.unsure(id), !isISO && app.plugins.unread:
			return ""
		}
		return cmp.Or(states[id].Name, id) + " is no longer in the menu"
	})
}

// takeBackIf takes back the next boots for which why, asked with the ID of the image, has a reason.
func (cs *clients) takeBackIf(why func(id string) string) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	var macs []string
	for _, c := range cs.byMAC {
		id, _, _ := strings.Cut(c.Next, "/")
		if id == "" {
			continue
		}
		if text := why(id); text != "" {
			if c.plan != nil {
				c.plan, c.stopped = nil, text
			}
			c.Next = ""
			cs.note(c, "MENU", "Next boot taken back: "+text, false)
			macs = append(macs, c.MAC)
		}
	}
	if len(macs) == 0 {
		return
	}
	if err := cs.flush(macs...); err != nil {
		slog.Error("clients", "err", err)
	}
	for _, mac := range macs {
		cs.tell(mac)
	}
}

// handleRemoveClient forgets a machine, also what it said of its installation. When it boots from the network again, it is a
// new one. Not while it is installed: the new Windows gets its password from us.
func (app *webApp) handleRemoveClient(w http.ResponseWriter, r *http.Request) {
	cs := app.clients
	cs.mu.Lock()
	defer cs.mu.Unlock()
	c := cs.find(parseMAC(r.PathValue("mac")))
	if c == nil {
		problem(w, http.StatusNotFound, "no machine "+r.PathValue("mac"))
		return
	}
	if !app.installs.forget(append([]string{c.MAC}, c.MACs...)) { // first: it takes the run away from the installer, so a plan can not start any more
		problem(w, http.StatusConflict, "an installation runs on this machine, delete it after that")
		return
	}
	if !app.takeBackPlan(c) {
		problem(w, http.StatusConflict, tooLate)
		return
	}
	cs.consoles.close(c.MAC)
	cs.drop(c.MAC)
	if err := cs.flush(); err != nil {
		internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
