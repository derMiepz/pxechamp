package server

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"math/big"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/GehirnInc/crypt/sha512_crypt"
	"go.yaml.in/yaml/v3"
	"golang.org/x/crypto/ssh"

	"github.com/wubbl0rz/pxechamp/internal/qrcode"
	"github.com/wubbl0rz/pxechamp/internal/ui"
)

// While Quick install waits on a machine, the web UI can answer its questions (on the page of the machine,
// with the login as always) and shows how it goes. All of it is only in memory. The installer has a random
// token of its own, and gets the answers with it, once.
const (
	installWaits = 15 * time.Second // the machine asks every 2 seconds
	installKept  = 5 * time.Minute  // after its last word
	maxInstalls  = 100
)

type installs struct {
	mu   sync.Mutex
	runs map[string]*installRun // by token
	gave map[string]int64       // by MAC: the boot after which it got the saved hash and scripts
}

type installRun struct {
	until   time.Time
	asked   time.Time // when the web UI asked last
	offer   installOffer
	answers string // lines of name=value for install.sh, "" = none, or it has them
	status  installStatus
	token   string
	secret  string // the password for a new Windows, until it says that it has it

	image    string // what is being installed
	hash     string // of the saved password, for the machine itself: only at the start of the installation, once
	scripts  string // lines for install.sh, those that are always on: the same
	boot     int64  // the start of the machine for which it gets them, 0 = it does not
	password string // the random one that the web UI proposes, and shows again at the end

	made   time.Time
	still  time.Time // since when it shows the disks that it has, zero = its screen is not there yet
	plan   *plan     // it goes by itself (zerotouch.go), nil = it asks
	note   string    // why it did not, for its screen
	serial string    // of the machine
}

// installStatus is what the web UI shows. State: none, conflict (two say that they are this machine),
// waiting, auto (it goes by itself in a moment), keyboard (somebody goes on at the machine), answered, started, loading, writing, done, failed.
type installStatus struct {
	ID       string        `json:"id"` // of this start of the installer and its disks: answers for another one are refused
	State    string        `json:"state"`
	Percent  int           `json:"percent"`
	Text     string        `json:"text"` // why it failed
	Hostname string        `json:"hostname"`
	Address  string        `json:"address"`
	User     string        `json:"user,omitempty"`     // both only at the end, and only when
	Password string        `json:"password,omitempty"` // the password is a random one
	Planned  bool          `json:"planned,omitempty"`  // by zero touch: the password stays for a day
	Page     string        `json:"page,omitempty"`     // where the new system goes on in the browser
	Offer    *installOffer `json:"offer,omitempty"`
}

// installOffer is what the machine says about itself, and what there is to pick.
type installOffer struct {
	Machine string          `json:"machine"`
	MAC     string          `json:"mac"`
	Image   string          `json:"image"` // the only one there is, or ""
	Address string          `json:"address"`
	Gateway string          `json:"gateway"`
	DNS     string          `json:"dns"`
	Systems []installSystem `json:"systems"`
	Disks   []installDisk   `json:"disks"`
	Keymaps []string        `json:"keymaps"`
	Zones   []string        `json:"zones"`

	Windows  *winInstall     `json:"windows,omitempty"` // it is in Windows Setup
	Password string          `json:"password"`          // a random one, "" = there is a saved one
	Defaults installDefaults `json:"defaults"`
}

type installSystem struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Whole bool   `json:"whole,omitempty"` // only the disk is asked for
	Page  string `json:"-"`
}

// installDefaults are the answers that are saved in the web UI for every installation.
type installDefaults struct {
	User   string `json:"user"`
	Keys   string `json:"keys"` // one per line, its comment is the name
	Keymap string `json:"keymap"`
	Zone   string `json:"timezone"`       // "" = that of the browser, at the machine that of the internet connection
	Hash   string `json:"hash,omitempty"` // never for the web UI
	Saved  bool   `json:"saved"`          // there is a password

	Scripts []installScript `json:"scripts,omitempty"` // in the order in which they run
	Script  string          `json:"script,omitempty"`  // the only one, from before there was a list

	Windows     windowsDefaults `json:"windows,omitzero"`
	AnswerFiles []answerFile    `json:"answer_files,omitempty"` // for Windows

	KeyList []sshKey `json:"key_list,omitempty"` // only for the web UI
	Zones   []string `json:"zones,omitempty"`    // those that can be saved, too
}

// installScript is a post-install script: cloud-init of the new system runs it once, as somebody wrote it.
type installScript struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"` // script or cloud-init, its first line decides
	Text    string `json:"text"`
	Always  bool   `json:"always"`            // ticked at the start of every installation
	Warning string `json:"warning,omitempty"` // only for the web UI
}

type sshKey struct {
	Line        string `json:"line"`
	Type        string `json:"type"`
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"`
}

type installDisk struct {
	Name   string   `json:"name"`
	Size   int64    `json:"size"`
	Model  string   `json:"model"`
	Serial string   `json:"serial"`
	Has    []string `json:"has"`           // the partitions and file systems on it, none: it is empty for sure
	IDs    []string `json:"ids,omitempty"` // the EUI-64 and the NGUID of an NVMe disk, which Windows tells as its serial number
}

