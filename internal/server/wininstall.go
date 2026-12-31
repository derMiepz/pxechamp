package server

import (
	"cmp"
	"crypto/rand"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"text/template"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/wubbl0rz/pxechamp/internal/wim"
)

// Windows Unattended: our program in WinPE (watcher/windows/install.go) talks to handleInstaller like install.sh does.
// When somebody has answered in the web UI, it starts Windows Setup with an answer file. That one holds the password: it
// goes to the machine once, never to the share.

// unattended is that choice of a Windows, and the folder of its files: they have the same names, because with UEFI wimboot
// takes the name of a file from its URL.
const unattended = "unattended"

const (
	winKept   = time.Hour        // after the last word of Setup, which says how far it is every 3 seconds
	winStarts = 90 * time.Minute // from a restart until the new Windows says that it is there, mostly 10. 47 on a busy host
)

// winInstall is what the answer file needs of the medium and the machine.
type winInstall struct {
	Server    bool              `json:"server"`
	Keymap    string            `json:"keymap,omitempty"` // of its language, when all of them have the same and that is not English
	languages map[string]string // of its images, by name
	uefi      bool
	old       bool   // before 24H2, with drivers.xml
	oldTrial  bool   // an evaluation before 24H2: with an empty key its setup finds no licence terms
	url       string // of PXEChamp, as the machine reaches it
}

// winKeyboards: the language for formats, and the layout as Windows has it by default for that language
// (learn.microsoft.com, "Default input profiles"). Where the letters are not Latin ones, the US layout comes first: the
// user and the password need it.
var winKeyboards = map[string][2]string{
	"us": {"en-US", "0409:00000409"}, "gb": {"en-GB", "0809:00000809"}, "de": {"de-DE", "0407:00000407"}, "ch": {"de-CH", "0807:00000807"},
	"fr": {"fr-FR", "040c:0000040c"}, "be": {"fr-BE", "080c:0000080c"}, "es": {"es-ES", "0c0a:0000040a"}, "latam": {"es-MX", "080a:0000080a"},
	"it": {"it-IT", "0410:00000410"}, "pt": {"pt-PT", "0816:00000816"}, "br": {"pt-BR", "0416:00000416"}, "nl": {"nl-NL", "0413:00020409"},
	"dk": {"da-DK", "0406:00000406"}, "no": {"nb-NO", "0414:00000414"}, "se": {"sv-SE", "041d:0000041d"}, "fi": {"fi-FI", "040b:0000040b"},
	"pl": {"pl-PL", "0415:00000415"}, "cz": {"cs-CZ", "0405:00000405"}, "sk": {"sk-SK", "041b:0000041b"}, "hu": {"hu-HU", "040e:0000040e"},
	"si": {"sl-SI", "0424:00000424"}, "hr": {"hr-HR", "041a:0000041a"}, "ro": {"ro-RO", "0418:00010418"}, "tr": {"tr-TR", "041f:0000041f"},
	"ee": {"et-EE", "0425:00000425"}, "lt": {"lt-LT", "0427:00010427"}, "lv": {"lv-LV", "0426:00020426"}, "rs": {"sr-Latn-RS", "241a:0000081a"},
	"ca": {"fr-CA", "0c0c:00001009"}, "bg": {"bg-BG", "0409:00000409;0402:00030402"}, "gr": {"el-GR", "0409:00000409;0408:00000408"},
	"ru": {"ru-RU", "0409:00000409;0419:00000419"}, "ua": {"uk-UA", "0409:00000409;0422:00020422"}, "il": {"he-IL", "0409:00000409;040d:0002040d"},
	"sa": {"ar-SA", "0409:00000409;0401:00000401"}, "th": {"th-TH", "0409:00000409;041e:0000041e"},
	"jp": {"ja-JP", "0411:{03B5835F-F03C-411B-9CE2-AA23E1171E36}{A76C93D9-5523-4E90-AAFA-4DB112F9AC76}"},
	"kr": {"ko-KR", "0412:{A028AE76-01B1-46C2-99C4-ACD9858AE02F}{B5FE1F02-D5F2-4445-9C03-C568F23C99A1}"},
	"cn": {"zh-CN", "0804:{81D4E9C9-1D3B-41BC-9E6C-4B40BF79E35E}{FA550B04-5AD7-411F-A5AC-CA038EC515D7}"},
	"tw": {"zh-TW", "0404:{B115690A-EA02-48D5-A231-E3578D2FDF80}{B2F9C502-1742-11D4-9790-0080C882687E}"},
}

