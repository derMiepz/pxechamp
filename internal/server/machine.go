package server

import (
	"bytes"
	"cmp"
	"encoding/hex"
	"regexp"
	"strings"
	"unicode"
)

// smbiosQuery is what the menu tells about a machine, for readMachine: hex, since a value can hold
// anything. type.offset.0 is a string of an SMBIOS structure: 1 is the system, 2 the mainboard.
const smbiosQuery = "smbios=${manufacturer:hexraw}.${product:hexraw}.${smbios/1.6.0:hexraw}.${smbios/1.26.0:hexraw}.${serial:hexraw}.${smbios/2.4.0:hexraw}.${smbios/2.5.0:hexraw}.${uuid:hexraw}"

// readMachine returns maker and model of a machine as people know them, its serial number, and an id when it is
// certain that no other machine has the same: a UUID and a serial number that both look real.
func readMachine(smbios string) (model, serial, id string) {
	var f [7]string
	parts := strings.SplitN(smbios, ".", len(f)+2)
	for i, h := range parts {
		if b, err := hex.DecodeString(h); err == nil && i < len(f) {
			f[i] = cleanSMBIOS(string(b))
		}
	}
	if len(parts) > len(f) && realUUID(parts[len(f)]) && f[4] != "" {
		id = parts[len(f)] + " " + f[4]
	}
	maker, product, version, family, serial, boardMaker, board := shortMaker(f[0]), f[1], f[2], f[3], f[4], f[5], f[6]
	if maker == "Lenovo" { // product is the type number, like 10T8S0AB00
		product = cmp.Or(version, family, product)
	}
	if product == "" { // home-built
		maker, product = cmp.Or(shortMaker(boardMaker), maker), board
	}
	if n := len(maker); len(product) >= n && strings.EqualFold(product[:n], maker) {
		return maker + product[n:], serial, id
	}
	return strings.TrimSpace(maker + " " + product), serial, id
}

// realUUID: not one that a maker of cheap boards puts into all of them. Those count up, or repeat a few bytes.
func realUUID(s string) bool {
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != 16 {
		return false
	}
	seen, steps := map[byte]bool{}, 0
	for i, x := range b {
		seen[x] = true
		if i > 0 && x-b[i-1] <= 1 {
			steps++
		}
	}
	return len(seen) >= 8 && steps < 6 && bytes.Count(b, []byte{0}) < 6 && !strings.Contains(s, "12345678") && !strings.Contains(s, "78563412")
}

// noValue is what makers leave in a field they do not fill. Also the VMs of QEMU, where the MAC says
// more (Proxmox), and the numbers MSI has for its mainboards, which have a name as well.
var noValue = regexp.MustCompile(`(?i)^(to be filled by .*|default( string)?|system (manufacturer|product name|version|serial number)|` +
	`o\.?e\.?m\.?|none|null|n/?a|not (specified|available|applicable|defined)|unknown|invalid|empty|super server|` +
	`qemu|standard pc .*|ms-[0-9a-f]{4}|[-0x.* ]+|0?123456789.*)$`)

// cleanSMBIOS returns a value of the firmware as plain text, "" when it says nothing.
func cleanSMBIOS(s string) string {
	if s = plainText(s, 64); noValue.MatchString(s) {
		return ""
	}
	return s
}

// plainText keeps what is printable of s, at most length characters.
func plainText(s string, length int) string {
	s = strings.Map(func(r rune) rune {
		if r == unicode.ReplacementChar || !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
	r := []rune(strings.Join(strings.Fields(s), " "))
	return strings.TrimSpace(string(r[:min(len(r), length)]))
}

// plainLines is plainText with its lines.
func plainLines(s string, length int) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = plainText(l, length)
	}
	r := []rune(strings.TrimSpace(strings.Join(lines, "\n")))
	return strings.TrimSpace(string(r[:min(len(r), length)]))
}

// shortMakers: how a name starts, and what people say.
var shortMakers = [][2]string{
	{"lenovo", "Lenovo"}, {"dell", "Dell"}, {"hewlett packard enterprise", "HPE"}, {"hewlett", "HP"}, {"asus", "ASUS"},
	{"giga", "Gigabyte"}, {"micro-star", "MSI"}, {"super", "Supermicro"}, {"intel", "Intel"}, {"fujitsu", "Fujitsu"}, {"innotek", "VirtualBox"},
}

var legalForm = regexp.MustCompile(`(?i)[\s,]+(inc|co|corp|corporation|ltd|limited|llc|gmbh|ag)\b.*$`)

func shortMaker(s string) string {
	for _, m := range shortMakers {
		if strings.HasPrefix(strings.ToLower(s), m[0]) {
			return m[1]
		}
	}
	return legalForm.ReplaceAllString(s, "")
}
