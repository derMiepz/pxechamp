package server

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Zero touch: somebody has answered beforehand, in the web UI, so a machine installs itself at its next boot. It erases a
// disk with nobody there, so in doubt it does not: then the machine shows its menu, or the installer asks as always.
// A plan is for one machine and one start of the installer. It is only in memory: after a restart of PXEChamp, or a
// restored backup of its database, nothing erases itself.

const planLives = 24 * time.Hour

// the drivers of some disks need a moment: so long an installer has the same disks before it goes by itself
var planSettles = 10 * time.Second

// machineID is what the firmware of a machine says about it. id: see readMachine.
type machineID struct{ model, serial, id string }

type plan struct {
	system   string // its name
	answers  installAnswers
	defaults installDefaults // as they were then
	until    time.Time
	mac      string    // the card that it booted from last
	machine  machineID // what its firmware said
	disks    []installDisk
	disk     installDisk // that gets erased
	boot     int64       // the start of the machine that uses it, 0 = it waits
}

type planJSON struct {
	System   string     `json:"system"`
	Hostname string     `json:"hostname"`
	Disk     string     `json:"disk"`
	Until    *time.Time `json:"until"`
}

func (p *plan) shown() *planJSON {
	if p == nil {
		return nil
	}
	return &planJSON{p.system, p.answers.Hostname, p.disk.about(), unixTime(p.until.Unix())}
}

// about names a disk without the name that Linux or Windows gives it: that can be another one next time.
func (d installDisk) about() string {
	return strings.Join(strings.Fields(fmt.Sprintf("%.0f GB %s %s", float64(d.Size)/1e9, diskModel(d), d.Serial)), " ")
}

// knownDisks are those that a machine had last, by the hardware scan or an installer.
type knownDisks struct {
	At   int64
	List []installDisk
}

// readDiskIDs reads the disks in a report of the hardware, nil = it does not tell.
func readDiskIDs(body string) (disks []installDisk) {
	for line := range strings.Lines(body) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "diskhas "); ok && len(disks) > 0 {
			d := &disks[len(disks)-1]
			d.Has = append(d.Has, v)
		} else if v, ok := strings.CutPrefix(strings.TrimSpace(line), "diskid "); ok {
			if f := strings.Split(plainText(v, 200), "|"); len(f) == 4 && len(disks) < 32 {
				size, _ := strconv.ParseInt(f[1], 10, 64)
				disks = append(disks, installDisk{Name: f[0], Size: size, Model: strings.TrimSpace(f[2]), Serial: strings.TrimSpace(f[3])})
			}
		}
	}
	return disks
}

// setDisks notes them. The caller holds mu.
func (cs *clients) setDisks(c *client, disks []installDisk) {
	if len(disks) == 0 {
		return
	}
	list := []installDisk{}
	for _, d := range disks[:min(len(disks), 32)] {
		d = installDisk{plainText(d.Name, 16), d.Size, plainText(d.Model, 80), plainText(d.Serial, 80), slices.Clone(d.Has[:min(len(d.Has), 20)])}
		for i := range d.Has {
			d.Has[i] = plainText(d.Has[i], 80)
		}
		list = append(list, d)
	}
	same := func(a, b installDisk) bool { return a.key() == b.key() && slices.Equal(a.Has, b.Has) }
	if now := time.Now().Unix(); c.Disks == nil || !slices.EqualFunc(c.Disks.List, list, same) || now-c.Disks.At > 3600 { // spares an SD card
		c.Disks = &knownDisks{now, list}
		cs.changed(c.MAC)
	}
}

func (cs *clients) knowsDisks(mac string, disks []installDisk) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if c := cs.byMAC[mac]; c != nil {
		cs.setDisks(c, disks)
	}
}

// key is how the web UI names a disk of a machine.
func (d installDisk) key() string { return fmt.Sprintf("%d|%s|%s", d.Size, d.Model, d.Serial) }

var (
	diskBus = regexp.MustCompile(`(?i)^(ata|nvme|scsi|usb) | ?\b(ata|sata|sas|nvme|usb|mmc|scsi|spi|virtio)$`)
	// for many NVMe disks Windows tells this instead of the serial number: 0025_3856_01B4_1C2D.
	windowsSerial = regexp.MustCompile(`^[0-9A-F]{4}(_[0-9A-F]{4})+\.?$`)
)

