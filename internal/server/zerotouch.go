package server

import (
	"cmp"
	"database/sql"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Zero touch: somebody has answered beforehand, in the web UI, so a machine installs itself at its next boot. It erases a
// disk with nobody there, so in doubt it does not: then the machine shows its menu, or the installer asks as always.
// A plan is for one machine and one start of the installer. It is only in memory: after a restart of PXEChamp, or a
// restored backup of its database, nothing erases itself.

// zeroTouch is the setting for all of it, off until somebody turns it on.
func zeroTouch(db *sql.DB) bool { return settingOr(db, "zero_touch", "false") == "true" }

// planHours is the setting Plans end after: so long a machine may start and install itself.
func planHours(db *sql.DB) int {
	h, err := strconv.Atoi(settingOr(db, "zero_touch_hours", "24"))
	if err != nil {
		return 24
	}
	return h
}

const (
	passwordLives = 24 * time.Hour // after the end, however long plans wait: nobody may look before tomorrow
	planOff       = "Zero touch is off in the settings"
)

// so long the machine counts down in plain sight before it goes by itself, from the start again when its disks change
var planSettles = 30 * time.Second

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

	mu      sync.Mutex // for both, which the machine and its installer share
	over    string     // why it does not count any more
	started bool       // the installer has its answers: it is too late
}

// stop ends it also in an installer that has it already; false: that one erases the disk.
func (p *plan) stop(why string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.started {
		p.over = cmp.Or(p.over, why)
	}
	return !p.started
}

func (p *plan) stopped() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.over
}

func (p *plan) waits() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.over == "" && !p.started
}

// start: from now on nothing stops it. Else why it is over.
func (p *plan) start() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.started = p.over == ""
	return p.over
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

// readDisk reads name|bytes|model|serial number, and from Linux the other numbers of an NVMe disk.
func readDisk(line string) (d installDisk, ok bool) {
	f := strings.Split(line, "|")
	if len(f) != 4 && len(f) != 5 {
		return d, false
	}
	size, _ := strconv.ParseInt(f[1], 10, 64)
	d = installDisk{Name: f[0], Size: size, Model: strings.TrimSpace(f[2]), Serial: strings.TrimSpace(f[3])}
	if len(f) == 5 {
		d.IDs = strings.Fields(strings.ToUpper(f[4]))
	}
	return d, true
}

