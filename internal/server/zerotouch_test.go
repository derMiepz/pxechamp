package server

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The disk of a plan: found again for sure, or nothing gets erased.
func TestPlanDisk(t *testing.T) {
	ssd := installDisk{"sda", 500e9, "Samsung SSD 860 sata", "S3Z1", nil, []string{"0025385601B41C2D"}}
	big := installDisk{"sdb", 4000e9, "WDC WD40EFRX sata", "WD-1", nil, nil}
	of := func(model string) installDisk {
		return installDisk{Name: "x", Size: 34359738368, Model: model, Serial: "drive-scsi0"}
	}
	stick := installDisk{"sdc", 32e9, "SanDisk Ultra usb", "4C53", nil, nil}
	with := func(d installDisk, f func(*installDisk)) installDisk { f(&d); return d }
	name := func(d installDisk, n string) installDisk { return with(d, func(d *installDisk) { d.Name = n }) }
	blank := func(d installDisk) installDisk { return with(d, func(d *installDisk) { d.Serial = "" }) }
	windows := installDisk{"Disk 1", 500e9, "ATA Samsung SSD 860 EVO 500GB", "0025_3856_01B4_1C2D.", nil, nil}
	vda, vdb := installDisk{"vda", 10e9, "virtio", "", nil, nil}, installDisk{"vdb", 20e9, "virtio", "", nil, nil}
	for i, c := range []struct {
		known []installDisk // the first one is picked
		now   []installDisk
		want  string // a name, or a part of the reason
	}{
		{[]installDisk{ssd, big}, []installDisk{name(big, "sda"), name(ssd, "sdb")}, "sdb"},
		{[]installDisk{ssd}, []installDisk{ssd, big, stick}, "sda"},
		{[]installDisk{ssd}, []installDisk{big}, "is not there"},
		{[]installDisk{ssd}, []installDisk{with(ssd, func(d *installDisk) { d.Serial = "S999" })}, "another serial number"}, // a new one of the same kind
		{[]installDisk{ssd}, []installDisk{with(ssd, func(d *installDisk) { d.Size++ })}, "is not there"},
		{[]installDisk{ssd}, []installDisk{with(ssd, func(d *installDisk) { d.Model = "Seagate sata" })}, "is not there"},
		{[]installDisk{with(ssd, func(d *installDisk) { d.Serial = windows.Serial })}, []installDisk{with(windows, func(d *installDisk) { d.Serial = "0025_3856_01B4_FFFF." })}, "another serial number"},
		{[]installDisk{ssd}, []installDisk{ssd, name(ssd, "sdb")}, "two disks look"},
		{[]installDisk{ssd}, []installDisk{with(ssd, func(d *installDisk) { d.Model = "Samsung SSD 860 usb" })}, "is not there"},
		{[]installDisk{ssd, big}, []installDisk{windows, name(big, "Disk 0")}, "Disk 1"},
		{[]installDisk{ssd, big, stick}, []installDisk{windows, name(big, "Disk 0")}, "Disk 1"}, // Windows shows no USB disks
		{[]installDisk{ssd}, []installDisk{windows, big}, "Disk 1"},                             // one that was added
		{[]installDisk{ssd}, []installDisk{windows, name(windows, "Disk 2")}, "two disks look"},
		{[]installDisk{vda, vdb}, []installDisk{name(vdb, "vda"), name(vda, "vdb")}, "vdb"},
		{[]installDisk{vda, vdb}, []installDisk{vda}, "other disks now"},
		{[]installDisk{vda}, []installDisk{vdb}, "is not there"},
		{[]installDisk{blank(ssd)}, []installDisk{ssd}, "another serial number"},
		{[]installDisk{ssd}, nil, "is not there"},
		// Windows writes the vendor before the model
		{[]installDisk{of("virtio")}, []installDisk{of("Red Hat VirtIO")}, "x"},
		{[]installDisk{of("QEMU HARDDISK")}, []installDisk{of("QEMU QEMU HARDDISK")}, "x"},
		{[]installDisk{of("ST600MM0006 sas")}, []installDisk{of("SEAGATE ST600MM0006")}, "x"},
		{[]installDisk{of("ST600MM0006 sas")}, []installDisk{of("SEAGATE ST900MM0006")}, "is not there"},
		{[]installDisk{ssd}, []installDisk{blank(ssd), with(big, func(d *installDisk) { d.Serial = ssd.Serial })}, "another serial number"}, // the number is on another disk
		{[]installDisk{ssd}, []installDisk{blank(ssd)}, "another serial number"},
		{[]installDisk{ssd, big}, []installDisk{with(windows, func(d *installDisk) { d.Serial = "0025_3856_01B4_FFFF." }), name(big, "Disk 0")}, "another serial number"}, // Windows, another SSD of this model
		{[]installDisk{with(ssd, func(d *installDisk) { d.IDs = nil }), big}, []installDisk{windows, name(big, "Disk 0")}, "another serial number"},                       // nobody can say that it is this one
	} {
		p := &plan{disks: c.known, disk: c.known[0]}
		got, err := p.find(c.now)
		if err != nil {
			got = err.Error()
		}
		if err == nil && got != c.want || err != nil && (!strings.Contains(got, c.want) || c.want == "sda") {
			t.Errorf("%d: %q, want %q", i, got, c.want)
		}
	}
	for s, want := range map[string]string{"": "", "0000000000": "", "0123456789ABCDEF": "", "none": "", "ab": "", " s3z1nb0k ": "S3Z1NB0K"} {
		if got := diskSerial(installDisk{Serial: s}); got != want {
			t.Errorf("serial number %q: %q", s, got)
		}
	}
	for _, c := range []struct {
		model, serial string
		disk          installDisk
		ok            bool
	}{{"", "", vda, false}, {"Lenovo M720q", "", vda, false}, {"", "PC1", vda, true}, {"", "", ssd, true}} {
		m := &client{Model: c.model, Serial: c.serial, profile: profile{Disks: &knownDisks{0, []installDisk{c.disk}}}}
		if bad := m.pickable()[0].Bad; (bad == "") != c.ok {
			t.Errorf("machine %q %q, disk %q: %q", c.model, c.serial, c.disk.Serial, bad)
		}
	}
	twins := &client{Serial: "PC1", profile: profile{Disks: &knownDisks{0, []installDisk{blank(ssd), name(blank(ssd), "sdb"), big, stick}}}}
	for i, bad := range []string{"looks the same", "looks the same", "", "USB"} {
		if got := twins.pickable()[i].Bad; (got == "") != (bad == "") || !strings.Contains(got, bad) {
			t.Errorf("disk %d: %q", i, got)
		}
	}
}