// winZones are the time zones by their usual name.
var winZones = sync.OnceValue(func() map[string]string {
	zones := map[string]string{}
	for line := range strings.Lines(string(embedded("windows/zones"))) {
		name, list, _ := strings.Cut(strings.TrimSpace(line), "|")
		for _, z := range strings.Fields(list) {
			zones[z] = name
		}
	}
	return zones
})

var (
	winHost = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,13}[a-zA-Z0-9])?$`) // NetBIOS
	winUser = regexp.MustCompile(`^[A-Za-z0-9_-]([A-Za-z0-9_. -]{0,18}[A-Za-z0-9_-])?$`)
	winTake = regexp.MustCompile(`(?i)^(administrator|guest|defaultaccount|wdagutilityaccount|system|none)$`)
)

// systems returns what there is to install in w. The questions for a desktop Windows and a server differ, so
// of an ISO that has both only the kind of the first one.
func (win *winInstall) systems(w *wim.WIM) (list []installSystem) {
	win.languages = map[string]string{}
	for _, i := range w.Images {
		server := strings.HasPrefix(i.Type, "Server")
		if i.Type != "Client" && !server || len(list) > 0 && server != win.Server {
			continue
		}
		win.Server = server
		win.oldTrial = strings.HasSuffix(i.Edition, "Eval") && i.Build < win24H2
		if win.languages[i.Name] == "" {
			win.languages[i.Name] = i.Language
		}
		list = append(list, installSystem{ID: i.Name, Label: cmp.Or(i.Display, i.Name)})
	}
	return list
}

// winOffer completes the offer of a machine that says it is in Windows Setup. e: what it shall install.
func (app *webApp) winOffer(r *http.Request, mac string, e *Entry, o *installOffer) error {
	if e == nil {
		return errors.New("this machine has not started Windows Unattended")
	}
	if err := app.winSystems(e, o); err != nil {
		return err
	}
	o.MAC, o.Windows.uefi, o.Windows.url = mac, r.PostFormValue("firmware") == "uefi", app.net.Load().base
	return nil
}

// winSystems offers the editions of a Windows.
func (app *webApp) winSystems(e *Entry, o *installOffer) error {
	m, err := app.share.medium(e.shareName(app.about.Data))
	if err != nil {
		return err
	}
	w, err := readInstallWIM(m)
	if err != nil {
		return err
	}
	win := &winInstall{old: oldWindows(app.windowsBuild(e))}
	o.Windows, o.Image, o.Systems = win, "", nil
	o.Systems = win.systems(w)
	for _, i := range w.Images {
		if o.Image == "" && e.iso == nil && (i.Name == e.Name || i.Type == "Server") { // with a desktop. The label is translated: "Windows 11 Professionnel"
			o.Image = i.Name
		}
	}
	if len(o.Systems) == 0 {
		return errors.New("there is no Windows in its install file")
	}
	for k, v := range winKeyboards {
		other := func(s installSystem) bool { return !strings.EqualFold(v[0], win.languages[s.ID]) }
		if k != "us" && !slices.ContainsFunc(o.Systems, other) {
			win.Keymap = k
		}
	}
	if o.Image == "" && (e.iso == nil || len(o.Systems) == 1) { // of several in an ISO somebody picks one
		o.Image = o.Systems[0].ID
	}
	o.Keymaps = slices.Sorted(maps.Keys(winKeyboards))
	o.Zones = slices.Sorted(maps.Keys(winZones()))
	return nil
}

// windowsDefaults are the answers for every Windows Unattended, "" = none. Windows could not use a hash, so there is no password.
type windowsDefaults struct {
	User   string `json:"user"`
	Keymap string `json:"keymap"`
	Zone   string `json:"timezone"`
}

func (app *webApp) handleSaveWindowsDefaults(w http.ResponseWriter, r *http.Request) {
	var in windowsDefaults
	if !readJSON(w, r, &in) {
		return
	}
	app.changeInstallDefaults(w, func(d *installDefaults) (errs fieldErrors, err error) {
		if in.User != "" {
			errs.add("user", checkWinUser(in.User))
		}
		if in.Keymap != "" && winKeyboards[in.Keymap][0] == "" {
			errs.add("keymap", errors.New("pick a keyboard layout"))
		}
		errs.add("timezone", checkSavedZone(in.Zone))
		d.Windows = in
		return errs, nil
	})
}

func checkWinUser(name string) error {
	if !winUser.MatchString(name) {
		return errors.New("the user takes up to 20 letters, digits, spaces, _ and -")
	}
	if winTake.MatchString(name) {
		return errors.New("Windows uses this name itself, take another one")
	}
	return nil
}

// checkWindows is check for a Windows. Keys, network and scripts are not there yet.
func (a *installAnswers) checkWindows(o installOffer) (errs fieldErrors) {
	want := func(ok bool, field, text string) {
		if !ok {
			errs.add(field, errors.New(text))
		}
	}
	if own := o.Defaults.answerFile(a.Image); own != nil {
		for _, d := range own.Disks {
			want(slices.ContainsFunc(o.Disks, func(o installDisk) bool { return o.Name == d }), "image", "this answer file is for "+d+", which the machine does not have")
		}
		want(a.Disk == strings.Join(own.Disks, ", "), "image", "this answer file was changed meanwhile, reload this page")
		return errs
	}
	want(slices.ContainsFunc(o.Systems, func(s installSystem) bool { return s.ID == a.Image }), "image", "pick a system")
	want(slices.ContainsFunc(o.Disks, func(d installDisk) bool { return d.Name == a.Disk }), "disk", "pick a disk")
	want(winHost.MatchString(a.Hostname) && strings.Trim(a.Hostname, "0123456789") != "", "hostname", "the name of the machine takes up to 15 letters, digits and -, and not only digits")
	if o.Windows.Server {
		want(a.User == "Administrator", "user", "the user of Windows Server is Administrator")
	} else {
		errs.add("user", checkWinUser(a.User))
		want(!strings.EqualFold(a.User, a.Hostname), "user", "the machine has this name, take another one")
	}
	want(a.Password != "", "password", "enter a password")
	errs.add("password", checkInstallPassword(a.Password))
	if o.Windows.Server && a.Password != "" {
		want(complexPassword(a.Password), "password", "Windows Server wants three of these in it: capital letters, small letters, digits, signs")
	}
	want(winZones()[a.Timezone] != "", "timezone", "pick a time zone")
	want(winKeyboards[a.Keymap][0] != "", "keymap", "pick a keyboard layout")
	return errs
}

// complexPassword: the policy of a Windows Server, else its setup stops at the end.
func complexPassword(p string) bool {
	kinds := map[string]bool{}
	for _, r := range p {
		switch {
		case unicode.IsUpper(r):
			kinds["upper"] = true
		case unicode.IsLower(r):
			kinds["lower"] = true
		case unicode.IsDigit(r):
			kinds["digit"] = true
		default:
			kinds["sign"] = true
		}
	}
	return len(p) >= 6 && len(kinds) >= 3
}

// firstLogon runs once, at the automatic sign-in: Windows keeps the password of the answer file in its files, also after it
// has deleted it. So that is a random one, and the real one comes with passwordScript. Without PXEChamp the user types one.
// Windows runs these from RunOnce: Windows 10 leaves out a command of more than 260 characters.
var firstLogon = []string{
	`cmd /c del %windir%\Panther\unattend*.xml`,
	`reg add "` + winLogon + `" /v AutoAdminLogon /d 0 /f`, // else it signs in once more
	`reg delete "` + winLogon + `" /v AutoLogonCount /f`,
	`powershell -NoProfile "for($i=0;$i -lt 60;$i++){try{iex(irm URL/client/install -Method Post -Body 'token=TOKEN&state=password');exit}catch{sleep 5}};net user $env:USERNAME *"`,
}

const winLogon = `HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Winlogon`

// passwordScript sets the password in the new Windows, and says that it is there. The account is the one that has signed in: the
// answer file calls that of a server Administrator in every language (learn.microsoft.com, AutoLogon, Username), but a French
// Windows has it as Administrateur.
func passwordScript(url, token, password string) string {
	return "$ErrorActionPreference='Stop'\n" +
		"$p=[Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('" + base64.StdEncoding.EncodeToString([]byte(password)) + "'))\n" +
		"Set-LocalUser $env:USERNAME -Password (ConvertTo-SecureString $p -AsPlainText -Force)\n" +
		"irm " + url + "/client/install -Method Post -Body 'token=" + token + "&state=done'\n"
}

// answerFile makes the answer file. token: with it the new Windows asks for its password, and says that it is there.
func (a *installAnswers) answerFile(w *winInstall, token string) (string, error) {
	t := template.New("unattend.xml").Funcs(template.FuncMap{
		"next": func(i int) int { return i + 1 },
		"x": func(s string) string {
			var b strings.Builder
			xml.EscapeText(&b, []byte(s))
			return b.String()
		},
		"secret": func(password, element string) string { // as Windows System Image Manager hides it: anybody can read it
			var b []byte
			for _, u := range utf16.Encode([]rune(password + element)) {
				b = append(b, byte(u), byte(u>>8))
			}
			return base64.StdEncoding.EncodeToString(b)
		},
	})
	var b strings.Builder
	var first []string
	for _, c := range firstLogon {
		first = append(first, strings.NewReplacer("TOKEN", token, "URL", w.url).Replace(c))
	}
	err := template.Must(t.Parse(string(embedded("windows/unattend.xml")))).Execute(&b, map[string]any{
		"Language": w.languages[a.Image], "Locale": winKeyboards[a.Keymap][0], "Keyboard": winKeyboards[a.Keymap][1], "Timezone": winZones()[a.Timezone],
		"UEFI": w.uefi, "Drivers": w.old, "OldTrial": w.oldTrial, "Server": w.Server, "Disk": strings.TrimPrefix(a.Disk, "Disk "), "Image": a.Image, "Hostname": a.Hostname,
		"User": a.User, "Password": rand.Text() + "-a1", "FirstLogon": first,
	})
	return strings.ReplaceAll(b.String(), "\n", "\r\n"), err
}

// windowsBoot returns the machine that has started Windows Unattended with this token, and the Windows.
func (app *webApp) windowsBoot(token, ip string) (mac string, e *Entry) {
	cs := app.clients
	cs.mu.Lock()
	defer cs.mu.Unlock()
	for _, c := range cs.byMAC {
		if c.pass != nil && c.pass.Unattended != "" && c.pass.Sent && c.pass.Token == token && c.IP == ip && c.restart == "" {
			return c.MAC, app.upd.entry(c.pass.Unattended)
		}
	}
	return "", nil
}

// cutOff ends Windows Unattended on a machine that was rebooted in the web UI: nothing on its disk will start.
func (l *installs) cutOff(mac string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	maps.DeleteFunc(l.runs, func(_ string, i *installRun) bool {
		return i.offer.MAC == mac && i.offer.Windows != nil && !slices.Contains([]string{"done", "failed"}, i.status.State)
	})
}

// restarted: a machine is in the menu again. When Windows has just been copied to it, it starts from its disk now.
func (l *installs) restarted(mac string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if i, _ := l.find(mac); i != nil && i.offer.Windows != nil && slices.Contains([]string{"started", "writing", "finishing"}, i.status.State) {
		i.status.State, i.status.Percent, i.until = "finishing", 0, time.Now().Add(winStarts)
	}
}
