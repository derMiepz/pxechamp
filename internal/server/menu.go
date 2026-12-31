package server

import (
	"cmp"
	"encoding/hex"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/template"

	"github.com/wubbl0rz/pxechamp/ipxe"
)

// The graphics console fails in a foreign iPXE (a NIC ROM, QEMU); then we chain our own
// build over TFTP. Ours is recognised by its version (compared as hex, since it has a
// space), so a failing console there falls back to text mode instead of a chain loop.
// imgfree: the kernel booted next would get what a failed boot loaded as initrds.
//
// With the setting Secure Boot a UEFI machine comes with the iPXE of the iPXE project. Where
// Secure Boot is off, or our key is enrolled (secureboot.go), that one starts ours, which asks for
// this script with ?own=1. ${}&& is && for ours: expanded only after the line was split. Ours ends with
// an error only when it did not get the menu: then the signed one shows it, else the next boot
// device is up. mode is
// pcbios, efi, or signed when Secure Boot is on: then only what is signed can start.
var menuTemplate = template.Must(template.New("boot.ipxe").Parse(`#!ipxe
set server {{.Base}}
{{if .SecureBoot -}}
set mode ${platform}
iseq ${platform} efi && iseq ${efi/SecureBoot} 01 && set mode signed ||
{{if not .Own -}}
{{if .Key -}}
iseq ${mode} signed && params && param keys ${efi/MokListRT:hexraw} && chain --autofree --timeout 10000 ${server}/client/key##params ||
{{end -}}
iseq ${mode} efi || isset ${enrolled} && imgfetch --timeout 10000 --name pxechamp.efi tftp://{{.IP}}/snponly.efi && goto own ||
:signed
{{else -}}
set own ?own=1
{{end}}{{end -}}
{{.TextColours}}
console --x 1024 --y 768 && goto graphics ||
iseq ${version:hex} {{.Version}} && goto start ||
iseq ${platform} efi && chain tftp://{{.IP}}/snponly.efi || chain tftp://{{.IP}}/undionly.kpxe && iseq ${platform} pcbios && goto ended ||

:graphics
{{.GraphicsColours}}
# on the right is the QR code of the page of this machine (qr.go)
console --picture {{.Base}}/splash.png?mac=${netX/mac} ` + pictureMargins + ` && set scan Scan the code for its log. ||

# client/next sets target when the web UI has a next boot for this machine, or hold: the menu
# waits longer, once. The timeouts: a server that is gone must not keep the machine from its
# local disk
# remote: our iPXE shows its screen in the web UI (remotecon.c), others ignore it
:start
clear watch ||
clear watchargs ||
set remote ${server}/client/console?mac=${netX/mac} ||
clear target ||
clear hold ||
chain --autofree --timeout 10000 ${server}/client/next?mac=${netX/mac}&platform=${platform}{{if and .Key (not .Own)}}&secure=${mode}${enrolled}{{end}}&` + smbiosQuery + ` ||
isset ${target} && goto ${target} ||

# mark is set when somebody comes back from a page: the menu waits with that image marked.
# adv is set in the advanced view (the key t): the sign of the images that have a page there.
# marked comes from our patch of iPXE (ipxe/marked.patch): what was marked when a key chose.
:menu
# back from an image that did not start: the same picture without Pixie (loadingLine in qr.go)
isset ${pixie} && clear pixie && console --picture ${server}/splash.png?mac=${netX/mac}&again ` + pictureMargins + ` ||
clear watch ||
clear watchargs ||
isset ${adv} && menu PXEChamp: Advanced || menu PXEChamp
{{range .Items}}{{.}}
{{end -}}
isset ${mark}${adv} && set wait 0 || set wait {{.Timeout}}000
{{if and .Timeout (lt .Timeout 600) -}}
isset ${hold} && set wait ${hold} ||
{{end -}}
clear hold ||
isset ${mark} || set mark local
clear marked ||
set back /local
choose --timeout ${wait} --default ${mark} target && goto /picked || goto /now

# Esc: starts what "Reboot" of the web UI wants, else goes back, from the menu to the local disk
:/now
clear target ||
chain --autofree --timeout 3000 ${server}/client/next?mac=${netX/mac}&platform=${platform}&now=1 ||
isset ${target} || goto ${back}
clear mark ||
clear adv ||
goto ${target}

:/local
set target local
:/picked
clear mark ||
isset ${adv} && goto /page/${target} ||
chain --autofree --timeout 10000 ${server}/client/picked?mac=${netX/mac}&entry=${target} ||
goto ${target} || goto local

# only the iPXE of a network card with BIOS comes here, when ours has ended. Ours has stopped the card, and an
# exit from here makes the other iPXE hang (it goes on with a card that is gone): so this starts the disk
:ended
sanboot --no-describe --drive 0x80 || sanboot --no-describe --drive 0x81 ||
echo No disk to start from.
exit 1
{{range .Sections}}
{{.}}{{end}}
:failed
imgfree
chain --autofree --timeout 3000 ${server}/client/failed?mac=${netX/mac}&entry=${target} ||
echo Boot failed, perhaps too little memory{{if .SecureBoot}} or Secure Boot{{end}}. ${scan}
prompt --timeout 30000 Press any key to go back to the menu ||
set back menu
goto /now
{{if .SecureBoot}}
:unsigned
echo This image is not signed, it needs Secure Boot off.
prompt --timeout 30000 Press any key to go back to the menu ||
set back menu
goto /now

:own
chain --autofree pxechamp.efi dhcp ${}&& imgfetch --timeout 10000 --name menu {{.Base}}/boot.ipxe?own=1 ${}|| exit 1 ${}&& chain --autofree menu ${}|| exit 0 && exit 1 || goto signed
{{end}}`))