const (
	planPath = "/api/install/plans"
	disk1    = "20000000000|Samsung sata|S1AA"
	disk2    = "40000000000|WDC sata|WD22"
)

// firmware is what iPXE tells: a model and a serial number.
func firmware(serial string) string {
	h := func(s string) string { return hex.EncodeToString([]byte(s)) }
	return "&smbios=" + h("LENOVO") + ".." + h("ThinkCentre M720q") + ".." + h(serial) + "..."
}

func planBody(confirm bool, machines ...[3]string) string {
	var list []string
	for _, m := range machines {
		list = append(list, fmt.Sprintf(`{"mac":%q,"hostname":%q,"disk":%q}`, m[0], m[1], m[2]))
	}
	return fmt.Sprintf(`{"confirm":%v,"next":"quick-install","image":"debian-13","user":"champ","timezone":"Europe/Berlin","keymap":"de","machines":[%s]}`, confirm, strings.Join(list, ","))
}

func (ts *testApp) setZeroTouch(t *testing.T, c *http.Client, on bool) {
	t.Helper()
	ts.want(t, c, "PUT", "/api/settings", fmt.Sprintf(`{"update_time":"04:00","menu_timeout":5,"zero_touch":%v}`, on), 204, "")
}

// newPlanApp has a machine with two known disks, and an installer that waits for nothing.
func newPlanApp(t *testing.T) (*testApp, *http.Client) {
	settles := planSettles
	planSettles = 0
	t.Cleanup(func() { planSettles = settles })
	ts, c := newInstallApp(t)
	current := filepath.Join(ts.app.about.Data, "entries/quick-install/current")
	os.Rename(current, filepath.Join(filepath.Dir(current), "1"))
	os.Symlink("1", current)
	ts.setZeroTouch(t, c, true)
	ts.get(t, "/client/next?platform=efi&mac="+mac1+firmware("PC1"))
	ts.want(t, http.DefaultClient, "POST", "/client/hardware", "mac "+mac1+"\ncpu x\ndiskid sda|"+disk1+"\ndiskhas sda1 10G ext4 root\ndiskid sdb|"+disk2+"\n", 204, "")
	return ts, c
}

// boots is a start into the boot menu, and says whether the machine goes on to Quick install.
func (ts *testApp) boots(t *testing.T, mac, serial string) bool {
	t.Helper()
	return strings.Contains(ts.get(t, "/client/next?platform=efi&mac="+mac+firmware(serial)), "set target quick-install\n")
}

// comesUp is Quick install that has come up there, with these disks; it returns the answer to its first question.
func (ts *testApp) comesUp(t *testing.T, token, mac string, disks ...string) string {
	t.Helper()
	for i, d := range disks { // with what the scan has seen there
		if name, about, _ := strings.Cut(d, "|"); about == disk1 && (i+1 == len(disks) || disks[i+1][0] != '\t') {
			disks[i] += "\n\t" + name + "1 10G ext4 root"
		}
	}
	ts.machine(t, token, url.Values{"new": {"1"}, "mac": {mac}, "keymaps": {"us\nde"}, "zones": {"Etc/UTC\nEurope/Berlin"}, "disks": {hex.EncodeToString([]byte(strings.Join(disks, "\n") + "\n"))}})
	return ts.machine(t, token, url.Values{})
}

func TestZeroTouch(t *testing.T) {
	ts, c := newPlanApp(t)
	ts.want(t, http.DefaultClient, "POST", planPath, planBody(true, [3]string{mac1, "box", disk1}), 401, "")
	ts.boots(t, installer1, "PC9") // nobody has looked into this one
	ts.want(t, c, "GET", planPath, "", 200, `"`+mac1+`":{"disks":[{"key":"`+disk1+`","text":"20 GB Samsung S1AA","has":["sda1 10G ext4 root"]}`)
	for want, body := range map[string]string{
		`"field":"disk ` + mac1:                 planBody(true, [3]string{mac1, "box", ""}),
		"other disks now":                       planBody(true, [3]string{mac1, "box", "1|x|y"}),
		`"field":"hostname ` + mac1:             planBody(true, [3]string{mac1, "a b", disk1}),
		"start the Hardware scan":               planBody(true, [3]string{installer1, "box", disk1}),
		"was deleted":                           planBody(true, [3]string{mac2, "box", ""}),
		"there twice":                           planBody(true, [3]string{mac1, "a", disk1}, [3]string{mac1, "b", disk1}),
		"pick a system and a machine":           planBody(true),
		`"field":"timezone"`:                    strings.Replace(planBody(true, [3]string{mac1, "box", disk1}), "Europe/Berlin", "x", 1),
		`"detail":"pick a system and a machine`: strings.Replace(planBody(true, [3]string{mac1, "box", disk1}), "debian-13", "arch", 1),
	} {
		ts.want(t, c, "POST", planPath, body, 422, want)
	}
	good := planBody(true, [3]string{mac1, "box", disk1})
	ts.want(t, c, "POST", planPath, planBody(false, [3]string{mac1, "box", disk1}), 204, "") // only checked
	if ts.boots(t, mac1, "PC1") {
		t.Fatal("a check is a permission")
	}
	ts.want(t, c, "POST", planPath, good, 204, "")
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"plan":{"system":"Debian 13","hostname":"box","disk":"20 GB Samsung S1AA"`)
	ts.app.clients.save()
	if again, err := newClients(ts.app.db, newEvents()); err != nil || again.byMAC[mac1].Next != "" {
		t.Errorf("a restart of PXEChamp keeps it: %v", err)
	}

	// the disks have changed their names meanwhile
	if !ts.boots(t, mac1, "PC1") {
		t.Fatal("it does not start")
	}
	got := ts.comesUp(t, testToken, mac1, "sda|"+disk2, "sdb|"+disk1)
	if !strings.HasPrefix(got, "state=start\nimage=debian-13\ndisk=sdb\nhostname=box\nuser=champ\nhash=$6$") || !strings.HasSuffix(got, "\nauto=1\n") {
		t.Fatalf("answers: %s", got)
	}
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"install":{"state":"started"`)
	ts.machine(t, testToken, url.Values{"state": {"done"}, "percent": {"100"}})
	ts.want(t, c, "GET", "/api/install/"+mac1, "", 200, `"user":"champ","password":"`) // a random one
	ts.want(t, c, "GET", "/api/install/"+mac1, "", 200, `"planned":true`)              // the page says how long it stays
	if left := time.Until(ts.app.installs.runs[testToken].until); left < 23*time.Hour {
		t.Errorf("the password goes after %s", left)
	}

	// used up: neither the next boot nor another start of the installer
	if ts.boots(t, mac1, "PC1") {
		t.Error("it installs itself again")
	}
	ts.get(t, "/client/picked?entry=quick-install&mac="+mac1)
	if got := ts.comesUp(t, strings.Repeat("b", 22), mac1, "sda|"+disk1); got != "state=waiting\n" {
		t.Errorf("a second installer: %s", got)
	}
}