func (d installDisk) usb() bool { return strings.HasSuffix(" "+strings.ToLower(d.Model), " usb") }

// diskModel is without the bus that Linux writes behind it, and Windows before it.
func diskModel(d installDisk) string { return strings.TrimSpace(diskBus.ReplaceAllString(d.Model, "")) }

// diskSerial is "" when it tells nothing.
func diskSerial(d installDisk) string {
	s := strings.ToUpper(strings.TrimSpace(d.Serial))
	if len(s) < 4 || noValue.MatchString(s) || strings.Count(s, s[:1]) == len(s) {
		return ""
	}
	return s
}

// alike: they could be the same disk. Linux cuts off a long model.
func alike(a, b installDisk) bool {
	if s, t := diskSerial(a), diskSerial(b); s != t && s != "" && t != "" && windowsSerial.MatchString(s) == windowsSerial.MatchString(t) {
		return false
	}
	m, n := strings.ToLower(diskModel(a)), strings.ToLower(diskModel(b))
	return a.Size == b.Size && (strings.HasPrefix(m, n) || strings.HasPrefix(n, m)) && (m == "") == (n == "")
}

func internalDisks(disks []installDisk) []installDisk {
	return slices.DeleteFunc(slices.Clone(disks), installDisk.usb)
}

func count(disks []installDisk, is func(installDisk) bool) (n int, last installDisk) {
	for _, d := range disks {
		if is(d) {
			n, last = n+1, d
		}
	}
	return n, last
}

// find returns the name that the disk of the plan has now. In doubt an error.
func (p *plan) find(now []installDisk) (string, error) {
	now = internalDisks(now)
	n, d := count(now, func(d installDisk) bool { return alike(p.disk, d) })
	twins, twin := count(now, func(d installDisk) bool { return diskSerial(d) != "" && diskSerial(d) == diskSerial(p.disk) })
	switch {
	case n == 0:
		return "", errors.New("the disk is not there: " + p.disk.about())
	case n > 1 || twins > 1 || twins == 1 && twin.Name != d.Name:
		return "", errors.New("two disks look like " + p.disk.about())
	case twins == 1:
		return d.Name, nil
	}
	// without a serial number on both sides the machine has to have the same disks as then
	then := internalDisks(p.disks)
	for _, o := range then {
		if n, _ := count(now, func(d installDisk) bool { return alike(o, d) }); n == 0 || len(now) != len(then) {
			return "", errors.New("the machine has other disks now, and the disk tells no serial number")
		}
	}
	return d.Name, nil
}

// refuses tells why the plan is not for the machine that has just asked for its next boot. c.said: what its firmware said.
func (p *plan) refuses(c *client) string {
	switch {
	case time.Now().After(p.until):
		return "it did not start within 24 hours"
	case p.boot != 0:
		return "the machine restarted before the installation began"
	case p.mac != c.MAC:
		return "the machine booted from another network card"
	case p.machine != c.said:
		return "another machine has its MAC address now"
	}
	return ""
}

// checkPlan takes the plan back when it is not for this boot. The caller holds mu, as for the next ones.
func (cs *clients) checkPlan(c *client) {
	if c.plan != nil {
		if why := c.plan.refuses(c); why != "" {
			cs.stopPlan(c, why)
		}
	}
}

func (cs *clients) expirePlan(c *client) {
	if c.plan != nil && time.Now().After(c.plan.until) {
		cs.stopPlan(c, c.plan.refuses(c))
	}
}

func (cs *clients) stopPlan(c *client, why string) {
	if c.plan != nil {
		c.Next = "" // what else is picked takes the plan back
	}
	c.plan, c.stopped = nil, why
	slog.Warn("zero touch: not installed", "mac", c.MAC, "why", why)
	cs.note(c, "MENU", "Did not install itself: "+why, true)
	cs.changed(c.MAC)
}

// planNeedsLogin refuses what an API token wants to start on a machine that would install itself then.
func (app *webApp) planNeedsLogin(w http.ResponseWriter, r *http.Request) bool {
	app.clients.mu.Lock()
	defer app.clients.mu.Unlock()
	c := app.clients.find(parseMAC(r.PathValue("mac")))
	if tokenName(r) == "" || c == nil || c.plan == nil {
		return false
	}
	problem(w, http.StatusConflict, "this machine would install itself, start it in the web UI")
	return true
}