// readDiskIDs reads the disks in a report of the hardware, nil = it does not tell.
func readDiskIDs(body string) (disks []installDisk) {
	for line := range strings.Lines(body) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "diskhas "); ok && len(disks) > 0 {
			d := &disks[len(disks)-1]
			d.Has = append(d.Has, v)
		} else if v, ok := strings.CutPrefix(strings.TrimSpace(line), "diskid "); ok {
			if d, ok := readDisk(plainText(v, 300)); ok && len(disks) < 32 {
				disks = append(disks, d)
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
		d = installDisk{plainText(d.Name, 16), d.Size, plainText(d.Model, 80), plainText(d.Serial, 80), slices.Clone(d.Has[:min(len(d.Has), 20)]), slices.Clone(d.IDs[:min(len(d.IDs), 4)])}
		for i := range d.Has {
			d.Has[i] = plainText(d.Has[i], 80)
		}
		for i := range d.IDs {
			d.IDs[i] = plainText(d.IDs[i], 40)
		}
		list = append(list, d)
	}
	same := func(a, b installDisk) bool {
		return a.key() == b.key() && slices.Equal(a.Has, b.Has) && slices.Equal(a.IDs, b.IDs)
	}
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
	diskBus = regexp.MustCompile(`(?i)^red hat virtio$|^(ata|nvme|scsi|usb) | ?\b(ata|sata|sas|nvme|usb|mmc|scsi|spi|virtio)$`)
	// for many NVMe disks Windows tells this instead of the serial number: 0025_3856_01B4_1C2D. Linux tells it beside that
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

// sameNumber: both tell the same one, or both tell none.
func sameNumber(a, b installDisk) bool {
	s, t := diskSerial(a), diskSerial(b)
	is := func(windows string, d installDisk) bool {
		return windowsSerial.MatchString(windows) && slices.Contains(d.IDs, strings.NewReplacer("_", "", ".", "").Replace(windows))
	}
	return s == t || is(t, a) || is(s, b)
}

// alike: they are the same disk, as far as they tell.
func alike(a, b installDisk) bool { return sameNumber(a, b) && looksLike(a, b) }

// looksLike: the size and the model. Linux cuts off a long one, Windows writes the vendor before it.
func looksLike(a, b installDisk) bool {
	m, n := strings.ToLower(diskModel(a)), strings.ToLower(diskModel(b))
	return a.Size == b.Size && (strings.HasPrefix(m, n) || strings.HasPrefix(n, m) || strings.HasSuffix(m, " "+n) || strings.HasSuffix(n, " "+m)) && (m == "") == (n == "")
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
	twins, twin := count(now, func(d installDisk) bool { return diskSerial(d) != "" && sameNumber(p.disk, d) })
	switch other, _ := count(now, func(d installDisk) bool { return looksLike(p.disk, d) }); {
	case n == 0 && other > 0:
		return "", errors.New("the disk has another serial number now, or tells none: " + p.disk.about())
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

// otherContents: there is something else on the disk than somebody has agreed to erase. Nil at first: they knew that nobody
// had looked. Windows names what it finds in its own way: there the partitions have to be as many and as large as then.
func otherContents(then, now installDisk, windows bool) bool {
	parts := func(d installDisk) (list []string) {
		for _, has := range d.Has {
			has = strings.Map(func(r rune) rune {
				switch {
				case r > '~': // as clean in install.sh
					return -1
				case r == '|':
					return ' '
				}
				return r
			}, plainText(has, 80))
			// the name of a disk can change; the rest is no partition: "Data that Linux does not know"
			if has, ok := strings.CutPrefix(has, d.Name); ok {
				list = append(list, strings.Join(strings.Fields(has), " "))
			}
		}
		return list
	}
	switch before := parts(then); {
	case then.Has == nil:
		return false
	case len(then.Has) == 0:
		return len(now.Has) > 0
	case windows:
		before = slices.DeleteFunc(before, func(s string) bool { return !partName.MatchString(s) }) // a file system without a partition
		after := slices.DeleteFunc(slices.Clone(now.Has), func(s string) bool { return s == "unknown data" })
		return !slices.EqualFunc(before, after, func(linux, windows string) bool {
			a, off := partSize(partName.ReplaceAllString(linux, ""))
			b, off2 := partSize(windows)
			return a > 0 && b > 0 && math.Abs(a-b) <= off+off2
		})
	default:
		return !slices.Equal(before, parts(now))
	}
}

var (
	partName = regexp.MustCompile(`^p?\d+ `) // without the name of the disk
	sizeText = regexp.MustCompile(`^(\d+(?:\.\d+)?)([KMGT]| MB| GB)(?: |$)`)
)

// partSize reads how lsblk (9.3G) and our program in Windows (10 GB) begin a partition, and how far off that can be.
func partSize(s string) (bytes, off float64) {
	m := sizeText.FindStringSubmatch(s)
	if m == nil {
		return 0, 0
	}
	n, _ := strconv.ParseFloat(m[1], 64)
	unit, off := map[string]float64{"K": 1 << 10, "M": 1 << 20, "G": 1 << 30, "T": 1 << 40, " MB": 1e6, " GB": 1e9}[m[2]], 0.1
	if m[2][0] == ' ' {
		off = 0.5
	}
	return n * unit, off * unit
}

// refuses tells why the plan is not for the machine that has just asked for its next boot. c.said: what its firmware said.
func (p *plan) refuses(c *client) string {
	switch {
	case time.Now().After(p.until):
		return "it did not start in time"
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
	if c.taken != nil && c.taken.stop(why) {
		c.taken = nil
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
	c.plan, c.taken = nil, p
	return p
}

// planLines tell the machine what it will do and when, for its screen. Without a disk that is there it does nothing.
func (i *installRun) planLines() string {
	name, err := i.plan.find(i.offer.Disks)
	if err != nil {
		return ""
	}
	lines := fmt.Sprintf("left=%d\nerases=%s, %s\n", i.left(), name, i.plan.disk.about())
	if i.offer.Windows != nil {
		return lines + "installs=" + i.plan.system + "\n"
	}
	a := i.plan.answers
	return lines + "plan=" + strings.Join([]string{name, a.Image, a.Hostname, a.User, a.Timezone, a.Keymap}, "|") + "\n"
}

// left are the seconds until it goes by itself.
func (i *installRun) left() int {
	d := planSettles
	if !i.still.IsZero() {
		d -= time.Since(i.still)
	}
	return max(0, int(math.Ceil(d.Seconds())))
}

// mayErase: a machine that installs itself has loaded the image, and asks once more before it erases the disk.
func (i *installRun) mayErase() string {
	if i.plan == nil || i.plan.start() != "" {
		return "erase=no\n"
	}
	return "erase=yes\n"
}

// stops: somebody can still take back what goes on there by itself.
func (i *installRun) stops() bool {
	return i.plan != nil && i.plan.waits() && slices.Contains([]string{"waiting", "answered", "started", "loading"}, i.status.State)
}

// takeBackPlan ends the plan of c, also in the installer that has just come up there. False: it erases the disk already.
// The caller holds the mu of the clients.
func (app *webApp) takeBackPlan(c *client) bool {
	if c.taken != nil && !c.taken.stop("somebody cancelled it") && app.installs.erases(c.MAC) {
		return false
	}
	c.plan, c.taken, c.stopped = nil, nil, ""
	return true
}

// dropPlans takes all plans back, as somebody has turned zero touch off. What erases a disk already goes on.
func (app *webApp) dropPlans() {
	cs := app.clients
	cs.mu.Lock()
	defer cs.mu.Unlock()
	for mac, c := range cs.byMAC {
		if c.plan == nil && c.taken == nil && c.stopped == "" {
			continue
		}
		if c.plan != nil {
			c.Next = "" // else its installer comes up and asks
		}
		if app.takeBackPlan(c) {
			cs.changed(mac)
		}
	}
}

const tooLate = "too late, the installation has begun"

// erases: an installation goes on there.
func (l *installs) erases(mac string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	run, _ := l.find(mac)
	return run != nil && slices.Contains([]string{"answered", "started", "loading", "writing", "finishing"}, run.status.State)
}

// shown is the status for the web UI.
func (i *installRun) shown() installStatus {
	s := i.status
	if s.State == "waiting" && i.plan != nil && i.plan.stopped() == "" {
		s.State = "auto"
	}
	s.Planned = i.plan != nil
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
	if otherContents(p.disk, i.offer.disk(name), i.offer.Windows != nil) {
		return errors.New("there is something else on the disk now")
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
	if i.offer.Windows != nil { // it erases at once, a Linux asks before that (mayErase)
		if why := p.start(); why != "" {
			return errors.New(why)
		}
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
	Label   string      `json:"label"` // with its kind
	Arch    []string    `json:"arch"`
	Windows *winInstall `json:"windows,omitempty"`
	Disk    string      `json:"disk,omitempty"` // that an own answer file names
	Bad     string      `json:"bad,omitempty"`  // why it can not be picked
	Keymaps []string    `json:"keymaps"`

	name  string // where the kind is clear
	kind  string
	of    string // the image, when it has several
	offer installOffer
}

// nameSystems says of which kind each is, and of which image where two would be the same.
func nameSystems(list []planSystem) {
	same := map[string]int{}
	for _, s := range list {
		same[s.name]++
	}
	for i := range list {
		s := &list[i]
		switch {
		case same[s.name] < 2 || strings.Contains(s.name, s.of):
		case strings.HasPrefix(s.of, s.name+" "): // the image with its language: Windows 11 Pro German
			s.name = s.of
		default:
			s.name = s.of + ": " + s.name
		}
		s.Label = s.name + s.kind
	}
}

// likelyFirst puts the edition that the image is named after first, else Pro, and those without a media player last.
func likelyFirst(systems []installSystem, image string) {
	rank := func(s installSystem) int {
		switch {
		case s.ID == image:
			return 0
		case strings.HasSuffix(s.ID, " Pro"):
			return 1
		case strings.HasSuffix(s.ID, " N"):
			return 3
		}
		return 2
	}
	slices.SortStableFunc(systems, func(a, b installSystem) int { return rank(a) - rank(b) })
}

// linuxKeymaps are those of the small Linux of Quick install (installer/pack). It tells them itself, but not beforehand.
var linuxKeymaps = strings.Fields("be br ch cz de dk es fi fr gb hr hu it latam nl no pl pt ro se si sk tr us")

func (app *webApp) planSystems(d installDefaults) (list []planSystem, err error) {
	zones := app.planZones()
	linux := installOffer{Keymaps: linuxKeymaps, Zones: zones, Defaults: d}
	if err := app.addSystems(&linux); err != nil {
		return nil, err
	}
	for _, s := range linux.Systems {
		if t, _ := app.target("quick-install", ""); t.problem == "" {
			list = append(list, planSystem{Next: "quick-install", Image: s.ID, name: s.Label, kind: " (Quick install)", Keymaps: linux.Keymaps, offer: linux})
		}
	}
	for _, e := range app.upd.list() {
		next := e.ID + "/" + unattended
		if !e.unattends() {
			continue
		}
		if t, ok := app.target(next, ""); !ok || t.problem != "" {
			continue
		}
		o := installOffer{}
		if err := app.winSystems(e, &o); err != nil {
			slog.Warn("zero touch", "image", e.ID, "err", err)
			continue
		}
		o.Zones, o.Defaults = zones, d.of(o.Windows)
		likelyFirst(o.Systems, o.Image)
		full := app.upd.fullName(e)
		for _, s := range o.Systems {
			list = append(list, planSystem{Next: next, Image: s.ID, name: s.Label, kind: " (Unattended)", of: full, Arch: e.Arch, Windows: o.Windows, Keymaps: o.Keymaps, offer: o})
		}
		for _, f := range d.AnswerFiles {
			disk, bad := f.onlyDisk()
			list = append(list, planSystem{Next: next, Image: ownFile + f.ID, name: full + " (Unattended, " + f.Name + ")", Arch: e.Arch, Windows: o.Windows, Disk: disk, Bad: bad, Keymaps: o.Keymaps, offer: o})
		}
	}
	nameSystems(list)
	return list, nil
}

// onlyDisk returns the disk that the file erases, or why nobody can say that it is only that one. It reads as read does:
// names without their prefix, and no comments.
func (f answerFile) onlyDisk() (disk, bad string) {
	const one = "it has to name one disk"
	if len(f.Disks) != 1 {
		return "", one
	}
	var path []string
	winPE := false
	for d := xml.NewDecoder(strings.NewReader(f.Text)); ; {
		t, err := d.Token()
		if err == io.EOF {
			return f.Disks[0], ""
		}
		if err != nil {
			return "", "it is no complete XML file"
		}
		switch t := t.(type) {
		case xml.StartElement:
			name := strings.ToLower(t.Name.Local)
			path = append(path, name)
			if name == "settings" {
				winPE = !slices.ContainsFunc(t.Attr, func(a xml.Attr) bool {
					return strings.EqualFold(a.Name.Local, "pass") && !strings.EqualFold(strings.TrimSpace(a.Value), "windowsPE")
				})
			}
			if winPE && strings.Contains(name, "synchronouscommand") {
				return "", "it runs commands in the setup, which could erase other disks"
			}
		case xml.EndElement:
			path = path[:len(path)-1]
		case xml.CharData:
			n := strings.TrimSpace(string(t))
			if n == "" || path == nil {
				break
			}
			switch path[len(path)-1] {
			case "diskid":
				if "Disk "+n != f.Disks[0] {
					return "", one
				}
			case "installtoavailablepartition":
				if !strings.EqualFold(n, "false") {
					return "", "with InstallToAvailablePartition the setup picks a partition itself"
				}
			}
		}
	}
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
	if !zeroTouch(app.db) {
		problem(w, http.StatusConflict, planOff)
		return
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
		Zones    []string           `json:"zones"`
		Defaults installDefaults    `json:"defaults"`
		Machines map[string]machine `json:"machines"`
	}{append([]planSystem{}, systems...), "", app.planZones(), d.forWeb(), map[string]machine{}}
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
			MAC      string   `json:"mac"`
			Hostname string   `json:"hostname"`
			Disk     string   `json:"disk"`   // its key
			Has      []string `json:"has"`    // what the web UI has shown of it
			Looked   *bool    `json:"looked"` // false: it has shown that nobody had looked
		} `json:"machines"`
	}
	if !zeroTouch(app.db) {
		problem(w, http.StatusConflict, planOff)
		return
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
	if !zeroTouch(app.db) { // once more, with mu: dropPlans comes after the setting, so it sees each plan from before
		problem(w, http.StatusConflict, planOff)
		return
	}
	hours := planHours(app.db)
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
		p := &plan{system: system.name, answers: in.installAnswers, defaults: system.offer.Defaults, until: time.Now().Add(time.Duration(hours) * time.Hour),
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
		case m.Looked != nil && *m.Looked != (disks[i].Has != nil), m.Has != nil && !slices.Equal(m.Has, disks[i].Has):
			no("disk", "there is something else on it now, look again")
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
			c.Next, c.plan, c.taken, c.stopped = in.Next, p, nil, ""
			slog.Info("zero touch: may install itself", "mac", mac, "system", p.system, "hostname", p.answers.Hostname, "disk", p.shown().Disk)
			cs.note(c, "MENU", "May install "+p.system+" without questions at its next boot", false)
			cs.changed(mac)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