// What is saved for every installation gets to the machine without somebody there, too.
func TestZeroTouchDefaults(t *testing.T) {
	ts, c := newPlanApp(t)
	hash, err := hashInstall("saved one")
	if err != nil {
		t.Fatal(err)
	}
	saved, _ := json.Marshal(installDefaults{User: "linus", Keymap: "de", Hash: hash, Keys: "ssh-ed25519 AAAA me@home",
		Scripts: []installScript{{ID: "a", Name: "ticked", Text: "#!/bin/sh\n"}, {ID: "b", Name: "not ticked", Text: "#!/bin/sh\n"}}})
	if err := setSetting(ts.app.db, "install_defaults", string(saved)); err != nil {
		t.Fatal(err)
	}
	ts.want(t, c, "GET", planPath, "", 200, `"defaults":{"user":"linus","keys":"ssh-ed25519 AAAA me@home","keymap":"de","timezone":"","saved":true`)
	body := strings.Replace(planBody(true, [3]string{mac1, "box", disk1}), `"machines"`, `"keys":"ssh-ed25519 AAAA me@home","scripts":["a"],"machines"`, 1)
	ts.want(t, c, "POST", planPath, body, 204, "")
	ts.boots(t, mac1, "PC1")
	got := ts.comesUp(t, testToken, mac1, "sda|"+disk1, "sdb|"+disk2)
	for _, want := range []string{"hash=" + hash, "timezone=Europe/Berlin", "keymap=de", "script=IyEvYmluL3NoCg== ticked", "key=ssh-ed25519 AAAA me@home"} {
		if !strings.Contains(got, "\n"+want+"\n") {
			t.Errorf("no %q in %s", want, got)
		}
	}
	if strings.Contains(got, "not ticked") {
		t.Errorf("a script that nobody ticked: %s", got)
	}
}

// A Windows has more keyboards than the small Linux of Quick install, which would refuse them at the machine.
func TestPlanKeymaps(t *testing.T) {
	pack, err := os.ReadFile("installer/pack")
	if err != nil {
		t.Fatal(err)
	}
	_, list, _ := strings.Cut(string(pack), "\nfor k in ")
	list, _, _ = strings.Cut(list, ";")
	if got := slices.Sorted(slices.Values(strings.Fields(list))); !slices.Equal(got, linuxKeymaps) {
		t.Errorf("the small Linux has %s", got)
	}
	ts, c := newPlanApp(t)
	ts.want(t, c, "POST", planPath, strings.Replace(planBody(true, [3]string{mac1, "box", disk1}), `"keymap":"de"`, `"keymap":"ru"`, 1), 422, `"field":"keymap"`)
	if _, s := ts.call(t, c, "GET", planPath, ""); !strings.Contains(s, `"keymaps":["be",`) || strings.Contains(s, `"ru"`) {
		t.Errorf("not the keyboards of the small Linux: %s", s)
	}
}