// menuOptions are what the database adds to the menu.
type menuOptions struct {
	States  map[string]entryState // on/off and extra kernel arguments; nil = every entry is on
	Timeout int                   // seconds until the local disk boots, 0 = wait forever

	SecureBoot bool // UEFI machines come with the signed iPXE
	Own        bool // the iPXE that asks is ours, started by the signed one
	Key        bool // there is a key to enroll
}

// menuOrder sorts entries as the menu and the web UI list them: by category, then by name (or sort),
// upper and lower case alike.
func menuOrder(entries []*Entry) []*Entry {
	return slices.SortedStableFunc(slices.Values(entries), func(a, b *Entry) int {
		return cmp.Or(slices.Index(categories, a.Category)-slices.Index(categories, b.Category), strings.Compare(strings.ToLower(cmp.Or(a.Sort, a.Name)), strings.ToLower(cmp.Or(b.Sort, b.Name))))
	})
}

// writeMenu writes boot.ipxe: the entries that are on and complete, grouped by category,
// with the version in the name. An entry for one arch only is listed on that arch only.
// ${server} is the base URL.
func writeMenu(w io.Writer, ip net.IP, base string, entries []*Entry, data string, opt menuOptions) error {
	var items, sections []string
	advanced := false // an image has advanced options
	group := ""
	for _, e := range menuOrder(entries) {
		st, ok := opt.States[e.ID]
		if opt.States != nil && (!ok || !st.Enabled) {
			continue
		}
		if e.missing(data) {
			continue
		}
		langs := []*Entry{e}
		if e.Languages != nil {
			if langs = startable(entries, opt.States, e, data); langs[0] != e { // it is in the row of the first
				continue
			}
		}
		label := e.Name
		if e.downloads() {
			v := installed(data, e.files())
			if v == "" {
				continue
			}
			if e.Uses == "" && !e.systems() && len(langs) == 1 { // else it is the version of another image, or of several systems or languages
				label += " " + v
			}
		}
		url := base + "/files/" + e.ID
		if e.iso != nil {
			url += "/" + e.iso.stamp()
		}
		if b, err := os.ReadFile(filepath.Join(data, "entries", e.files(), "current", cmdlineFile)); err == nil {
			st.Args = strings.TrimSpace(string(b) + " " + st.Args)
		}
		if e.systems() {
			ready := e.ready(data, st.Picked)
			if len(ready) == 0 {
				continue
			}
			if len(ready) == 1 {
				st.Args = strings.TrimSpace(ready[0].Args + " " + st.Args)
			}
		}
		lines, err := e.ipxe(url, st.Args)
		if err != nil {
			slog.Error("menu", "image", e.ID, "err", err)
			continue
		}
		if e.CustomFiles {
			lines = loadCustom + lines
		}
		choices, def := allChoices(langs, opt.States, data)
		if e.Category != group {
			group = e.Category
			items = append(items, "item --gap", "item --gap "+strings.ToUpper(group[:1])+group[1:])
		}
		unsigned := opt.SecureBoot && !e.signed(data)
		platform := "${platform}"
		if unsigned {
			platform = "${mode}"
			lines = notSigned + lines
		}
		item := func(what string) string {
			if len(e.Arch) == 1 {
				return "iseq " + platform + " " + map[string]string{"bios": "pcbios", "efi": "efi"}[e.Arch[0]] + " && item " + what + " ||"
			}
			if unsigned {
				return "iseq ${mode} signed || item " + what
			}
			return "item " + what
		}
		// ${} is an empty word: iPXE joins the words with one space each
		sign := ""
		if def < 0 { // it has advanced options
			advanced, sign = true, " ${} ${adv}"
		} else if len(choices) > 1 { // it opens a submenu
			sign = " ${} >"
		}
		line := []string{item(e.ID + " " + label + sign)}
		if unsigned && !slices.Equal(e.Arch, []string{"bios"}) {
			line = append(line, "iseq ${mode} signed && item --gap "+label+" (needs Secure Boot off) ||")
		}
		// with Hardware scan in the menu, too, both are behind its line, called Hardware
		scan := -1
		if e.ID == "hwtest" {
			scan = slices.IndexFunc(items, func(i string) bool { return strings.HasPrefix(i, "item hwinfo ") })
		}
		if scan < 0 {
			items = append(items, line...)
		}
		var picks, boots []string
		for _, c := range choices {
			from := url
			if c.of != e {
				from = base + "/files/" + c.of.ID
			}
			lines, _ := e.ipxe(from+c.dir, strings.TrimSpace(c.args+" "+st.Args)) // the same template as above
			if unsigned {
				lines = notSigned + lines
			}
			name := c.name
			if scan >= 0 {
				name = "Test " + name
			}
			picks, boots = append(picks, item(c.id+" "+name)), append(boots, ":"+c.id+"\n"+lines)
		}
		switch {
		case len(choices) == 0 || def < 0:
			sections = append(sections, ":"+e.ID+"\n"+lines)
		case len(choices) == 1:
			sections = append(sections, ":"+e.ID+"\nset target "+choices[0].id+"\n"+startPicked)
		case scan >= 0:
			items[scan] = "item /hardware Hardware ${} >"
			picks = append(append([]string{"item hwinfo Show hardware"}, picks...), line[1:]...)
			sections = append(sections, submenu("/hardware", "/hardware", "Hardware", choices[def].id, picks))
		default: // it waits for a key: a next boot has to name the choice (target in clients.go)
			sections = append(sections, submenu(e.ID, e.ID, label, choices[def].id, picks))
		}
		if def < 0 {
			sections = append(sections, submenu("/page/"+e.ID, e.ID, label, e.ID, append([]string{"item " + e.ID + " Start normally"}, picks...)))
		}
		sections = append(sections, boots...)
	}
	if opt.Key && !opt.Own { // below the tools
		items = append(items, "iseq ${mode} signed && item /enroll Enroll the Secure Boot key of PXEChamp ||")
		sections = append(sections, enrollSection)
	}
	if advanced { // no entry has an empty ID, so none has this label
		items = append(items, "item --gap", "isset ${adv} && item --key t /view [t] = back to the normal menu || item --key t /view [t] = advanced options")
		sections = append(sections, viewSection)
	}
	return menuTemplate.Execute(w, map[string]any{"IP": ip, "Base": base, "Version": ipxeVersionHex, "Items": items, "Sections": sections,
		"TextColours": textColours, "GraphicsColours": graphicsColours, "Timeout": opt.Timeout, "SecureBoot": opt.SecureBoot, "Own": opt.Own, "Key": opt.Key})
}

