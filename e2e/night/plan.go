package main

import (
	"cmp"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// kase is one test in a process of its own, with one VM at a time. TestNight reads it as JSON.
type kase struct {
	ID      string
	Image   string
	Option  string // of the image, "" is what starts by itself
	Arch    string // bios, uefi, secure
	Kind    string // "" is the start, install, erase, zfs
	Needs   string // another image
	Release bool   // only by name, before a release
	Mem     int    // MiB
	Limit   int    // seconds
	Run     string // the test, when it is not TestNight
	Shell   string // or a script in src/
}

type entry struct {
	ID      string
	Shim    string
	Uses    string
	Screen  string
	Arch    []string
	Always  bool
	Options []struct {
		Name, File string
		Default    bool
	}
	resolves bool
}

var notID = regexp.MustCompile(`[^a-z0-9]+`)

// optionID is Option.id() of PXEChamp.
func optionID(name string) string {
	return strings.Trim(notID.ReplaceAllString(strings.ToLower(name), "-"), "-")
}

func readEntries(dir string) (all []entry, err error) {
	files, err := filepath.Glob(filepath.Join(dir, "*/entry.yaml"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var e entry
		if err := yaml.Unmarshal(b, &e); err != nil {
			return nil, err
		}
		e.ID = filepath.Base(filepath.Dir(f))
		_, err = os.Stat(filepath.Join(filepath.Dir(f), "resolve.js"))
		e.resolves = err == nil
		all = append(all, e)
	}
	return all, err
}

// memory is what an image needs, the others 4096 MiB.
var memory = map[string]int{"ubuntu-desktop": 8192, "ubuntu-desktop-26.04": 8192, "mint": 8192, "cachyos": 8192, "endeavouros": 6144, "manjaro": 8192, "artix": 6144, "bazzite": 5120, "slackware": 2048, "openbsd": 2048, "freedos": 512, "tinkeros": 2048, "void": 6144, "nobara": 12288, "gentoo": 4096, "kde-neon": 6144, "omarchy": 10240, "proxmox": 8192, "proxmox-datacenter-manager": 8192, "proxmox-mail-gateway": 8192, "proxmox-backup-server": 8192, "truenas": 8192,
	"tails": 8192, "kali": 2048, "parrot": 12288, "opensuse-leap": 6144, "rescuezilla": 5120, "ubuntu-server-24.04": 4608, "fedora": 5120, "fedora-rawhide": 5120,
	"almalinux-10": 5120, "almalinux-9": 5120, "rockylinux-10": 5120, "rockylinux-9": 5120, "oraclelinux-10": 5120, "hwtest": 3584, "clonezilla": 2048, "zfsbootmenu": 2048,
	"shredos": 2048, "quick-install": 2048, "alpine": 1024, "archlinux": 3072, "nixos": 3072, "gparted": 3072, "grml": 3072, "opensuse-tumbleweed": 4096,
	"debian-trixie": 1024, "debian-bookworm": 1024, "debian-forky": 1024, "debian-sid": 1024, "freebsd": 3072, "opnsense": 3072, "memtest": 3072, "netbootxyz": 3072}

// installs are the images that TestNight has answers for (answersFor).
var installs = regexp.MustCompile(`^(fedora|almalinux|rockylinux|debian|kali|ubuntu|opensuse|archlinux)`)

// limits are seconds, the others 900.
var limits = map[string]int{"proxmox": 1800, "proxmox-datacenter-manager": 1800, "proxmox-mail-gateway": 1800, "proxmox-backup-server": 1800, "truenas": 1800, "ubuntu-desktop": 1500, "ubuntu-desktop-26.04": 1500, "mint": 1500, "parrot": 1500, "opensuse-tumbleweed": 1800}

// short are the VM tests for each new commit.
var short = []string{"TestMenu", "TestSubmenus", "TestAdvanced", "TestNextBoot", "TestWaitMenu", "TestMachine", "TestOwnFails", "TestLoading", "TestLinuxScreen", "TestLinuxShell", "TestRestart", "TestShutdown"}

// shortNeeds are the images that they start.
var shortNeeds = map[string]string{"TestAdvanced": "debian-trixie", "TestNextBoot": "debian-trixie", "TestLinuxScreen": "debian-trixie", "TestLinuxShell": "archlinux", "TestLoading": "debian-trixie",
	"TestRestart": "debian-trixie", "TestShutdown": "systemrescue"}

func (n *night) plan() []kase {
	all := []kase{{ID: "go", Limit: 1800, Shell: `test -z "$(gofmt -l *.go e2e internal)"; go vet ./...; go vet -tags e2e ./e2e; GOARCH=arm64 go build -o /dev/null .; go test -count=1 -timeout 15m ./...`}}
	for _, t := range short {
		all = append(all, kase{ID: t, Run: "^" + t + "$", Needs: shortNeeds[t], Mem: 4096, Limit: 1800})
	}
	for _, e := range n.entries {
		if !e.resolves && e.Uses == "" || strings.HasPrefix(e.ID, "windows-") {
			continue
		}
		if e.ID == "quick-install" { // each of its systems has a version of its own
			for _, o := range e.Options {
				if strings.HasSuffix(o.File, ".img.xz") { // an image of its own
					continue
				}
				for _, arch := range []string{"bios", "uefi"} {
					c := kase{ID: "quick-" + optionID(o.Name) + "-" + arch, Image: e.ID, Option: o.File, Arch: arch, Mem: 2048, Limit: 1500,
						Run: "^TestQuickInstallAll$/^" + optionID(o.Name) + map[string]string{"uefi": "-uefi"}[arch] + "$"}
					all = append(all, c)
				}
			}
			continue
		}
		if e.ID == "home-assistant" {
			all = append(all, kase{ID: e.ID, Image: e.ID, Arch: "uefi", Mem: 4096, Limit: 1500, Run: "^TestQuickInstallWhole$"})
			continue
		}
		if e.ID == "hwinfo" { // on the kernel of Quick install
			all = append(all, kase{ID: e.ID, Image: e.Uses, Option: "linux", Arch: "uefi", Mem: 1024, Limit: 900, Run: "^TestHardwareInfo$"})
			continue
		}
		add := func(option, arch string) {
			c := kase{ID: e.ID + "-" + arch, Image: e.ID, Option: option, Arch: arch, Mem: memory[e.ID], Limit: limits[e.ID]}
			if option != "" {
				c.ID = e.ID + "-" + option + "-" + arch
			}
			if c.Mem == 0 {
				c.Mem = 4096
			}
			if c.Limit == 0 {
				c.Limit = 900
			}
			if e.Screen == "" || e.Screen == "no" { // only its files and its first screen
				c.Run = "^TestBoot$/^" + regexp.QuoteMeta(e.ID) + "$/^" + arch + "$"
			}
			all = append(all, c)
		}
		add("", "uefi")
		if slices.Contains(e.Arch, "bios") {
			add("", "bios")
		}
		if e.Shim != "" && e.Screen != "" && e.Screen != "no" {
			add("", "secure")
		}
		for _, o := range e.Options {
			if !o.Default && o.File == "" && e.ID != "hwtest" { // that one starts with its shortest
				add(optionID(o.Name), "uefi")
			}
		}
		if installs.MatchString(e.ID) {
			all = append(all, kase{ID: e.ID + "-install-uefi", Image: e.ID, Arch: "uefi", Kind: "install", Mem: max(cmp.Or(memory[e.ID], 4096), 2048), Limit: 4500})
		}
	}
	return append(all,
		kase{ID: "release-shredos-erase", Image: "shredos", Arch: "uefi", Kind: "erase", Release: true, Mem: 2048, Limit: 900},
		kase{ID: "release-zfsbootmenu-system", Image: "systemrescue-zfs", Needs: "zfsbootmenu", Arch: "uefi", Kind: "zfs", Release: true, Mem: 4096, Limit: 1200},
		kase{ID: "release-suite", Release: true, Run: ".", Mem: 8192, Limit: 8 * 3600})
}