func TestZeroTouchRefused(t *testing.T) {
	ts, c := newPlanApp(t)
	good := planBody(true, [3]string{mac1, "box", disk1})
	cl := func() *client { return ts.app.clients.byMAC[mac1] }
	allow := func() {
		t.Helper()
		ts.want(t, c, "POST", planPath, good, 204, "")
	}
	menu := func(what, serial, why string) {
		t.Helper()
		if ts.boots(t, mac1, serial) {
			t.Errorf("%s: it installs itself", what)
		}
		if cl().plan != nil || cl().Next != "" || !strings.Contains(cl().stopped, why) {
			t.Errorf("%s: %+v, next %q, %q", what, cl().plan, cl().Next, cl().stopped)
		}
	}
	allow()
	menu("another machine with this network adapter", "PC2", "another machine")
	known := func() { // the disks of the other machine are not those of this one
		ts.boots(t, mac1, "PC1")
		ts.app.clients.knowsDisks(mac1, []installDisk{{"sda", 20e9, "Samsung sata", "S1AA", nil, nil}, {"sdb", 40e9, "WDC sata", "WD22", nil, nil}})
	}
	known()
	allow()
	menu("a machine that says nothing", "", "another machine")
	known()
	allow()
	cl().plan.until = time.Now()
	menu("a day later", "PC1", "in time")
	allow()
	cl().plan.until = time.Now()
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"next":null`) // also without a boot
	allow()
	cl().plan.mac = mac2
	menu("another card", "PC1", "network card")
	allow()
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":""}`, 204, "")
	menu("taken back", "PC1", "")
	allow()
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"quick-install"}`, 204, "") // by hand: it asks
	ts.boots(t, mac1, "PC1")
	if got := ts.comesUp(t, testToken, mac1, "sda|"+disk1); got != "state=waiting\n" {
		t.Errorf("another next boot: %s", got)
	}
	ts.want(t, c, "POST", planPath, good, 422, "installation runs there")
	ts.boots(t, mac1, "PC1")
	allow() // that installer is gone, the machine was in the menu since
	delete(ts.app.installs.runs, testToken)
	ts.get(t, "/client/picked?entry=quick-install&mac="+mac1) // somebody was faster, at the machine
	if cl().plan != nil || cl().Next != "" {
		t.Error("it installs itself once more after an installation by hand")
	}
	ts.want(t, c, "POST", planPath, good, 422, "installation runs there")
	ts.boots(t, mac1, "PC1")
	allow()
	cl().woken = time.Now()
	ts.app.clients.cameBy(cl(), "disk")
	menu("turned on, but from its disk", "PC1", "from its disk")
	allow()
	_, token := ts.call(t, c, "POST", "/api/tokens", `{"name":"x","kind":"control"}`)
	_, token, _ = strings.Cut(token, `"token":"`)
	token, _, _ = strings.Cut(token, `"`)
	for _, path := range []string{"now", "restart", "wake"} {
		req, _ := http.NewRequest("POST", ts.URL+"/api/v1/machines/"+mac1+"/"+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 409 {
			t.Errorf("a token: %s %v %v", path, res, err)
		}
	}
	allow()
	ts.boots(t, mac1, "PC1")
	menu("a reboot before the installer came", "PC1", "restarted")

	// at the installer
	for i, x := range []struct {
		disks []string
		why   string
	}{
		{[]string{"sda|" + disk2}, "is not there"},
		{[]string{"sda|" + disk1, "sdb|" + disk1}, "two disks look"},
		{[]string{""}, "is not there"},
	} {
		allow()
		ts.boots(t, mac1, "PC1")
		token := strings.Repeat(string(rune('c'+i)), 22)
		if got := ts.comesUp(t, token, mac1, x.disks...); !strings.HasPrefix(got, "state=waiting\nnote=Not by itself: ") || !strings.Contains(got, x.why) {
			t.Errorf("%v: %s", x.disks, got)
		}
		ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"stopped":"`)
		if got := ts.machine(t, token, url.Values{"disks": {hex.EncodeToString([]byte("sda|" + disk1 + "\n"))}}); !strings.HasPrefix(got, "state=waiting\n") {
			t.Errorf("it goes by itself later: %s", got)
		}
		delete(ts.app.installs.runs, token)
		ts.app.clients.knowsDisks(mac1, []installDisk{{"sda", 20e9, "Samsung sata", "S1AA", nil, nil}})
	}

	// the disks have to stay the same for a while, somebody at the keyboard and a second installer stop it
	planSettles = time.Hour
	allow()
	ts.boots(t, mac1, "PC1")
	a, b := strings.Repeat("x", 22), strings.Repeat("y", 22)
	if got := ts.machine(t, a, url.Values{"new": {"1"}, "mac": {mac1}}); !strings.Contains(got, "\nauto=1\n") || !ts.app.installs.runs[a].still.IsZero() {
		t.Errorf("the time runs before its screen is there: %s", got)
	}
	delete(ts.app.installs.runs, a)
	ts.boots(t, mac1, "PC1")
	allow()
	ts.boots(t, mac1, "PC1")
	if got := ts.comesUp(t, a, mac1, "sda|"+disk1); got != "state=auto\nleft=3600\nerases=sda, 20 GB Samsung S1AA\nplan=sda|debian-13|box|champ|Europe/Berlin|de\n" {
		t.Errorf("at once: %s", got)
	}
	ts.want(t, c, "GET", "/api/install/"+mac1, "", 200, `"state":"auto"`)
	ts.comesUp(t, b, mac1, "sda|"+disk1)
	planSettles = 0
	if got := ts.machine(t, a, url.Values{}); !strings.HasPrefix(got, "state=conflict\n") {
		t.Errorf("two installers: %s", got)
	}
	delete(ts.app.installs.runs, b)
	if got := ts.machine(t, a, url.Values{}); !strings.HasPrefix(got, "state=open\nnote=") {
		t.Errorf("after two installers: %s", got)
	}
	delete(ts.app.installs.runs, a)
	planSettles = time.Hour
	allow()
	ts.boots(t, mac1, "PC1")
	ts.comesUp(t, a, mac1, "sda|"+disk1)
	planSettles = 0
	ts.machine(t, a, url.Values{"keyboard": {"1"}})
	if got := ts.machine(t, a, url.Values{}); got != "state=keyboard\n" {
		t.Errorf("somebody at the machine: %s", got)
	}
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"stopped":"somebody pressed a key at the machine"`)
}

// Several machines: all or none, and no name twice.
func TestZeroTouchSeveral(t *testing.T) {
	ts, c := newPlanApp(t)
	ts.boots(t, mac2, "PC2")
	ts.app.clients.knowsDisks(mac2, []installDisk{{"sda", 20e9, "Samsung sata", "S1AA", nil, nil}})
	ts.want(t, c, "POST", planPath, planBody(true, [3]string{mac1, "pc-1", disk1}, [3]string{mac2, "PC-1", disk1}), 422, `"field":"hostname `+mac2+`","detail":"another machine`)
	if ts.app.clients.byMAC[mac1].plan != nil {
		t.Error("one of two may install itself")
	}
	ts.want(t, c, "POST", planPath, planBody(true, [3]string{mac1, "pc-1", disk1}, [3]string{mac2, "pc-2", disk1}), 204, "")
	cs := ts.app.clients.byMAC
	if a, b := cs[mac1].plan, cs[mac2].plan; a == nil || b == nil || a.answers.Password == b.answers.Password {
		t.Errorf("%+v %+v", a, b)
	}
	for i, mac := range []string{mac1, mac2} {
		if !ts.boots(t, mac, fmt.Sprint("PC", i+1)) {
			t.Errorf("%s does not start", mac)
		}
		if got := ts.comesUp(t, strings.Repeat(fmt.Sprint(i), 22), mac, "sda|"+disk1); !strings.Contains(got, fmt.Sprintf("\nhostname=pc-%d\n", i+1)) {
			t.Error(got)
		}
	}
}