// planStopped is stopPlan for the installer.
func (cs *clients) planStopped(mac, why string) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if c := cs.byMAC[mac]; c != nil {
		cs.stopPlan(c, why)
	}
}

// takePlan gives the plan of a machine to the installer that has just come up there, in the boot that took it.
func (cs *clients) takePlan(mac string, boot int64, isNew bool) *plan {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	c := cs.byMAC[mac]
	if !isNew || c == nil || c.plan == nil {
		return nil
	}
	if boot == 0 || c.plan.boot != boot {
		cs.stopPlan(c, "somebody has started an installer there")
		return nil
	}
	p := c.plan
	c.plan = nil
	return p
}

// shown is the status for the web UI.
func (i *installRun) shown() installStatus {
	s := i.status
	if s.State == "waiting" && i.plan != nil {
		s.State = "auto"
	}
	return s
}

// busy: an installer is on the machine that has come up since it was in the menu.
func (l *installs) busy(mac string, menu time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	run, conflict := l.find(mac)
	return conflict || run != nil && !slices.Contains([]string{"done", "failed"}, run.status.State) && (run.made.After(menu) || run.offer.Windows != nil)
}

// room makes some: the plans leave their ends for a day.
func (l *installs) room() {
	for len(l.runs) >= maxInstalls {
		old := ""
		for token, i := range l.runs {
			if i.plan != nil && slices.Contains([]string{"done", "failed"}, i.status.State) && (old == "" || i.made.Before(l.runs[old].made)) {
				old = token
			}
		}
		if old == "" {
			return
		}
		delete(l.runs, old)
	}
}

// startPlan answers for the installer, checked like the answers of somebody in the web UI.
func (app *webApp) startPlan(i *installRun) error {
	p := i.plan
	if p.machine.serial != "" && i.serial != "" && i.serial != p.machine.serial {
		return errors.New("this is another machine")
	}
	name, err := p.find(i.offer.Disks)
	if err != nil {
		return err
	}
	a := p.answers
	if own := p.defaults.answerFile(a.Image); own != nil && a.Disk != name {
		return fmt.Errorf("the answer file erases %s, and the picked disk is %s", a.Disk, name)
	}
	a.ID, a.Disk = i.status.ID, name
	if err := app.addSystems(&i.offer); err != nil {
		return err
	}
	i.offer.Defaults = p.defaults
	check := a.check
	if i.offer.Windows != nil {
		check = a.checkWindows
	}
	if errs := check(i.offer); len(errs) > 0 {
		return errors.New(errs[0].Detail)
	}
	i.password = a.Password
	if err := i.give(a); err != nil {
		return err
	}
	if i.offer.Windows == nil {
		i.answers += "auto=1\n"
	}
	slog.Info("zero touch: installs", "mac", i.offer.MAC, "system", p.system, "hostname", a.Hostname, "disk", name, "about", i.offer.disk(name).about())
	return nil
}

func (o installOffer) disk(name string) installDisk {
	_, d := count(o.Disks, func(d installDisk) bool { return d.Name == name })
	return d
}

// planSystem is what can be installed that way.
type planSystem struct {
	Next    string      `json:"next"`  // what the machine boots for it
	Image   string      `json:"image"` // for the installer
	Label   string      `json:"label"`
	Arch    []string    `json:"arch"`
	Windows *winInstall `json:"windows,omitempty"`
	Disk    string      `json:"disk,omitempty"` // that an own answer file names
	Bad     string      `json:"bad,omitempty"`  // why it can not be picked

	offer installOffer
}

func (app *webApp) planSystems(d installDefaults) (list []planSystem, err error) {
	keymaps, zones := slices.Sorted(maps.Keys(winKeyboards)), app.planZones()
	linux := installOffer{Keymaps: keymaps, Zones: zones, Defaults: d}
	if err := app.addSystems(&linux); err != nil {
		return nil, err
	}
	for _, s := range linux.Systems {
		if t, _ := app.target("quick-install", ""); t.problem == "" {
			list = append(list, planSystem{Next: "quick-install", Image: s.ID, Label: s.Label, offer: linux})
		}
	}
	for _, e := range app.upd.list() {
		next := e.ID + "/" + unattended
		if !e.ours() {
			continue
		}
		if t, ok := app.target(next, ""); !ok || t.problem != "" {
			continue
		}
		o := installOffer{Keymaps: keymaps, Zones: zones}
		if err := app.winSystems(e, &o); err != nil {
			slog.Warn("zero touch", "image", e.ID, "err", err)
			continue
		}
		o.Defaults = d.of(o.Windows)
		for _, s := range o.Systems {
			label := s.Label
			if !strings.Contains(label, e.Name) {
				label = e.Name + ": " + label
			}
			list = append(list, planSystem{Next: next, Image: s.ID, Label: label, Arch: e.Arch, Windows: o.Windows, offer: o})
		}
		for _, f := range d.AnswerFiles {
			disk, bad := f.onlyDisk()
			list = append(list, planSystem{Next: next, Image: ownFile + f.ID, Label: e.Name + ", answer file " + f.Name, Arch: e.Arch, Windows: o.Windows, Disk: disk, Bad: bad, offer: o})
		}
	}
	return list, nil
}