// The colours of the marked line (pair 2). Graphics: the gold of the theme Champ with dark text; 3 and 5
// are numbers that no other pair of iPXE uses. No --basic: the default colour also ends bold, which
// would turn the dark text grey. Text mode: white on brown, and no RGB, whose numbers it takes for
// other colours.
const (
	graphicsColours = "colour --rgb 0xe8b020 3 && colour --rgb 0x1a1408 5 && cpair --foreground 5 --background 3 2 ||"
	textColours     = "cpair --foreground 7 --background 3 2 ||"
)

// pictureMargins keep the text of iPXE off the edges and off the QR code on the right.
const pictureMargins = "--left 32 --right 232 --top 32 --bottom 32"

// submenu returns the section of the page of image id: what is picked there starts, Back (or Esc)
// goes to the menu with the image marked. It waits for a key, with def marked.
func submenu(label, id, title, def string, items []string) string {
	return ":" + label + "\nmenu " + title + "\n" + strings.Join(items, "\n") + "\nitem --gap\nitem menu Back\n" +
		"set back menu\nset mark " + id + "\nchoose --default " + def + " target || goto /now\niseq ${target} menu && goto menu ||\nclear mark ||\n" + startPicked
}

// viewSection is where the key t leads: to the other view, with the same image marked. An iPXE
// without our patch marks the first.
const viewSection = `:/view
isset ${adv} && clear adv || set adv >
isset ${marked} && set mark ${marked} || set mark local
goto menu
`