// An own answer file may erase only the disk that somebody has picked.
func TestPlanAnswerFile(t *testing.T) {
	const disk = `<DiskConfiguration><Disk><DiskID>0</DiskID></Disk></DiskConfiguration>`
	for text, bad := range map[string]string{
		disk: "",
		disk + `<InstallTo><DiskID>0</DiskID><PartitionID>3</PartitionID></InstallTo>`: "",
		disk + `<InstallTo><DiskID>1</DiskID></InstallTo>`:                             "one disk",
		``: "one disk",
		disk + `</settings><settings pass="windowsPE"><RunSynchronousCommand>x</RunSynchronousCommand>`:                "commands",
		`<InstallTo><!-- <DiskID>0</DiskID> --><DiskID>1</DiskID></InstallTo>` + disk:                                  "one disk",
		disk + `<OSImage><InstallToAvailablePartition>true</InstallToAvailablePartition></OSImage>`:                    "picks a partition",
		disk + `<OSImage><InstallToAvailablePartition>false</InstallToAvailablePartition></OSImage>`:                   "",
		disk + `<x:RunAsynchronousCommand xmlns:x="y"/>`:                                                               "commands",
		disk + `</settings><u:settings xmlns:u="y" pass="WindowsPE"><u:RunSynchronousCommand/></u:settings><settings>`: "commands",
		disk + `</settings><settings pass="specialize"><RunSynchronousCommand>x</RunSynchronousCommand>`:               "",
	} {
		f := answerFile{Text: `<unattend><settings pass="windowsPE">` + text + `</settings></unattend>`}
		if err := f.read(); err != nil {
			t.Fatal(err)
		}
		if got, why := f.onlyDisk(); (why == "") != (bad == "") || !strings.Contains(why, bad) || bad == "" && got != "Disk 0" {
			t.Errorf("%s: %q %q", text, got, why)
		}
	}
}

// The names in a file can have a prefix.
func TestPlanAnswerFilePrefix(t *testing.T) {
	f := answerFile{Text: `<u:unattend xmlns:u="urn:schemas-microsoft-com:unattend"><u:settings pass="windowsPE"><u:RunSynchronousCommand/><u:DiskConfiguration><u:Disk><u:DiskID>0</u:DiskID></u:Disk></u:DiskConfiguration></u:settings></u:unattend>`}
	if err := f.read(); err != nil {
		t.Fatal(err)
	}
	if disk, bad := f.onlyDisk(); !strings.Contains(bad, "commands") {
		t.Errorf("%q %q", disk, bad)
	}
}

