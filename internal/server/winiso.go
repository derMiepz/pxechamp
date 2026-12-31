package server

import (
	"cmp"
	"errors"
	"io"
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/wubbl0rz/pxechamp/internal/wim"
)

// An ISO of Windows that somebody drops in starts like the Windows entries (windows.go). Its install.wim
// says which Windows it is; setup asks for the edition itself.

// winInfo is what a look into the ISO of a Windows says.
type winInfo struct {
	Build    int      `json:"build"`
	Editions []string `json:"editions"`
	// Unattended: from Windows 10 1607 on, whose PowerShell can set a password, when the name of an edition says
	// which it is, and when it has a language: the answer file names it.
	Unattended bool `json:"unattended"`
}

// win24H2 is the build of Windows 11 24H2 and Server 2025: the first whose WinPE can reach a share on another
// port than 445, and whose setup knows /InstallDrivers.
const win24H2 = 26100

var (
	winProduct = regexp.MustCompile(`^Windows (Server \d{4}(?: R2)?|\d+(?:\.\d)?)\b`)
	winRelease = regexp.MustCompile(`(?i)(?:^|[^0-9a-z])(\d\dH\d)(?:[^0-9a-z]|$)`) // in the name of the file: the build does not always tell
)

// inspectWindows looks into an ISO with sources/boot.wim.
func (info *isoInfo) inspectWindows(img fs.FS, file string) {
	info.known, info.Rule = true, "windows"
	w, err := readInstallWIM(img)
	if err != nil {
		info.Problem = "Can't start this Windows: " + err.Error() + "."
		return
	}
	win := winInfo{Unattended: true}
	names := map[string]bool{}
	product, server := "", false
	for _, i := range w.Images {
		if i.Type != "Client" && !strings.HasPrefix(i.Type, "Server") { // an ESD file has the setup, too
			continue
		}
		m := winProduct.FindString(i.Name)
		switch {
		case i.Arch == 12: // ARM64
			info.Problem = noARM
			return
		case i.Arch != 9:
			info.Problem = "Can't start this Windows: only the one for 64-bit PCs works."
			return
		case i.Build < 10240 || m == "":
			info.Problem = "Can't start this Windows: only Windows 10, 11 and Server 2016 or newer work."
			return
		}
		if isServer := i.Type != "Client"; product == "" || server == isServer { // of both kinds the first one, like Unattended
			win.Unattended = win.Unattended && i.Build >= 14393 && !names[i.Name] && i.Language != ""
			names[i.Name] = true
			product, win.Build, server = m, i.Build, isServer
		}
		if e := strings.TrimSpace(strings.TrimPrefix(cmp.Or(i.Display, i.Name), m)); e != "" && !slices.Contains(win.Editions, e) {
			win.Editions = append(win.Editions, e)
		}
	}
	if product == "" {
		info.Problem = "Can't start this Windows: there is none in its install file."
		return
	}
	info.Name, info.Same = product, ""
	if m := winRelease.FindStringSubmatch(file); m != nil {
		info.Name += " " + strings.ToUpper(m[1])
	} else if !server {
		info.Name += " " + strconv.Itoa(win.Build)
	}
	info.Windows, info.Server, info.RAM, info.Arch = &win, server, 4, []string{"bios", "efi"}
	switch product {
	case "Windows 10":
		info.Same = "windows-10-pro"
	case "Windows 11":
		info.Same, info.Arch = "windows-11-pro", []string{"efi"}
	case "Windows Server 2019", "Windows Server 2022", "Windows Server 2025":
		info.Same = strings.ReplaceAll(strings.ToLower(product), " ", "-")
	}
}

// readInstallWIM opens the file with the editions, after a look whether all is there that wimboot and setup need.
func readInstallWIM(img fs.FS) (*wim.WIM, error) {
	for _, name := range []string{"boot/bcd", "boot/boot.sdi", "setup.exe"} {
		if !exists(img, name) {
			return nil, errors.New("the ISO has no " + name)
		}
	}
	if exists(img, "sources/install.swm") {
		return nil, errors.New("its install file is split into parts")
	}
	for _, name := range []string{"sources/install.wim", "sources/install.esd"} {
		name, st := findFile(img, name)
		if st == nil {
			continue
		}
		f, err := img.Open(name)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		r, ok := f.(io.ReaderAt)
		if !ok {
			return nil, errors.New(name + " can't be read")
		}
		return wim.Open(r, st.Size())
	}
	return nil, errors.New("the ISO has no sources/install.wim or install.esd")
}