var installTo = regexp.MustCompile(`(?s)<InstallTo>.*?<DiskID>\s*(\d+)\s*</DiskID>.*?</InstallTo>`)

// onlyDisk returns the disk that the file erases, or why nobody can say that it is only that one.
func (f answerFile) onlyDisk() (disk, bad string) {
	if len(f.Disks) != 1 {
		return "", "it has to name one disk"
	}
	for _, m := range installTo.FindAllStringSubmatch(f.Text, -1) {
		if "Disk "+m[1] != f.Disks[0] {
			return "", "it has to name one disk"
		}
	}
	for _, part := range strings.Split(f.Text, "<settings")[1:] {
		tag, _, _ := strings.Cut(part, ">")
		if strings.Contains(tag, "windowsPE") && strings.Contains(strings.ToLower(part), "synchronouscommand") {
			return "", "it runs commands in the setup, which could erase other disks"
		}
	}
	return f.Disks[0], ""
}

// planZones are the time zones that Linux and Windows know.
func (app *webApp) planZones() []string {
	return slices.DeleteFunc(slices.Sorted(maps.Keys(winZones())), func(z string) bool { return strings.HasPrefix(z, "Arctic/") })
}

type planDisk struct {
	Key  string   `json:"key"`
	Text string   `json:"text"`
	Has  []string `json:"has"`           // null = nobody has looked
	Bad  string   `json:"bad,omitempty"` // why it can not be picked
}

// pickable lists the known disks of a machine.
func (c *client) pickable() []planDisk {
	list := []planDisk{}
	if c.Disks == nil {
		return list
	}
	inside := internalDisks(c.Disks.List)
	for _, d := range c.Disks.List {
		j := planDisk{Key: d.key(), Text: d.about(), Has: d.Has}
		serial := diskSerial(d)
		twins, _ := count(inside, func(o installDisk) bool { return alike(o, d) || serial != "" && diskSerial(o) == serial })
		switch {
		case d.usb():
			j.Bad = "a USB disk is not erased this way"
		case twins > 1:
			j.Bad = "another disk looks the same"
		case serial == "" && c.Serial == "": // its network adapter could be on another machine with such a disk
			j.Bad = "neither the disk nor the machine has a serial number"
		}
		list = append(list, j)
	}
	return list
}

// handlePlanOffer tells what can be installed that way, and the known disks of the machines.
func (app *webApp) handlePlanOffer(w http.ResponseWriter, r *http.Request) {
	type machine struct {
		Disks []planDisk `json:"disks"` // none: not known
		At    *time.Time `json:"at"`
	}
	d, err := loadInstallDefaults(app.db)
	systems, err2 := app.planSystems(d)
	if err := cmp.Or(err, err2); err != nil {
		internal(w, err)
		return
	}
	out := struct {
		Systems  []planSystem       `json:"systems"`
		Last     string             `json:"last"` // the image that was installed last
		Keymaps  []string           `json:"keymaps"`
		Zones    []string           `json:"zones"`
		Defaults installDefaults    `json:"defaults"`
		Machines map[string]machine `json:"machines"`
	}{append([]planSystem{}, systems...), "", slices.Sorted(maps.Keys(winKeyboards)), app.planZones(), d.forWeb(), map[string]machine{}}
	if out.Last, err = getSetting(app.db, "installed_last"); err != nil {
		internal(w, err)
		return
	}
	cs := app.clients
	cs.mu.Lock()
	defer cs.mu.Unlock()
	for mac, c := range cs.byMAC {
		m := machine{Disks: c.pickable()}
		if c.Disks != nil {
			m.At = unixTime(c.Disks.At)
		}
		out.Machines[mac] = m
	}
	writeJSON(w, out)
}