// Windows: always a random password, since it goes there in clear, and only the disk that somebody has picked.
func TestZeroTouchWindows(t *testing.T) {
	settles := planSettles
	planSettles = 0
	t.Cleanup(func() { planSettles = settles })
	ts, _ := withWindows(t, true)
	sources := filepath.Join(ts.app.about.Data, "entries", server2025, "26100.1/sources")
	os.Remove(filepath.Join(sources, "install.esd"))
	os.WriteFile(filepath.Join(sources, "install.wim"), []byte(fakeWIM(winImage{"SERVERSTANDARD", "Server|it-IT", 9, 26100, "Windows Server 2025 Standard"})), 0o644)
	ts.app.syncShare()
	c := ts.loggedIn(t)
	ts.setZeroTouch(t, c, true)
	next := "/client/next?platform=efi&mac=" + mac1 + firmware("PC1")
	ts.get(t, next)
	body := `{"confirm":true,"next":"` + server2025 + `/unattended","image":"SERVERSTANDARD","user":"Administrator","timezone":"Europe/Berlin","keymap":"de","password":"typed","machines":[{"mac":"` + mac1 + `","hostname":"box","disk":"64000000000|Samsung SSD 980 nvme|S649NX0T"}]}`
	allow := func() string {
		t.Helper()
		ts.want(t, http.DefaultClient, "POST", "/client/hardware", "mac "+mac1+"\ncpu x\ndiskid nvme0n1|64000000000|Samsung SSD 980 nvme|S649NX0T|0025385601b41c2d \ndiskid sda|7|WDC sata|WD22\n", 204, "")
		ts.want(t, c, "POST", planPath, body, 204, "")
		if got := ts.get(t, next); !strings.Contains(got, "set target "+server2025+"/unattended\n") {
			t.Fatalf("next boot: %s", got)
		}
		program := ts.get(t, "/client/watcher?windows&mac="+mac1)
		_, config, _ := strings.Cut(program[len(program)-watcherConfig:], " ")
		boot, _, _ := strings.Cut(config, " ")
		return boot
	}
	setup := func(token, boot, disks string) string {
		ts.machine(t, token, url.Values{"new": {"1"}, "boot": {boot}, "firmware": {"uefi"}, "disks": {hex.EncodeToString([]byte(disks))}})
		return ts.machine(t, token, url.Values{})
	}
	const nvme = "Disk 1|64000000000|NVMe Samsung SSD 980|0025_3856_01B4_1C2D.\n"
	got := setup(testToken, allow(), "Disk 0|7|WDC|WD22\n"+nvme)
	run := ts.app.installs.runs[testToken]
	if !strings.HasPrefix(got, "state=start\n") || !strings.Contains(got, "<DiskID>1</DiskID>") || run.secret == "" || run.secret == "typed" || run.password != run.secret {
		t.Errorf("answers: %s", got)
	}
	for _, want := range []string{"<InputLocale>0407:00000407<", "<UserLocale>de-DE<", "<UILanguage>it-IT<", "<TimeZone>W. Europe Standard Time<"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
	run.status.State = "done"

	// it counts down there, a key stops it, and the web UI has the questions then
	planSettles = 30 * time.Second
	k := strings.Repeat("k", 22)
	if got := setup(k, allow(), nvme); got != "state=auto\nleft=30\nerases=Disk 1, 64 GB Samsung SSD 980 S649NX0T\ninstalls=Windows Server 2025 Standard\n" {
		t.Errorf("the countdown: %s", got)
	}
	if got := ts.machine(t, k, url.Values{"keyboard": {"1"}}); got != "state=waiting\nnote=Not by itself: somebody pressed a key at the machine\n" {
		t.Errorf("a key: %s", got)
	}
	planSettles = 0
	if got := ts.machine(t, k, url.Values{}); !strings.HasPrefix(got, "state=waiting\n") && !strings.HasPrefix(got, "state=open\n") {
		t.Errorf("after a key: %s", got)
	}
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"stopped":"somebody pressed a key at the machine"`)
	delete(ts.app.installs.runs, k)

	b := strings.Repeat("b", 22)
	other := strings.Replace(nvme, "1C2D", "FFFF", 1)
	if got := setup(b, allow(), "Disk 0|7|WDC|WD22\n"+other); !strings.HasPrefix(got, "state=waiting\nnote=") { // another SSD of the same model
		t.Errorf("other disks: %s", got)
	}
}

// A Windows in two languages: each system and each answer file has a name of its own, and a plan starts its language.
func TestPlanLanguages(t *testing.T) {
	settles := planSettles
	planSettles = 0
	t.Cleanup(func() { planSettles = settles })
	ts, _ := withWindows(t, true)
	data, c := ts.app.about.Data, ts.loggedIn(t)
	const german = server2025 + ".de-de"
	ts.want(t, c, "PUT", "/api/entries/"+server2025, `{"enabled":true,"language":"de-de"}`, 204, "")
	install(t, data, german, "26100.1-de-de")
	if err := os.CopyFS(filepath.Join(data, "entries", german, "26100.1-de-de"), os.DirFS(filepath.Join(data, "entries", server2025, "26100.1"))); err != nil {
		t.Fatal(err)
	}
	for dir, language := range map[string]string{server2025 + "/26100.1": "en-US", german + "/26100.1-de-de": "de-DE"} {
		sources := filepath.Join(data, "entries", dir, "sources")
		os.Remove(filepath.Join(sources, "install.esd"))
		wim := fakeWIM(winImage{"STANDARD", "Server|" + language, 9, 26100, "Windows Server 2025"}, winImage{"DATACENTER", "Server|" + language, 9, 26100, "Windows Server 2025 Datacenter"})
		if err := os.WriteFile(filepath.Join(sources, "install.wim"), []byte(wim), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := syncEntries(ts.app.db, data, ts.app.upd.list()); err != nil {
		t.Fatal(err)
	}
	ts.app.syncShare()
	file := answerFile{ID: "f", Name: "lab", Text: `<unattend><DiskConfiguration><Disk><DiskID>0</DiskID></Disk></DiskConfiguration></unattend>`}
	if err := file.read(); err != nil {
		t.Fatal(err)
	}
	systems, err := ts.app.planSystems(installDefaults{AnswerFiles: []answerFile{file}})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, s := range systems {
		if got[s.Label] != "" {
			t.Errorf("%s is there twice", s.Label)
		}
		got[s.Label] = s.Next + " " + s.Image
	}
	if want := map[string]string{
		"Windows Server 2025 English (Unattended)":                                 server2025 + "/unattended STANDARD",
		"Windows Server 2025 English: Windows Server 2025 Datacenter (Unattended)": server2025 + "/unattended DATACENTER",
		"Windows Server 2025 English (Unattended, lab)":                            server2025 + "/unattended " + ownFile + "f",
		"Windows Server 2025 German (Unattended)":                                  german + "/unattended STANDARD",
		"Windows Server 2025 German: Windows Server 2025 Datacenter (Unattended)":  german + "/unattended DATACENTER",
		"Windows Server 2025 German (Unattended, lab)":                             german + "/unattended " + ownFile + "f",
	}; !maps.Equal(got, want) {
		t.Errorf("got %q", got)
	}

	ts.setZeroTouch(t, c, true)
	next := "/client/next?platform=efi&mac=" + mac1 + firmware("PC1")
	ts.get(t, next)
	for id, language := range map[string]string{server2025: "en-US", german: "de-DE"} {
		ts.want(t, http.DefaultClient, "POST", "/client/hardware", "mac "+mac1+"\ncpu x\ndiskid sda|64000000000|WDC sata|WD22\n", 204, "")
		ts.want(t, c, "POST", planPath, `{"confirm":true,"next":"`+id+`/unattended","image":"STANDARD","user":"Administrator","timezone":"Europe/Berlin","keymap":"de","machines":[{"mac":"`+mac1+`","hostname":"box","disk":"64000000000|WDC sata|WD22"}]}`, 204, "")
		if got := ts.get(t, next); !strings.Contains(got, "set target "+id+"/unattended\n") {
			t.Fatalf("%s: next boot: %s", id, got)
		}
		program := ts.get(t, "/client/watcher?windows&mac="+mac1)
		_, config, _ := strings.Cut(program[len(program)-watcherConfig:], " ")
		boot, _, _ := strings.Cut(config, " ")
		token := strings.Repeat(language[:1], 22)
		ts.machine(t, token, url.Values{"new": {"1"}, "boot": {boot}, "firmware": {"uefi"}, "disks": {hex.EncodeToString([]byte("Disk 0|64000000000|WDC|WD22\n"))}})
		if got := ts.machine(t, token, url.Values{}); !strings.HasPrefix(got, "state=start\n") || !strings.Contains(got, "<UILanguage>"+language+"<") {
			t.Errorf("%s: answers: %s", id, got)
		}
		ts.app.installs.runs[token].status.State = "done"
	}
}

// Take back, another next boot and deleting the machine reach an installer that has the plan already, until it begins.
func TestPlanTakenBack(t *testing.T) {
	next := func(id string) func(ts *testApp, c *http.Client, status int) {
		return func(ts *testApp, c *http.Client, status int) {
			ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":"`+id+`"}`, status, "")
		}
	}
	for what, stop := range map[string]func(ts *testApp, c *http.Client, status int){
		"taken back": next(""), "another boot": next("quick-install"),
		"deleted": func(ts *testApp, c *http.Client, status int) {
			ts.want(t, c, "DELETE", "/api/clients/"+mac1, "", status, "")
		},
		"turned off": func(ts *testApp, c *http.Client, status int) {
			ts.setZeroTouch(t, c, false)
			if status == 409 { // what erases goes on
				ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"install":{"state":"loading"`)
			}
		},
	} {
		for _, late := range []bool{false, true} {
			ts, c := newPlanApp(t)
			ts.want(t, c, "POST", planPath, planBody(true, [3]string{mac1, "box", disk1}), 204, "")
			ts.boots(t, mac1, "PC1")
			planSettles = time.Hour
			if got := ts.comesUp(t, testToken, mac1, "sda|"+disk1, "sdb|"+disk2); got != "state=auto\nleft=3600\nerases=sda, 20 GB Samsung S1AA\nplan=sda|debian-13|box|champ|Europe/Berlin|de\n" {
				t.Fatal(got)
			}
			planSettles = 0
			if late {
				if got := ts.machine(t, testToken, url.Values{}); !strings.HasPrefix(got, "state=start\n") {
					t.Fatal(got)
				}
				ts.machine(t, testToken, url.Values{"state": {"loading"}, "percent": {"50"}})
				ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"stops":true`)
				if got := ts.machine(t, testToken, url.Values{"erase": {"1"}}); got != "erase=yes\n" {
					t.Fatal(got)
				}
				stop(ts, c, 409)
				ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"name":"x"}`, 204, "")
				ts.machine(t, testToken, url.Values{"state": {"done"}, "percent": {"100"}})
				stop(ts, c, 204)
				continue
			}
			stop(ts, c, 204)
			if got := ts.machine(t, testToken, url.Values{}); strings.HasPrefix(got, "state=start") || what != "deleted" && !strings.Contains(got, "\nnote=") {
				t.Errorf("%s: %.40q", what, got)
			}
		}
	}
}

// Off, as it is until somebody turns it on, nothing can be allowed. Turning it off drops what waits.
func TestZeroTouchOff(t *testing.T) {
	ts, c := newInstallApp(t)
	body := planBody(true, [3]string{mac1, "box", disk1})
	refused := func() {
		t.Helper()
		ts.want(t, c, "GET", planPath, "", 409, planOff)
		ts.want(t, c, "POST", planPath, body, 409, planOff)
	}
	refused()
	ts, c = newPlanApp(t)
	ts.want(t, c, "POST", planPath, body, 204, "")
	ts.want(t, c, "PUT", "/api/settings", `{"update_time":"04:00","menu_timeout":9}`, 204, "") // says nothing about it
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"plan":{`)
	ts.setZeroTouch(t, c, false)
	refused()
	if _, s := ts.call(t, c, "GET", "/api/v1/machines", ""); strings.Contains(s, `"plan"`) || strings.Contains(s, `"next":{`) {
		t.Errorf("it still waits: %s", s)
	}
	ts.setZeroTouch(t, c, true) // does not bring it back
	if ts.boots(t, mac1, "PC1") {
		t.Error("it goes on to Quick install")
	}
	if got := ts.comesUp(t, testToken, mac1, "sda|"+disk1, "sdb|"+disk2); strings.Contains(got, "auto") {
		t.Errorf("it installs itself: %s", got)
	}
}