type installAnswers struct {
	ID       string `json:"id"`
	Confirm  bool   `json:"confirm"` // false: only check them
	Image    string `json:"image"`
	Disk     string `json:"disk"`
	Hostname string `json:"hostname"`
	User     string `json:"user"`
	Password string `json:"password"` // "" = the saved one
	Keys     string `json:"keys"`     // one per line
	Address  string `json:"address"`  // "" = DHCP
	Gateway  string `json:"gateway"`
	DNS      string `json:"dns"`
	Timezone string `json:"timezone"`
	Keymap   string `json:"keymap"`

	Scripts []string `json:"scripts"` // IDs
}

// the same rules as in entries/quick-install/install.sh, which checks everything again
var (
	installToken = regexp.MustCompile(`^[A-Za-z0-9]{22,26}$`)
	installHost  = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
	installUser  = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,30}$`)
	installTaken = regexp.MustCompile(`^(root|bin|daemon|adm|sys|sudo|wheel|users)$`)
	installKey   = regexp.MustCompile(`^(ssh|ecdsa|sk)-[a-z0-9@.-]+ [A-Za-z0-9+/=]+( [ !#-&(-~]*)?$`)
	installMap   = regexp.MustCompile(`^([a-z]{2,5})?$`)
	shebang      = regexp.MustCompile(`^#! *\/`)
)

const (
	maxScript  = 16 << 10
	maxScripts = 64 << 10 // all together
)

func checkUser(user string) error {
	if !installUser.MatchString(user) {
		return errors.New("the user takes only small letters, digits, _ and -, and no digit first")
	}
	if installTaken.MatchString(user) {
		return errors.New("the system has a user or group " + user + " already, take another name")
	}
	return nil
}

func checkInstallPassword(p string) error {
	if len(p) > 200 {
		return errors.New("the password has more than 200 characters")
	}
	if strings.ContainsFunc(p, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return errors.New("the password holds a control character")
	}
	return nil
}

// tidyKeys checks SSH keys, one per line, and drops empty lines.
func tidyKeys(s string) (string, error) {
	var keys []string
	for line := range strings.Lines(s) {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		if !installKey.MatchString(line) {
			return "", errors.New("this is no public SSH key: one starts with ssh-ed25519 or ssh-rsa, without quotes or umlauts in its comment")
		}
		keys = append(keys, line)
	}
	return strings.Join(keys, "\n"), nil
}

// hashInstall makes the hash for the new system. Somebody in the network may get hold of it (see
// handleInstaller), so a guess takes 20 times the usual work.
func hashInstall(password string) (string, error) {
	return sha512_crypt.New().Generate([]byte(password), []byte("$6$rounds=100000$"+rand.Text()[:16]))
}

// randomPassword is three words and two digits, about 1.5 billion of them. install.sh makes the same.
func (app *webApp) randomPassword() (string, error) {
	e := app.upd.entry("quick-install")
	if e == nil {
		return "", errors.New("there is no quick-install")
	}
	b, err := fs.ReadFile(e.dir, "words")
	if err != nil {
		return "", err
	}
	words, p := strings.Fields(string(b)), ""
	pick := func(n int) int {
		i, _ := rand.Int(rand.Reader, big.NewInt(int64(n))) // never fails on Linux
		return int(i.Int64())
	}
	for range 3 {
		p += words[pick(len(words))] + "-"
	}
	return p + strconv.Itoa(10+pick(90)), nil
}

// readKey takes a line of authorized_keys apart. The fingerprint is that of ssh-keygen -l. A key without a name
// gets one made of it, so it is always the same.
func readKey(line string) sshKey {
	f := append(strings.SplitN(line, " ", 3), "", "")
	blob, err := base64.StdEncoding.DecodeString(f[1])
	if err != nil {
		blob = []byte(f[1])
	}
	sum := sha256.Sum256(blob)
	return sshKey{Line: line, Type: f[0], Name: cmp.Or(strings.TrimSpace(f[2]), fmt.Sprintf("key-%x", sum[:2])), Fingerprint: "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])}
}

// newSSHKey checks a public key that somebody has pasted. Without a name it keeps its comment.
func newSSHKey(key, name string) (k sshKey, errs fieldErrors) {
	key, name = strings.TrimSpace(key), strings.Join(strings.Fields(name), " ")
	f := strings.Fields(key)
	switch {
	case strings.Contains(key, "PRIVATE KEY") || strings.HasPrefix(key, "PuTTY-User-Key-File"):
		errs.add("key", errors.New("this is the private key, which nobody else may have: take the public one, from the file that ends in .pub"))
	case key == "":
		errs.add("key", errors.New("paste a public key"))
	case strings.Contains(key, "\n"):
		errs.add("key", errors.New("this is more than one line: add one key at a time"))
	case len(f) < 2 || !installKey.MatchString(f[0]+" "+f[1]):
		errs.add("key", errors.New("this is no public SSH key: one starts with ssh-ed25519 or ssh-rsa"))
	default:
		if _, _, _, _, err := ssh.ParseAuthorizedKey([]byte(f[0] + " " + f[1])); err != nil {
			errs.add("key", errors.New("this public key is not complete, copy it once more"))
		}
		if name == "" {
			name = cmp.Or(strings.Join(f[2:], " "), readKey(f[0]+" "+f[1]).Name)
		}
	}
	line := strings.TrimSpace(strings.Join(append(f[:min(len(f), 2)], name), " "))
	if len(errs) == 0 && (!installKey.MatchString(line) || len(name) > 100) {
		errs.add("name", errors.New("the name takes up to 100 letters, digits and signs, but no quotes or umlauts"))
	}
	return readKey(line), errs
}

func scriptType(text string) string {
	if strings.HasPrefix(text, "#!") {
		return "script"
	}
	return "cloud-init"
}

// check takes only scripts and cloud-configs. Cloud-init knows more, but an #include that does not
// load stops it before it makes the user.
func (s installScript) check(others []installScript) (errs fieldErrors) {
	all := len(s.Text)
	for _, o := range others {
		all += len(o.Text)
		if o.Name == s.Name {
			errs.add("name", errors.New("there is a script with this name already"))
		}
	}
	control := func(r rune) bool { return r < ' ' || r == 0x7f }
	if s.Name == "" || utf8.RuneCountInString(s.Name) > 60 || strings.ContainsFunc(s.Name, control) {
		errs.add("name", errors.New("enter a name of up to 60 characters"))
	}
	first, rest, _ := strings.Cut(s.Text, "\n")
	script, config := shebang.MatchString(first), strings.TrimRight(first, " \t") == "#cloud-config"
	var err error
	switch {
	case len(s.Text) > maxScript:
		err = errors.New("the script is larger than " + ui.Bytes(maxScript))
	case all > maxScripts:
		err = errors.New("all scripts together are larger than " + ui.Bytes(maxScripts))
	case !utf8.ValidString(s.Text) || strings.ContainsFunc(s.Text, func(r rune) bool { return control(r) && r != '\n' && r != '\t' }):
		err = errors.New("this is not plain text: it holds a control character")
	case s.Type == "script" && config:
		err = errors.New("this is a cloud-config: pick cloud-init as its type")
	case s.Type == "script" && !script:
		err = errors.New("the first line has to be #!/bin/sh or another interpreter")
	case s.Type != "script" && script:
		err = errors.New("this is a script: pick Script as its type")
	case s.Type != "script" && !config:
		err = errors.New("the first line has to be #cloud-config")
	case strings.TrimSpace(rest) == "":
		err = errors.New("there is nothing below the first line yet")
	case config:
		err = checkLists(s.Text)
	}
	errs.add("text", err)
	return errs
}

// checkLists: cloud-init adds up the lists of all scripts and ours. What is no list takes their place,
// and the user of the overview would be missing.
func checkLists(config string) error {
	var v map[string]any
	yaml.Unmarshal([]byte(config), &v) // broken: scriptWarning
	for _, key := range []string{"users", "packages", "write_files", "bootcmd", "runcmd"} {
		if value, ok := v[key]; ok {
			if _, ok := value.([]any); !ok {
				return errors.New(key + ": has to be a list, each line of it with a - in front")
			}
		}
	}
	return nil
}

// scriptWarning tells when cloud-init will not be able to read a cloud-config.
func scriptWarning(s string) string {
	if first, _, _ := strings.Cut(s, "\n"); strings.TrimSpace(first) != "#cloud-config" {
		return ""
	}
	var v any
	if err := yaml.Unmarshal([]byte(s), &v); err != nil {
		return "This looks like broken YAML, and cloud-init skips what it cannot read: " + strings.TrimPrefix(err.Error(), "yaml: ")
	}
	if _, ok := v.(map[string]any); !ok {
		return "This cloud-config has no settings like packages: or runcmd:, so cloud-init skips it."
	}
	return ""
}

// forWeb is what the web UI gets: without the hash, with what it shows of the keys and scripts.
func (d installDefaults) forWeb() installDefaults {
	d.Hash, d.Scripts, d.AnswerFiles = "", slices.Clone(d.Scripts), slices.Clone(d.AnswerFiles)
	for i := range d.AnswerFiles {
		d.AnswerFiles[i].Text = "" // it can hold passwords
	}
	for i, s := range d.Scripts {
		d.Scripts[i].Warning = scriptWarning(s.Text)
	}
	for l := range strings.Lines(d.Keys) {
		k := readKey(strings.TrimSpace(l))
		if !slices.ContainsFunc(d.KeyList, func(o sshKey) bool { return o.Fingerprint == k.Fingerprint }) {
			d.KeyList = append(d.KeyList, k)
		}
	}
	return d
}

func loadInstallDefaults(db *sql.DB) (d installDefaults, err error) {
	s, err := getSetting(db, "install_defaults")
	if err != nil || s == "" {
		return d, err
	}
	err = json.Unmarshal([]byte(s), &d)
	d.Saved = d.Hash != ""
	if d.Script != "" {
		d.Scripts, d.Script = []installScript{{ID: "first", Name: "My script", Text: d.Script, Always: true}}, ""
	}
	for i, s := range d.Scripts {
		d.Scripts[i].Type = scriptType(s.Text)
	}
	return d, err
}

func (app *webApp) handleInstallDefaults(w http.ResponseWriter, r *http.Request) {
	d, err := loadInstallDefaults(app.db)
	if err != nil {
		internal(w, err)
		return
	}
	d = d.forWeb()
	d.Zones = savedZones()
	writeJSON(w, d)
}

// changeInstallDefaults saves what change makes of them, one request at a time: each field, key or
// script is saved alone.
func (app *webApp) changeInstallDefaults(w http.ResponseWriter, change func(d *installDefaults) (fieldErrors, error)) {
	app.defaultsMu.Lock()
	defer app.defaultsMu.Unlock()
	d, err := loadInstallDefaults(app.db)
	if err == nil {
		var errs fieldErrors
		if errs, err = change(&d); err == nil && errs.refused(w) {
			return
		}
	}
	if err == nil {
		b, _ := json.Marshal(d)
		err = setSetting(app.db, "install_defaults", string(b))
	}
	if err != nil {
		internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleSaveInstallDefaults: without a password the saved one stays, forget drops it. Keys and
// script stay, they are saved on their own.
func (app *webApp) handleSaveInstallDefaults(w http.ResponseWriter, r *http.Request) {
	var in struct {
		User     string `json:"user"`
		Password string `json:"password"`
		Forget   bool   `json:"forget"`
		Keymap   string `json:"keymap"`
		Zone     string `json:"timezone"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	app.changeInstallDefaults(w, func(d *installDefaults) (errs fieldErrors, err error) {
		if in.User != "" {
			errs.add("user", checkUser(in.User))
		}
		errs.add("password", checkInstallPassword(in.Password))
		if !installMap.MatchString(in.Keymap) {
			errs.add("keymap", errors.New("pick a keyboard layout"))
		}
		errs.add("timezone", checkSavedZone(in.Zone))
		if len(errs) > 0 {
			return errs, nil
		}
		d.User, d.Keymap, d.Zone = in.User, in.Keymap, in.Zone
		if in.Password != "" {
			d.Hash, err = hashInstall(in.Password)
		} else if in.Forget {
			d.Hash = ""
		}
		return nil, err
	})
}

// handleAddKey saves one more SSH key; check: it only answers what the key is, for a single installation.
func (app *webApp) handleAddKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Key   string `json:"key"`
		Name  string `json:"name"`
		Check bool   `json:"check"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	k, errs := newSSHKey(in.Key, in.Name)
	if in.Check {
		if !errs.refused(w) {
			writeJSON(w, k)
		}
		return
	}
	app.changeInstallDefaults(w, func(d *installDefaults) (fieldErrors, error) {
		for _, old := range d.forWeb().KeyList {
			if len(errs) == 0 && old.Fingerprint == k.Fingerprint {
				errs.add("key", errors.New("this key is in the list already, as "+old.Name))
			}
		}
		d.Keys = strings.TrimSpace(d.Keys + "\n" + k.Line)
		return errs, nil
	})
}

func (app *webApp) handleDeleteKey(w http.ResponseWriter, r *http.Request) {
	app.changeInstallDefaults(w, func(d *installDefaults) (fieldErrors, error) {
		var left []string
		for _, k := range d.forWeb().KeyList {
			if k.Fingerprint != r.PathValue("fingerprint") {
				left = append(left, k.Line)
			}
		}
		d.Keys = strings.Join(left, "\n")
		return nil, nil
	})
}

// handleSaveScript adds a post-install script, or changes what the request has of the one with the ID.
func (app *webApp) handleSaveScript(w http.ResponseWriter, r *http.Request) {
	var in json.RawMessage
	if !readJSON(w, r, &in) {
		return
	}
	app.changeInstallDefaults(w, func(d *installDefaults) (errs fieldErrors, _ error) {
		id := r.PathValue("id")
		i := slices.IndexFunc(d.Scripts, func(s installScript) bool { return s.ID == id })
		s := installScript{ID: rand.Text()}
		if i >= 0 {
			s = d.Scripts[i]
		} else if id != "" {
			errs.add("name", errors.New("this script was deleted meanwhile"))
			return errs, nil
		}
		old := s
		if err := json.Unmarshal(in, &s); err != nil {
			errs.add("name", err)
			return errs, nil
		}
		s.ID, s.Name, s.Text = old.ID, strings.TrimSpace(s.Name), strings.ReplaceAll(s.Text, "\r\n", "\n")
		others := slices.DeleteFunc(slices.Clone(d.Scripts), func(o installScript) bool { return o.ID == s.ID })
		if i < 0 {
			d.Scripts = append(d.Scripts, s)
		} else {
			d.Scripts[i] = s
		}
		if s.Name == old.Name && s.Type == old.Type && s.Text == old.Text && i >= 0 {
			return nil, nil // only the switch
		}
		return s.check(others), nil
	})
}

func (app *webApp) handleDeleteScript(w http.ResponseWriter, r *http.Request) {
	app.changeInstallDefaults(w, func(d *installDefaults) (fieldErrors, error) {
		d.Scripts = slices.DeleteFunc(d.Scripts, func(s installScript) bool { return s.ID == r.PathValue("id") })
		return nil, nil
	})
}

func (a *installAnswers) check(o installOffer) (errs fieldErrors) {
	want := func(ok bool, field, text string) {
		if !ok {
			errs.add(field, errors.New(text))
		}
	}
	ip := func(s string) bool {
		i, err := netip.ParseAddr(s)
		return s == "" || err == nil && i.Is4()
	}
	system := o.system(a.Image)
	want(system.ID != "", "image", "pick a system")
	want(slices.ContainsFunc(o.Disks, func(d installDisk) bool { return d.Name == a.Disk }), "disk", "pick a disk")
	if system.Whole {
		*a = installAnswers{ID: a.ID, Confirm: a.Confirm, Image: a.Image, Disk: a.Disk, Hostname: a.Image}
		return errs
	}
	want(installHost.MatchString(a.Hostname), "hostname", "the name of the machine takes only letters, digits and -")
	errs.add("user", checkUser(a.User))
	want(a.Password != "" || o.Defaults.Saved, "password", "enter a password")
	errs.add("password", checkInstallPassword(a.Password))
	var err error
	a.Keys, err = tidyKeys(a.Keys)
	errs.add("keys", err)
	net, err := netip.ParsePrefix(a.Address)
	want(a.Address == "" || err == nil && net.Addr().Is4() && net.Bits() > 0, "address", "the address is not like 192.168.1.20/24")
	want(ip(a.Gateway), "gateway", "the gateway is an address like 192.168.1.1, or empty")
	want(ip(a.DNS), "dns", "the DNS server is an address like 192.168.1.1, or empty")
	want(slices.Contains(o.Zones, a.Timezone), "timezone", "pick a time zone")
	want(slices.Contains(o.Keymaps, a.Keymap), "keymap", "pick a keyboard layout")
	for _, id := range a.Scripts {
		want(slices.ContainsFunc(o.Defaults.Scripts, func(s installScript) bool { return s.ID == id }), "scripts", "one of the scripts was deleted meanwhile, reload this page")
	}
	return errs
}

// expire forgets the runs that are over. The caller holds mu, also for the next two.
func (l *installs) expire() {
	for _, i := range l.runs {
		if i.status.State == "finishing" && time.Now().After(i.until) && !strings.HasPrefix(i.image, ownFile) {
			i.status.State, i.status.Text, i.until = "failed", "No word from the new Windows. Look at the machine.", time.Now().Add(winKept)
		}
	}
	maps.DeleteFunc(l.runs, func(_ string, i *installRun) bool { return time.Now().After(i.until) })
}

// find returns the run of a machine: the one that waits, else the last one. Two that wait are a
// conflict, since anybody in the network can say that they are this machine: then there is none.
func (l *installs) find(mac string) (run *installRun, conflict bool) {
	l.expire()
	waiting := 0
	for _, i := range l.runs {
		if i.offer.MAC != mac {
			continue
		}
		waits := i.status.State == "waiting"
		if waits {
			waiting++
		}
		if run == nil || waits || run.status.State != "waiting" && i.made.After(run.made) {
			run = i
		}
	}
	if waiting > 1 {
		return nil, true
	}
	return run, false
}

// installNow is Quick install on a machine. State is that of installStatus, or starting: the machine has
// booted into it, and it has not come up yet.
type installNow struct {
	State   string `json:"state"`
	Percent int    `json:"percent"`
	Seconds int    `json:"seconds,omitempty"` // since it began to start

	Unattended bool   `json:"unattended,omitempty"` // it is a Windows
	Stops      bool   `json:"stops,omitempty"`      // it installs itself, and has not erased anything yet
	Erases     string `json:"erases,omitempty"`     // then: this disk
	Left       int    `json:"left,omitempty"`       // in so many seconds, 0 = when the image is loaded

	// for the message on every page when it is through
	Hostname string `json:"hostname,omitempty"`
	System   string `json:"system,omitempty"`
	Text     string `json:"text,omitempty"` // why it failed
}

// now returns nil when Quick install is not on this machine, and was not in the last minutes.
func (l *installs) now(mac string) *installNow {
	l.mu.Lock()
	defer l.mu.Unlock()
	run, conflict := l.find(mac)
	switch {
	case conflict:
		return &installNow{State: "conflict"}
	case run != nil:
		s := run.shown()
		n := &installNow{State: s.State, Percent: s.Percent, Hostname: s.Hostname, Text: s.Text, System: run.offer.system(run.image).Label, Unattended: run.offer.Windows != nil, Stops: run.stops()}
		if n.Stops {
			n.System, n.Erases = run.plan.system, run.plan.disk.about()
		}
		if n.Stops && s.State == "auto" {
			n.Left = run.left()
		}
		return n
	}
	return nil
}

// forget drops all runs of a machine that gets deleted, false: one is under way.
func (l *installs) forget(macs []string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.expire()
	for _, i := range l.runs {
		if slices.Contains(macs, i.offer.MAC) && slices.Contains([]string{"keyboard", "answered", "started", "loading", "writing", "finishing"}, i.status.State) {
			return false
		}
	}
	maps.DeleteFunc(l.runs, func(_ string, i *installRun) bool { return slices.Contains(macs, i.offer.MAC) })
	return true
}

// system finds one by its ID, an empty one when it is not there.
func (o installOffer) system(id string) installSystem {
	for _, s := range o.Systems {
		if s.ID == id {
			return s
		}
	}
	return installSystem{}
}

// handleInstaller is where install.sh talks to, always with its token: in the body and not in the
// URL, which the log has.
//   - new=1 and what it knows of the machine: a new run. The answer are the systems, what is saved
//     for every installation, an empty line and the QR code
//   - only the token (and its disks, when they have changed), again and again while it waits: state=waiting, open (somebody has the page
//     in the web UI open), conflict, keyboard, start and the answers, or gone
//     With auto come the seconds left, the disk that it erases, and what the plan does: plan=disk|system|name|user|time zone|keyboard,
//     for a Windows installs=its name
//   - keyboard=1: somebody goes on at the machine. The answers all the same when the web UI was first. In Windows Setup there is
//     nothing to go on with: it waits for the web UI then
//   - start=SYSTEM, hostname, address: the installation starts from the keyboard
//   - erase=1: one that goes by itself asks once more: erase=yes or no
//   - state, percent, text: how the installation goes
//
// There is no login here, so the hash of the saved password and the post-install scripts are given out as
// little as possible: at first only the names of the scripts, the rest at the start of an installation, once for each boot, to a machine that has just booted into Quick
// install. That stops no one who listens in the network, or who pretends to boot such a machine.
func (app *webApp) handleInstaller(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	token := r.PostFormValue("token")
	if !installToken.MatchString(token) {
		http.Error(w, "no token", http.StatusBadRequest)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	l := &app.installs
	mac := parseMAC(r.PostFormValue("mac"))
	var win *Entry
	if token := r.PostFormValue("boot"); token != "" {
		mac, win = app.windowsBoot(token, remoteIP(r))
	}
	boot := app.clients.quickInstallBoot(mac) // it locks, so before the other lock
	if r.PostFormValue("new") != "" {
		app.clients.installerCame(mac)
	}
	var stopped *installRun
	plan := app.clients.takePlan(mac, boot, r.PostFormValue("new") != "")
	if boot != 0 && r.PostForm.Has("disks") {
		app.clients.knowsDisks(mac, readDisks(r))
	}
	done, system := "", installedOS{} // the MAC, at the end
	defer func() {
		if i := stopped; i != nil {
			app.clients.planStopped(i.offer.MAC, i.note)
		}
		if done != "" { // after the other lock
			app.clients.installed(done, system, r.PostFormValue("network") == "late")
		}
	}()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.expire()
	i := l.runs[token]
	if r.PostFormValue("new") != "" {
		offer := readOffer(r)
		if r.PostForm.Has("boot") {
			if err := app.winOffer(r, mac, win, &offer); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
		}
		l.room()
		if i != nil || offer.MAC == "" || len(l.runs) >= maxInstalls {
			http.Error(w, "no MAC, a used token, or too many machines wait", http.StatusServiceUnavailable)
			return
		}
		_, serial, _ := readMachine(r.PostFormValue("machine"))
		code, err := qrcode.Text(app.webURL() + "/install/" + offer.MAC)
		d, err2 := loadInstallDefaults(app.db)
		last, err3 := getSetting(app.db, "installed_last")
		if err := cmp.Or(err, err2, err3, app.addSystems(&offer)); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if offer.Image == "" && offer.system(last).ID != "" {
			offer.Image = last
		}
		i = &installRun{made: time.Now(), plan: plan, serial: serial, until: time.Now().Add(installWaits), offer: offer, token: token, status: installStatus{ID: rand.Text(), State: "waiting"}}
		for _, s := range offer.Systems {
			fmt.Fprintf(w, "system=%s|%s\n", s.ID, s.Label)
			if s.Whole {
				fmt.Fprintf(w, "whole=%s\npage=%s\n", s.ID, s.Page)
				code = "" // its disk is picked at its screen, not on the page of the machine
			}
		}
		always := func(s installScript) bool { return s.Always }
		if boot != 0 && l.gave[offer.MAC] != boot {
			i.hash, i.scripts, i.boot = d.Hash, d.scriptLines(always), boot
			if d.Saved {
				io.WriteString(w, "password=saved\n")
			}
		}
		if plan != nil {
			io.WriteString(w, "auto=1\n"+i.planLines())
		}
		fmt.Fprintf(w, "image=%s\nuser=%s\nkeymap=%s\ntimezone=%s\n", offer.Image, d.User, d.Keymap, d.Zone)
		for _, s := range d.Scripts {
			if s.Always {
				fmt.Fprintf(w, "script=%s\n", s.consoleName())
			}
		}
		fmt.Fprintf(w, "%s\n%s", keyLines(d.Keys), code)
		l.runs[token] = i
		app.upd.ev.send("machine", nil)
		return
	}
	if i == nil {
		io.WriteString(w, "state=gone\n")
		return
	}
	s := &i.status
	before, percent, still := s.State, s.Percent, i.still
	start := func() {
		io.WriteString(w, "state=start\n"+i.answers)
		s.State, i.answers, i.until = "started", "", time.Now().Add(i.kept())
	}
	switch state := r.PostFormValue("state"); {
	case r.PostForm.Has("erase"):
		io.WriteString(w, i.mayErase())
	case s.State == "answered":
		start()
	case s.State == "waiting" && r.PostFormValue("keyboard") != "":
		if i.plan != nil {
			i.note, stopped = "somebody pressed a key at the machine", i
			i.plan.stop(i.note)
			i.plan = nil
		}
		if i.offer.Windows != nil {
			i.until = time.Now().Add(installWaits)
			fmt.Fprintf(w, "state=waiting\nnote=Not by itself: %s\n", i.note)
			break
		}
		s.State, i.until, i.password = "keyboard", time.Now().Add(installKept), ""
	case s.State == "keyboard" && r.PostFormValue("start") != "":
		i.image, i.until = r.PostFormValue("start"), time.Now().Add(installKept)
		s.State, s.Hostname, s.Address = "started", r.PostFormValue("hostname"), r.PostFormValue("address")
		io.WriteString(w, "state=started\n")
		if i.hash+i.scripts != "" && !i.offer.system(i.image).Whole && l.gave[i.offer.MAC] != i.boot {
			slog.Info("quick install: the saved password (its hash) and scripts go to a machine", "mac", i.offer.MAC, "ip", remoteIP(r),
				"password", i.hash != "", "scripts", strings.Count(i.scripts, "\n"))
			fmt.Fprintf(w, "hash=%s\n%s", i.hash, i.scripts)
			l.gave[i.offer.MAC], i.hash, i.scripts = i.boot, "", ""
		}
	case s.State == "keyboard":
		i.until = time.Now().Add(installKept)
		io.WriteString(w, "state=keyboard\n")
	case s.State == "waiting":
		if r.PostForm.Has("disks") { // others than before: nobody confirms what is not on the page
			i.offer.Disks, s.ID, i.still = readDisks(r), rand.Text(), time.Now()
		}
		if i.still.IsZero() { // from now on somebody can read there that a key stops it
			i.still = time.Now()
		}
		i.until = time.Now().Add(installWaits)
		state = "waiting"
		if _, conflict := l.find(i.offer.MAC); conflict {
			state = "conflict"
			if i.plan != nil {
				i.plan, i.note, stopped = nil, "two installers say that they are this machine", i
			}
		} else if i.plan != nil && i.plan.stopped() != "" { // the machine knows it already
			i.note, i.plan = i.plan.stopped(), nil
		} else if i.plan != nil && time.Since(i.still) < planSettles {
			state = "auto"
		} else if i.plan != nil {
			if err := app.startPlan(i); err == nil {
				start()
				break
			} else {
				i.plan, i.note, stopped = nil, err.Error(), i
			}
		} else if time.Since(i.asked) < installWaits {
			state = "open"
		}
		fmt.Fprintf(w, "state=%s\n", state)
		if state == "auto" {
			io.WriteString(w, i.planLines())
		}
		if i.note != "" {
			fmt.Fprintf(w, "note=Not by itself: %s\n", i.note)
		}
	case state == "password" && i.secret != "":
		io.WriteString(w, passwordScript(i.offer.Windows.url, token, i.secret))
		return
	case (slices.Contains([]string{"started", "loading", "writing", "finishing"}, s.State) || i.offer.Windows != nil && s.State == "failed") && slices.Contains([]string{"loading", "writing", "done", "failed"}, state):
		n, _ := strconv.Atoi(r.PostFormValue("percent"))
		s.State, s.Percent, s.Text, i.until = state, min(max(n, 0), 100), fromHex(r, "text"), time.Now().Add(i.kept())
		if state == "done" {
			i.secret, i.until = "", time.Now().Add(installKept) // the web UI shows the password that long
			done, system = i.offer.MAC, installedOS{System: plainText(i.offer.system(i.image).Label, 64), Hostname: plainText(s.Hostname, 64)}
			for name := range strings.Lines(fromHex(r, "scripts")) {
				system.Scripts, system.Token = append(system.Scripts, plainText(name, 64)), sha(token)
			}
		}
		if i.plan != nil && (state == "done" || state == "failed") {
			i.until = time.Now().Add(passwordLives)
		}
		if state == "done" && i.offer.Windows == nil && i.offer.system(i.image).ID != "" {
			if err := setSetting(app.db, "installed_last", i.image); err != nil {
				slog.Error("quick install", "err", err)
			}
		}
	default:
		io.WriteString(w, "state=gone\n")
	}
	if s.State != before || s.Percent != percent || i.still != still {
		app.upd.ev.send("machine", nil)
	}
}

// kept is how long a run lives without a word from its machine.
func (i *installRun) kept() time.Duration {
	if i.offer.Windows != nil {
		return winKept
	}
	return installKept
}

// scriptLines passes the scripts on, a line each: install.sh puts them into the mail that cloud-init reads.
func (d installDefaults) scriptLines(on func(s installScript) bool) (lines string) {
	for _, s := range d.Scripts {
		if on(s) {
			lines += "script=" + base64.StdEncoding.EncodeToString([]byte(s.Text)) + " " + s.consoleName() + "\n"
		}
	}
	return lines
}

func (s installScript) consoleName() string {
	return strings.Map(func(r rune) rune {
		if r > '~' {
			return '?' // the console has no other signs
		}
		return r
	}, s.Name)
}

func keyLines(keys string) (s string) {
	for k := range strings.Lines(keys) {
		s += "key=" + strings.TrimSpace(k) + "\n"
	}
	return s
}

// fromHex reads a value that can hold anything.
func fromHex(r *http.Request, name string) string {
	b, _ := hex.DecodeString(r.PostFormValue(name))
	return strings.ToValidUTF8(string(b), "")
}

func readOffer(r *http.Request) installOffer {
	o := installOffer{MAC: parseMAC(r.PostFormValue("mac")), Image: r.PostFormValue("image"), Address: r.PostFormValue("address"),
		Gateway: r.PostFormValue("gateway"), DNS: r.PostFormValue("dns"), Disks: readDisks(r),
		Keymaps: strings.Fields(r.PostFormValue("keymaps")), Zones: strings.Fields(r.PostFormValue("zones"))}
	o.Machine, _, _ = readMachine(r.PostFormValue("machine"))
	return o
}

func readDisks(r *http.Request) []installDisk {
	disks := []installDisk{}
	for line := range strings.Lines(fromHex(r, "disks")) {
		line = strings.TrimSuffix(line, "\n")
		if has, ok := strings.CutPrefix(line, "\t"); ok { // on the disk before
			if n := len(disks); n > 0 {
				disks[n-1].Has = append(disks[n-1].Has, has)
			}
		} else if d, ok := readDisk(line); ok {
			d.Has = []string{}
			disks = append(disks, d)
		}
	}
	return disks
}

// handleInstallStatus tells the web UI how far the machine is; offer=1: also what it offers.
func (app *webApp) handleInstallStatus(w http.ResponseWriter, r *http.Request) {
	l := &app.installs
	l.mu.Lock()
	defer l.mu.Unlock()
	i, conflict := l.find(parseMAC(r.PathValue("mac")))
	if i == nil {
		writeJSON(w, installStatus{State: map[bool]string{false: "none", true: "conflict"}[conflict]})
		return
	}
	i.asked = time.Now()
	s := i.shown()
	if s.State != "done" {
		s.User = ""
	} else {
		s.Password, s.Page = i.password, i.offer.system(i.image).Page
	}
	if r.URL.Query().Has("offer") {
		if err := app.fillOffer(i); err != nil {
			internal(w, err)
			return
		}
		o := i.offer
		o.Defaults = o.Defaults.forWeb()
		if s.State == "waiting" {
			o.Password = i.password
		}
		s.Offer = &o
	}
	writeJSON(w, s)
}

// fillOffer adds what the server knows: the systems, what is saved, a random password if none is.
func (app *webApp) fillOffer(i *installRun) error {
	d, err := loadInstallDefaults(app.db)
	d = d.of(i.offer.Windows)
	i.offer.Defaults = d
	if err == nil && !d.Saved && i.password == "" && i.status.State == "waiting" {
		i.password, err = app.randomPassword()
	}
	return cmp.Or(err, app.addSystems(&i.offer))
}

// of returns those for a Linux, or for that Windows.
func (d installDefaults) of(win *winInstall) installDefaults {
	if win == nil {
		return d
	}
	d = installDefaults{User: d.Windows.User, Keymap: d.Windows.Keymap, Zone: d.Windows.Zone, AnswerFiles: d.AnswerFiles} // the hash is one for Linux
	if win.Server {
		d.User = "Administrator"
	}
	return d
}

// addSystems lists the systems that are picked and downloaded.
func (app *webApp) addSystems(o *installOffer) error {
	if o.Windows != nil {
		return nil
	}
	states, err := loadStates(app.db)
	o.Systems = []installSystem{}
	if e := app.upd.entry("quick-install"); e != nil {
		alone := slices.ContainsFunc(e.Options, func(s Option) bool { return s.Entry != "" && s.Args == "install.image="+o.Image })
		for _, s := range e.picked(states[e.ID].Picked) {
			if s.File == "" || !e.has(app.about.Data, s.File) || (s.Entry != "") != alone || alone && s.Args != "install.image="+o.Image {
				continue
			}
			o.Systems = append(o.Systems, installSystem{strings.TrimPrefix(s.Args, "install.image="), s.Name, s.whole(), s.Page})
		}
	}
	return err
}

func (app *webApp) handleInstallAnswers(w http.ResponseWriter, r *http.Request) {
	var a installAnswers
	if !readJSON(w, r, &a) {
		return
	}
	l := &app.installs
	l.mu.Lock()
	defer l.mu.Unlock()
	i, conflict := l.find(parseMAC(r.PathValue("mac")))
	switch {
	case conflict:
		problem(w, http.StatusConflict, "two installers say that they are this machine, so neither gets answers")
		return
	case i == nil:
		problem(w, http.StatusNotFound, "the installer does not wait on this machine any more")
		return
	case i.status.ID != a.ID:
		problem(w, http.StatusConflict, "the installer was started again, or the machine has other disks now: check the answers once more")
		return
	case i.status.State == "keyboard":
		problem(w, http.StatusConflict, "somebody goes on at the machine itself")
		return
	case i.status.State != "waiting":
		problem(w, http.StatusConflict, "this installation has started already")
		return
	}
	if err := app.fillOffer(i); err != nil {
		internal(w, err)
		return
	}
	check := a.check
	if i.offer.Windows != nil {
		check = a.checkWindows
	}
	if check(i.offer).refused(w) {
		return
	}
	if a.Confirm {
		if i.plan != nil { // somebody was faster
			i.plan.start()
			i.plan = nil
		}
		if err := i.give(a); err != nil {
			internal(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// give puts the checked answers where the machine gets them.
func (i *installRun) give(a installAnswers) error {
	hash := i.offer.Defaults.Hash
	if i.offer.system(a.Image).Whole {
		hash = ""
	}
	if a.Password != "" && i.offer.Windows == nil {
		var err error
		if hash, err = hashInstall(a.Password); err != nil {
			return err
		}
	}
	if a.Password != i.password {
		i.password = ""
	}
	ticked := func(s installScript) bool { return slices.Contains(a.Scripts, s.ID) }
	i.answers = fmt.Sprintf("image=%s\ndisk=%s\nhostname=%s\nuser=%s\nhash=%s\naddress=%s\ngateway=%s\ndns=%s\ntimezone=%s\nkeymap=%s\n%s%s",
		a.Image, a.Disk, a.Hostname, a.User, hash, a.Address, a.Gateway, a.DNS, a.Timezone, a.Keymap, i.offer.Defaults.scriptLines(ticked), keyLines(a.Keys))
	if win := i.offer.Windows; win != nil {
		var err error
		if own := i.offer.Defaults.answerFile(a.Image); own != nil {
			i.answers, a.Hostname, a.User, a.Password = own.Text, own.Name, "", ""
		} else if i.answers, err = a.answerFile(win, i.token); err != nil {
			return err
		}
	}
	if i.offer.Windows != nil {
		i.secret = a.Password
	}
	i.image = a.Image
	i.status = installStatus{ID: a.ID, State: "answered", Hostname: a.Hostname, Address: a.Address, User: a.User}
	i.until = time.Now().Add(installKept)
	return nil
}