// enrollSection leads to MokManager, which finds the certificate on a disk that iPXE shows it.
const enrollSection = `:/enroll
imgfree
echo With the Secure Boot key of PXEChamp, its own iPXE starts on this machine.
echo Then the web UI shows the screen of this machine. Once per machine:
echo
echo 0. Open the page of this machine in the web UI: it shows these steps, too.
echo 1. In the blue screen press any key within 10 seconds.
echo 2. Enroll key from disk, iPXE, pxechamp.cer
echo 3. View key 0: compare the fingerprint with the one on that page.
echo 4. Continue, Yes, Reboot
echo
prompt --key e Press e to go on, any other key to go back to the menu || goto menu
imgfetch --timeout 10000 ${server}/client/pxechamp.cer || goto failed
chain --autofree --timeout 60000 ${server}/client/mmx64.efi || goto failed
imgfree
chain --replace --autofree --timeout 10000 ${server}/boot.ipxe || goto menu
`

// notSigned is the start of the section of an image that does not start with Secure Boot on: a
// next boot goes there without the menu.
const notSigned = "iseq ${mode} signed && goto unsigned ||\n"

const startPicked = "chain --autofree --timeout 10000 ${server}/client/picked?mac=${netX/mac}&entry=${target} ||\ngoto ${target}\n"

// ipxeVersionHex is ${version:hex} of the embedded iPXE, read from its SBAT line
// "ipxe,1,iPXE,snponly.efi,2.0.0 (g12798),https://ipxe.org".
var ipxeVersionHex = func() string {
	b, _ := ipxe.Files.ReadFile("bin/snponly.efi")
	return ipxeVersion(b)
}()

func ipxeVersion(b []byte) string {
	_, v, _ := strings.Cut(string(b), "iPXE,snponly.efi,")
	v, _, _ = strings.Cut(v, ",")
	h := hex.EncodeToString([]byte(v))
	var parts []string
	for i := 0; i < len(h); i += 2 {
		parts = append(parts, h[i:i+2])
	}
	return strings.Join(parts, ":")
}