// The image can take minutes: until the machine erases, taking back counts.
func TestPlanTakenBackLoading(t *testing.T) {
	ts, c := newPlanApp(t)
	ts.want(t, c, "POST", planPath, planBody(true, [3]string{mac1, "box", disk1}), 204, "")
	ts.boots(t, mac1, "PC1")
	if got := ts.comesUp(t, testToken, mac1, "sda|"+disk1, "sdb|"+disk2); !strings.HasPrefix(got, "state=start\n") {
		t.Fatal(got)
	}
	ts.machine(t, testToken, url.Values{"state": {"loading"}, "percent": {"50"}})
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"next":""}`, 204, "")
	if got := ts.machine(t, testToken, url.Values{"erase": {"1"}}); got != "erase=no\n" {
		t.Errorf("it erases: %s", got)
	}
}

// What is on the disk is what somebody has agreed to erase.
func TestPlanContents(t *testing.T) {
	d := func(name string, has ...string) installDisk {
		return installDisk{Name: name, Has: append([]string{}, has...)}
	}
	for _, c := range []struct {
		then, now installDisk
		windows   bool
		other     bool
	}{
		{d("sda", "sda1 10G ext4 root"), d("sda", "sda1 10G ext4 root"), false, false},
		{d("sda", "sda1 10G ext4  Büro"), d("sdb", "sdb1 10G ext4 Bro"), false, false}, // another name, and the installer leaves out what is not ASCII
		{d("nvme0n1", "nvme0n1p1 1G vfat", "mapper/vg-root 9G ext4"), d("nvme0n1", "nvme0n1p1 1G vfat"), false, false},
		{d("sda", "sda1 10G ext4 root"), d("sda", "sda1 1G vfat", "sda2 9G ntfs Photos"), false, true},
		{d("sda", "nothing that Linux knows"), d("sda", "sda1 10G ext4 root"), false, true},
		{d("sda", "nothing that Linux knows"), d("sda", "Data that Linux does not know"), false, false},
		{d("sda"), d("sda", "Data that Linux does not know"), false, true},
		{d("sda"), d("sda"), false, false},
		{installDisk{Name: "sda"}, d("sda", "sda1 10G ext4 root"), false, false}, // the page said that nobody has looked
		{d("sda", "sda1 10G ext4 root"), d("Disk 0", "11 GB Linux"), true, false},
		{d("nvme0n1", "nvme0n1p1 300M vfat SYSTEM", "nvme0n1p2 16M", "nvme0n1p3 931.2G ntfs"), d("Disk 1", "315 MB EFI system partition", "17 MB Microsoft reserved partition", "1000 GB Basic data partition"), true, false},
		{d("nvme0n1", "nvme0n1p1 10G ext4 root"), d("Disk 0", "9 GB NTFS Photos", "1 GB FAT32"), true, true},
		{d("nvme0n1", "nvme0n1p1 10G ext4 root"), d("Disk 0", "4000 GB NTFS Backup"), true, true},
		{d("nvme0n1", "nvme0n1p1 10G ext4 root"), d("Disk 0"), true, true},
		{d("nvme0n1", "nvme0n1p1 10G ext4 root"), d("Disk 0", "NTFS Photos"), true, true},
		{d("sda", "sda 20G ext4 whole"), d("Disk 0", "unknown data"), true, false},
		{d("sda"), d("Disk 0", "10 GB NTFS"), true, true},
		{d("sda", "nothing that Linux knows"), d("Disk 0", "10 GB NTFS"), true, true},
		{d("sda", "nothing that Linux knows"), d("Disk 0", "unknown data"), true, false},
		{d("sda"), d("Disk 0"), true, false},
	} {
		if got := otherContents(c.then, c.now, c.windows); got != c.other {
			t.Errorf("%q, now %q, Windows %v: %v", c.then.Has, c.now.Has, c.windows, got)
		}
	}
	ts, c := newPlanApp(t)
	body := planBody(true, [3]string{mac1, "box", disk1})
	seen := func(has string) string { return strings.Replace(body, `"disk":`, `"has":["`+has+`"],"disk":`, 1) }
	ts.want(t, c, "POST", planPath, seen("sda1 10G ntfs"), 422, "something else on it now")
	ts.want(t, c, "POST", planPath, strings.Replace(body, `"disk":`, `"has":null,"looked":false,"disk":`, 1), 422, "something else on it now")
	ts.want(t, c, "POST", planPath, seen("sda1 10G ext4 root"), 204, "")
	ts.boots(t, mac1, "PC1")
	if got := ts.comesUp(t, testToken, mac1, "sda|"+disk1, "\tsda1 1G vfat", "\tsda2 9G ntfs Photos", "sdb|"+disk2); !strings.HasPrefix(got, "state=waiting\nnote=") || !strings.Contains(got, "something else") {
		t.Errorf("other contents: %.60q", got)
	}
}

// Firmware without a UUID: the network adapter moves to another machine, whose disks nobody knows.
func TestPlanOtherMachine(t *testing.T) {
	ts, c := newPlanApp(t)
	ts.boots(t, mac1, "PC2")
	ts.want(t, c, "GET", planPath, "", 200, `"`+mac1+`":{"disks":[]`)
	ts.want(t, c, "POST", planPath, planBody(true, [3]string{mac1, "box", disk1}), 422, "not known yet")
}

// The hours count for new plans. Those that wait keep their time.
func TestPlanHours(t *testing.T) {
	ts, c := newPlanApp(t)
	left := func() time.Duration {
		ts.app.clients.mu.Lock()
		defer ts.app.clients.mu.Unlock()
		return time.Until(ts.app.clients.byMAC[mac1].plan.until).Round(time.Hour)
	}
	set := func(hours, status int, want string) {
		t.Helper()
		ts.want(t, c, "PUT", "/api/settings", fmt.Sprintf(`{"update_time":"04:00","menu_timeout":5,"zero_touch_hours":%d}`, hours), status, want)
	}
	plan := func(want time.Duration) {
		t.Helper()
		ts.want(t, c, "POST", planPath, planBody(true, [3]string{mac1, "box", disk1}), 204, "")
		if got := left(); got != want*time.Hour {
			t.Errorf("it waits for %v", got)
		}
	}
	plan(24)
	for _, hours := range []int{-1, 0, 721} {
		set(hours, 400, "1 to 720 hours")
	}
	set(720, 204, "")
	if got := left(); got != 24*time.Hour {
		t.Errorf("the one that waits has %v now", got)
	}
	plan(720)
	set(1, 204, "")
	plan(1)
}

// The list says of which kind a system is, the plan of the machine only its name.
func TestPlanKinds(t *testing.T) {
	ts, c := newPlanApp(t)
	ts.want(t, c, "GET", planPath, "", 200, `"label":"Debian 13 (Quick install)"`)
	ts.want(t, c, "POST", planPath, planBody(true, [3]string{mac1, "box", disk1}), 204, "")
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"plan":{"system":"Debian 13",`)
}

