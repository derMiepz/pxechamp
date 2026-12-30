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
	build                          int // the oldest build of Windows 10 and later it is made for, 0 = each
	models                         []infModels
	catalogs, programs             []string
}

// infModels are the hardware IDs in one list of models, none when it is only for a PC or only for a server.
type infModels struct {
	build int
	ids   []string
}

var (
	infAMD64  = regexp.MustCompile(`(?i)NTamd64`)
	infARM64  = regexp.MustCompile(`(?i)NTarm64`)
	infWiFi   = regexp.MustCompile(`(?im)^\s*\*IfType\s*=\s*"?71\b`) // IF_TYPE_IEEE80211
	infString = regexp.MustCompile(`%[^%]*%`)
	infTyped  = regexp.MustCompile(`(?i)^NTamd64\.\d+\.\d+\.\w`)
	// in the .cat file: for which Windows Microsoft has certified it, from RS1 (1607) to names like 24H2
	infTested = regexp.MustCompile(`_v100_X64_(RS\d|\d\dH\d|Vb)`)
	// a folder of virtio-win, whose .inf files name an older Windows
	infFolder = regexp.MustCompile(`(?i)(?:^|[^0-9a-z])(w10|w11|2k16|2k19|2k22|2k25)(?:[^0-9a-z]|$)`)
	infDate   = regexp.MustCompile(`^(\d{1,2})/(\d{1,2})/(\d{4})$`)
)

// readINF reads the .inf file name in dir. What it does not understand stays empty.
func readINF(dir, name string) inf {
	b, _ := os.ReadFile(filepath.Join(dir, name))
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
			list := infModels{build: infBuild(system)}
			for _, d := range sections[strings.ToLower(strings.TrimSpace(models)+"."+system)] {
				for id := range strings.SplitSeq(strings.ToUpper(say(d[1])), ",") {
					if id = strings.TrimSpace(id); strings.Contains(id, `\`) && !infTyped.MatchString(system) {
						list.ids = append(list.ids, id)
					}
				}
				if s := say(d[0]); !slices.Contains(i.devices, s) {
					i.devices = append(i.devices, s)
				}
			}
			i.models = append(i.models, list)
		}
	}
	if len(builds) > 0 {
		i.build = max(slices.Min(builds), i.madeFor(dir, name))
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

// madeFor returns the oldest build that the driver in the .inf file name in dir was made for, 0 = nothing says it. The .inf file
// itself often takes an older one, too.
func (i inf) madeFor(dir, name string) (build int) {
	if m := infFolder.FindStringSubmatch(filepath.Dir(name)); m != nil {
		build = infReleases[strings.ToLower(m[1])]
	}
	dir = filepath.Join(dir, filepath.Dir(name))
	list, _ := os.ReadDir(dir)
	for _, f := range list {
		if !slices.ContainsFunc(i.catalogs, func(c string) bool { return strings.EqualFold(c, f.Name()) }) {
			continue
		}
		b, _ := os.ReadFile(filepath.Join(dir, f.Name()))
		tested := []int{}
		for _, m := range infTested.FindAllSubmatch(bytes.ReplaceAll(b, []byte{0}, nil), -1) {
			if n := infReleases[strings.ToLower(string(m[1]))]; n > 0 {
				tested = append(tested, n)
			}
		}
		if len(tested) > 0 {
			build = slices.Min(tested)
		}
	}
	return build
}

// inWinPE tells whether WinPE needs the driver before the setup: to reach PXEChamp, or to see the disks.
func (i inf) inWinPE() bool {
	return i.amd64 && slices.Contains([]string{"net", "scsiadapter", "hdc"}, strings.ToLower(i.class))
}

// ids returns the hardware IDs of the driver in a build of Windows, that takes its newest list.
func (i inf) ids(build int) (ids []string) {
	newest := -1
	for _, m := range i.models {
		if m.build <= build && m.build >= newest {
			if m.build > newest {
				newest, ids = m.build, nil
			}
			ids = append(ids, m.ids...)
		}
	}
	return ids
}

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
	{28000, "11 26H1"}, {26200, "11 25H2"}, {26100, "11 24H2"}, {22621, "11 22H2"}, {22000, "11"}, {20348, "Server 2022"}, {19041, "10 2004"}, {18362, "10 1903"},
	{17763, "10 1809"}, {17134, "10 1803"}, {16299, "10 1709"}, {15063, "10 1703"}, {14393, "10 1607"}, {10240, "10"},
}

// infReleases are the names of the builds in .cat files, and in the folders of virtio-win.
var infReleases = map[string]int{
	"rs1": 14393, "rs2": 15063, "rs3": 16299, "rs4": 17134, "rs5": 17763, "19h1": 18362, "vb": 19041, "21h2": 20348, "22h2": 22621, "24h2": 26100,
	"25h2": 26200, "26h1": 28000, "w10": 10240, "2k16": 14393, "2k19": 17763, "2k22": 20348, "w11": 22000, "2k25": 26100,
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