// handlePlan checks the plans of one or more machines, and with confirm makes them: all of them or none. The fields of
// its errors have the MAC behind them when they are about one machine.
func (app *webApp) handlePlan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		installAnswers
		Next     string `json:"next"`
		Machines []struct {
			MAC      string `json:"mac"`
			Hostname string `json:"hostname"`
			Disk     string `json:"disk"` // its key
		} `json:"machines"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	d, err := loadInstallDefaults(app.db)
	systems, err2 := app.planSystems(d)
	if err := cmp.Or(err, err2); err != nil {
		internal(w, err)
		return
	}
	at := slices.IndexFunc(systems, func(s planSystem) bool { return s.Next == in.Next && s.Image == in.Image })
	if at < 0 || len(in.Machines) == 0 {
		problem(w, http.StatusUnprocessableEntity, "pick a system and a machine")
		return
	}
	system := systems[at]
	if system.Bad != "" {
		problem(w, http.StatusUnprocessableEntity, "this answer file can't be used here: "+system.Bad)
		return
	}
	var errs fieldErrors
	names, plans := map[string]bool{}, map[string]*plan{}
	cs := app.clients
	cs.mu.Lock()
	defer cs.mu.Unlock()
	for _, m := range in.Machines {
		no := func(field, text string) { errs.add(field+" "+m.MAC, errors.New(text)) }
		c := cs.find(parseMAC(m.MAC))
		if c == nil {
			no("machine", "this machine was deleted")
			continue
		}
		if plans[c.MAC] != nil {
			no("machine", "this machine is there twice")
			continue
		}
		if t, _ := app.target(in.Next, c.Arch); t.problem != "" {
			no("machine", t.image()+" "+t.problem)
		}
		if app.installs.busy(c.MAC, c.menuAt) || time.Since(c.installer) < 10*time.Minute {
			no("machine", "an installation runs there")
		}
		p := &plan{system: system.Label, answers: in.installAnswers, defaults: system.offer.Defaults, until: time.Now().Add(planLives),
			mac: c.MAC, machine: machineID{c.Model, c.Serial, c.ID}}
		plans[c.MAC] = p
		disks := c.pickable()
		switch i := slices.IndexFunc(disks, func(d planDisk) bool { return d.Key == m.Disk }); {
		case len(disks) == 0:
			no("disk", "its disks are not known yet: start the Hardware scan there once")
		case m.Disk == "":
			no("disk", "pick a disk")
		case i < 0:
			no("disk", "the machine has other disks now, pick again")
		case disks[i].Bad != "":
			no("disk", disks[i].Bad)
		default:
			p.disks, p.disk = c.Disks.List, c.Disks.List[i]
		}
		// the same check as at the installer, which does it again
		a, o := &p.answers, system.offer
		a.Hostname, a.Password, a.Address, a.Gateway, a.DNS = strings.TrimSpace(m.Hostname), "", "", "", ""
		a.Disk = cmp.Or(system.Disk, "disk")
		o.Disks = []installDisk{{Name: a.Disk}}
		own := system.Disk != ""
		if !own && !o.Defaults.Saved { // for a Windows never a saved or a typed one: it goes there in clear, to whoever has this MAC
			if a.Password, err = app.randomPassword(); err != nil {
				internal(w, err)
				return
			}
		}
		check := a.check
		if o.Windows != nil {
			check = a.checkWindows
		}
		for _, e := range check(o) {
			if e.Field == "hostname" {
				no("hostname", e.Detail)
			} else if !slices.Contains(errs, e) {
				errs = append(errs, e)
			}
		}
		if own {
			continue
		}
		if name := strings.ToLower(a.Hostname); names[name] {
			no("hostname", "another machine gets this name")
		} else {
			names[name] = true
		}
	}
	if errs.refused(w) {
		return
	}
	if in.Confirm {
		for mac, p := range plans {
			c := cs.byMAC[mac]
			c.Next, c.plan, c.stopped = in.Next, p, ""
			slog.Info("zero touch: may install itself", "mac", mac, "system", p.system, "hostname", p.answers.Hostname, "disk", p.shown().Disk)
			cs.note(c, "MENU", "May install "+p.system+" without questions at its next boot", false)
			cs.changed(mac)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