// The likely ones first, and the image only in front of those that two images have.
func TestPlanNames(t *testing.T) {
	var list []planSystem
	add := func(of, image string, names ...string) {
		var systems []installSystem
		for _, n := range names {
			systems = append(systems, installSystem{ID: n, Label: n})
		}
		likelyFirst(systems, image)
		for _, s := range systems {
			list = append(list, planSystem{name: s.Label, kind: " (Unattended)", of: of})
		}
	}
	add("Windows 11 Pro", "Windows 11 Pro", "Windows 11 Home", "Windows 11 Home N", "Windows 11 Education", "Windows 11 Pro", "Windows 11 Pro N")
	add("Windows 10 Home", "Windows 10 Home", "Windows 10 Pro N", "Windows 10 Pro", "Windows 10 Home")
	add("My ISO", "", "Windows 11 Home", "Windows 11 Pro", "Windows 11 Enterprise")
	add("Windows Server 2025 English", "", "Windows Server 2025")
	add("Windows Server 2025 German", "", "Windows Server 2025")
	nameSystems(list)
	var got []string
	for _, s := range list {
		got = append(got, strings.TrimSuffix(s.Label, " (Unattended)"))
	}
	if want := []string{"Windows 11 Pro", "Windows 11 Pro: Windows 11 Home", "Windows 11 Education", "Windows 11 Home N", "Windows 11 Pro N",
		"Windows 10 Home", "Windows 10 Pro", "Windows 10 Pro N", "My ISO: Windows 11 Pro", "My ISO: Windows 11 Home", "Windows 11 Enterprise",
		"Windows Server 2025 English", "Windows Server 2025 German"}; !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

// The seconds are the same at the machine and on its page. They begin with its screen, and again with other disks.
func TestPlanCountdown(t *testing.T) {
	ts, c := newPlanApp(t)
	planSettles = 30 * time.Second
	ts.want(t, c, "POST", planPath, planBody(true, [3]string{mac1, "box", disk1}), 204, "")
	ts.boots(t, mac1, "PC1")
	disks := hex.EncodeToString([]byte("sda|" + disk1 + "\n\tsda1 10G ext4 root\n"))
	if got := ts.machine(t, testToken, url.Values{"new": {"1"}, "mac": {mac1}, "keymaps": {"us\nde"}, "zones": {"Etc/UTC\nEurope/Berlin"}, "disks": {disks}}); !strings.Contains(got, "\nauto=1\nleft=30\nerases=sda, 20 GB Samsung S1AA\nplan=") {
		t.Fatalf("at first: %s", got)
	}
	run := ts.app.installs.runs[testToken]
	left := func(what string, more url.Values, want int) {
		t.Helper()
		if got := ts.machine(t, testToken, more); !strings.HasPrefix(got, fmt.Sprintf("state=auto\nleft=%d\n", want)) {
			t.Errorf("%s: %s", what, got)
		}
		ts.want(t, c, "GET", "/api/v1/machines", "", 200, fmt.Sprintf(`"stops":true,"erases":"20 GB Samsung S1AA","left":%d,"system":"Debian 13"}`, want))
	}
	run.made = time.Now().Add(-time.Minute)
	left("its screen is there", url.Values{}, 30)
	run.still = time.Now().Add(-27500 * time.Millisecond)
	left("later", url.Values{}, 3)
	left("another disk", url.Values{"disks": {hex.EncodeToString([]byte("sda|" + disk1 + "\n\tsda1 10G ext4 root\nsdb|" + disk2 + "\n"))}}, 30)
	run.still = time.Now().Add(-30 * time.Second)
	if got := ts.machine(t, testToken, url.Values{}); !strings.HasPrefix(got, "state=start\n") {
		t.Errorf("after 30 seconds: %s", got)
	}
	if s := ts.app.installs.now(mac1); !s.Stops || s.Left != 0 || s.Erases == "" {
		t.Errorf("while the image loads: %+v", s)
	}
}
