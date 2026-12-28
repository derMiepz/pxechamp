package server

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

// inf is what the .inf file of a Windows driver says about it.
type inf struct {
	class, provider, version, date string
	devices                        []string // names, for x86_64
	amd64, arm64                   bool
	build                          int // the oldest build of Windows 10 and later it is for, 0 = each
	catalogs, programs             []string
}

var (
	infAMD64  = regexp.MustCompile(`(?i)NTamd64`)
	infARM64  = regexp.MustCompile(`(?i)NTarm64`)
	infWiFi   = regexp.MustCompile(`(?im)^\s*\*IfType\s*=\s*"?71\b`) // IF_TYPE_IEEE80211
	infString = regexp.MustCompile(`%[^%]*%`)
	infDate   = regexp.MustCompile(`^(\d{1,2})/(\d{1,2})/(\d{4})$`)
)

// readINF reads the .inf file name. What it does not understand stays empty.
func readINF(name string) inf {
	b, _ := os.ReadFile(name)
	text := infText(b)
	sections := map[string][][2]string{} // lines as key and value, by the name in lower case
	section := ""
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(infComment(line))
		if name, ok := strings.CutPrefix(line, "["); ok {
			name, _, _ = strings.Cut(name, "]")
			section = strings.ToLower(strings.TrimSpace(name))
		} else if line != "" {
			k, v, _ := strings.Cut(line, "=")
			sections[section] = append(sections[section], [2]string{strings.TrimSpace(k), strings.TrimSpace(v)})
		}
	}
	words := map[string]string{"%%": "%"}
	for _, l := range sections["strings"] {
		words["%"+strings.ToLower(l[0])+"%"] = unquote(l[1])
	}
	say := func(s string) string {
		return infString.ReplaceAllStringFunc(unquote(s), func(w string) string { return cmp.Or(words[strings.ToLower(w)], w) })
	}

	i := inf{amd64: infAMD64.MatchString(text), arm64: infARM64.MatchString(text)}
	for _, l := range sections["version"] {
		switch k := strings.ToLower(l[0]); {
		case k == "class":
			i.class = say(l[1])
		case k == "provider":
			i.provider = say(l[1])
		case k == "driverver":
			date, version, _ := strings.Cut(say(l[1]), ",")
			i.version = strings.TrimSpace(version)
			if m := infDate.FindStringSubmatch(strings.TrimSpace(date)); m != nil {
				i.date = fmt.Sprintf("%s-%02s-%02s", m[3], m[1], m[2])
			}
		case strings.HasPrefix(k, "catalogfile"):
			i.catalogs = append(i.catalogs, say(l[1]))
		}
	}
	if strings.EqualFold(i.class, "Net") && infWiFi.MatchString(text) {
		i.class = "Wi-Fi"
	}
	builds := []int{}
	for _, l := range sections["manufacturer"] {
		models, systems, _ := strings.Cut(cmp.Or(l[1], l[0]), ",")
		for system := range strings.SplitSeq(systems, ",") {
			if system = strings.TrimSpace(system); !infAMD64.MatchString(system) {
				continue
			}
			builds = append(builds, infBuild(system))
			for _, d := range sections[strings.ToLower(strings.TrimSpace(models)+"."+system)] {
				if s := say(d[0]); !slices.Contains(i.devices, s) {
					i.devices = append(i.devices, s)
				}
			}
		}
	}
	if len(builds) > 0 {
		i.build = slices.Min(builds)
	}
	for _, s := range []string{"sourcedisksfiles", "sourcedisksfiles.amd64"} {
		for _, l := range sections[s] {
			if f := say(l[0]); strings.EqualFold(filepath.Ext(f), ".sys") {
				i.programs = append(i.programs, f)
			}
		}
	}
	return i
}

// network tells whether WinPE needs the driver to reach PXEChamp.
func (i inf) network() bool { return strings.EqualFold(i.class, "Net") && i.amd64 }

// problem says why Windows can not use the driver, "" = it can. files: what is in its folder, in lower case.
func (i inf) problem(files map[string]bool) string {
	there := func(name string) bool {
		name = strings.ToLower(name)
		return files[name] || files[name[:max(len(name)-1, 0)]+"_"] // packed, as on a CD
	}
	if !i.amd64 {
		if i.arm64 {
			return "Only for ARM"
		}
		return "Only for 32-bit Windows"
	}
	for _, p := range i.programs {
		if !there(p) {
			return p + " is missing"
		}
	}
	if !slices.ContainsFunc(i.catalogs, there) {
		return "Not signed (no .cat file): Windows does not take it"
	}
	return ""
}

var windowsNames = []struct {
	build int
	name  string
}{
	{28000, "11 26H1"}, {26100, "11 24H2"}, {22621, "11 22H2"}, {22000, "11"}, {20348, "Server 2022"}, {19041, "10 2004"}, {18362, "10 1903"},
	{17763, "10 1809"}, {17134, "10 1803"}, {16299, "10 1709"}, {15063, "10 1703"}, {14393, "10 1607"}, {10240, "10"},
}

// windows names the oldest Windows for the driver, "" = each.
func (i inf) windows() string {
	if i.build <= 10240 {
		return ""
	}
	for _, w := range windowsNames {
		if w.build == i.build {
			return "Windows " + w.name
		}
	}
	return "Windows build " + strconv.Itoa(i.build)
}

// infBuild returns the build in the name of a system like NTamd64.10.0...22000.
func infBuild(system string) int {
	parts := strings.Split(system, ".")
	if len(parts) < 6 || parts[1] != "10" {
		return 0
	}
	n, _ := strconv.Atoi(parts[5])
	return n
}

func infText(b []byte) string {
	if len(b) > 1 && b[0] == 0xff && b[1] == 0xfe {
		u := make([]uint16, len(b)/2-1)
		binary.Decode(b[2:], binary.LittleEndian, u)
		return string(utf16.Decode(u))
	}
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	return strings.ToValidUTF8(string(bytes.ReplaceAll(b, []byte{0}, nil)), "?")
}

// infComment cuts off what is behind a semicolon that is not in quotes.
func infComment(line string) string {
	quoted := false
	for i, c := range line {
		if c == '"' {
			quoted = !quoted
		} else if c == ';' && !quoted {
			return line[:i]
		}
	}
	return line
}

func unquote(s string) string {
	if len(s) > 1 && s[0] == '"' && s[len(s)-1] == '"' {
		return strings.ReplaceAll(s[1:len(s)-1], `""`, `"`)
	}
	return s
}
