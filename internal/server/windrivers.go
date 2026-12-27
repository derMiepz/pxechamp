package server

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/wubbl0rz/pxechamp/internal/cab"
)

// Drivers that Windows does not have, in DATA/drivers: folders of the user, and in microsoft/ what
// PXEChamp downloads from the Update Catalog of Microsoft. WinPE gets those of network cards in
// drivers.cab, as it has no network before, and setup.exe all of them from the share.
const (
	driversDir = "drivers"
	driversCab = "drivers.cab"
)

// catalogDrivers are the drivers to download: a name for the folder, and the card.
var catalogDrivers = []struct{ name, card string }{
	{"rtl8127", `PCI\VEN_10EC&DEV_8127&REV_05`},
	{"rtl8127ap", `PCI\VEN_10EC&DEV_8127&REV_04`}, // with remote management, a driver of its own
}

var (
	updateCatalog = "https://www.catalog.update.microsoft.com"
	catalogMu     sync.Mutex // both Windows entries want the same drivers

	catalogRow  = regexp.MustCompile(`(?s)<tr id="([0-9a-f-]{36})_R\d+".*?</tr>`)
	catalogCell = regexp.MustCompile(`(?s)<td[^>]*_C(\d)_R\d+">(.*?)</td>`)
	catalogURL  = regexp.MustCompile(`\.url = '(https://[a-z0-9.-]+\.(?:windowsupdate|microsoft)\.com/[^']+\.cab)'`)
	catalogSum  = regexp.MustCompile(`\.sha256 = '([^']+)'`)
)

func catalogDir(data string) string { return filepath.Join(data, driversDir, "microsoft") }

// missingDrivers returns the names of the catalogDrivers that are not there.
func missingDrivers(data string) (names []string) {
	for _, d := range catalogDrivers {
		if dirs, _ := filepath.Glob(filepath.Join(catalogDir(data), d.name+"_*")); len(dirs) == 0 {
			names = append(names, d.name)
		}
	}
	return names
}

// updateDrivers brings the catalogDrivers to their newest version. One that fails stays as it is.
func updateDrivers(ctx context.Context, data string, logf func(string)) {
	catalogMu.Lock()
	defer catalogMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 2*hookTimeout)
	defer cancel()
	for _, d := range catalogDrivers {
		if version, err := updateDriver(ctx, data, d.name, d.card); err != nil {
			logf("the driver " + d.name + " of the Microsoft Update Catalog: " + err.Error())
		} else if version != "" {
			logf("the driver " + d.name + " " + version + " is new")
		}
	}
}

// updateDriver returns the version when it is a new one.
func updateDriver(ctx context.Context, data, name, card string) (string, error) {
	h := hostAPI{ctx: ctx}
	page, err := h.get(updateCatalog+"/Search.aspx?q="+url.QueryEscape(card), "")
	if err != nil {
		return "", err
	}
	id, version := newestDriver(page)
	if id == "" {
		return "", errors.New("the search finds none for Windows 11")
	}
	dir := filepath.Join(catalogDir(data), name+"_"+version)
	if _, err := os.Stat(dir); err == nil {
		return "", nil
	}
	form := url.Values{"updateIDs": {`[{"size":0,"languages":"","uidInfo":"` + id + `","updateID":"` + id + `"}]`}}
	_, b, err := h.fetch(updateCatalog+"/DownloadDialog.aspx", map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, []byte(form.Encode()))
	if err != nil {
		return "", err
	}
	u, want := catalogURL.FindSubmatch(b), catalogSum.FindSubmatch(b)
	if u == nil || want == nil {
		return "", errors.New("no address or checksum for " + version)
	}
	packed, err := h.get(string(u[1]), "")
	if err != nil {
		return "", err
	}
	if sum := sha256.Sum256([]byte(packed)); base64.StdEncoding.EncodeToString(sum[:]) != string(want[1]) {
		return "", fmt.Errorf("checksum mismatch for %s", u[1])
	}
	files, err := cab.Files([]byte(packed))
	if err != nil {
		return "", fmt.Errorf("%s: %w", u[1], err)
	}
	old, _ := filepath.Glob(filepath.Join(catalogDir(data), name+"_*"))
	tmp := filepath.Join(data, "tmp", name)
	defer os.RemoveAll(tmp)
	if err := errors.Join(os.MkdirAll(tmp, 0o755), os.MkdirAll(catalogDir(data), 0o755)); err != nil {
		return "", err
	}
	for _, f := range files {
		if !validFile.MatchString(f.Name) {
			return "", fmt.Errorf("%s has a file %q", u[1], f.Name)
		}
		if err := os.WriteFile(filepath.Join(tmp, f.Name), f.Data, 0o644); err != nil {
			return "", err
		}
	}
	if len(driverFolders(tmp)) == 0 {
		return "", fmt.Errorf("%s has no driver of a network card", u[1])
	}
	if err := errors.Join(syncFS(tmp), os.Rename(tmp, dir)); err != nil {
		return "", err
	}
	for _, o := range old {
		os.RemoveAll(o)
	}
	return version, nil
}

// newestDriver returns the id and the version of the newest driver for Windows 11 24H2 and later
// in a page of results.
func newestDriver(page string) (id, version string) {
	for _, row := range catalogRow.FindAllStringSubmatch(page, -1) {
		cells := map[string]string{}
		for _, c := range catalogCell.FindAllStringSubmatch(row[0], -1) {
			cells[c[1]] = strings.Join(strings.Fields(c[2]), " ")
		}
		if v := cells["5"]; strings.Contains(cells["2"], "Windows 11 Client, version 24H2 and later, Upgrade") &&
			versionRE.MatchString(v) && (version == "" || semverCompare(v, version) > 0) {
			id, version = row[1], v
		}
	}
	return id, version
}

// driverFolders returns the folders below dir with a driver of a network card for x86_64.
func driverFolders(dir string) (dirs []string) {
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && isINF(p) && !slices.Contains(dirs, filepath.Dir(p)) && readINF(p).network() {
			dirs = append(dirs, filepath.Dir(p))
		}
		return nil
	})
	return dirs
}

// driverFiles returns the files of the driver in dir, by their path there. A folder in it with an .inf is another driver.
func driverFiles(dir string) (files []string) {
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && p != dir && hasINF(p) {
			return fs.SkipDir
		}
		switch strings.ToLower(filepath.Ext(p)) {
		case ".pdb", ".cab", ".zip": // for debugging, or not unpacked
		default:
			if rel, err := filepath.Rel(dir, p); err == nil && d.Type().IsRegular() {
				files = append(files, rel)
			}
		}
		return nil
	})
	return files
}

// packDrivers returns drivers.cab. Each driver has a folder of its own in there: wimboot puts all
// its files into one, where two drivers could have files of the same name.
func packDrivers(data string) []byte {
	var files []cab.File
	for i, dir := range driverFolders(filepath.Join(data, driversDir)) {
		for _, name := range driverFiles(dir) {
			b, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				slog.Warn("windows driver left out", "err", err)
				continue
			}
			files = append(files, cab.File{Name: fmt.Sprintf(`%d\%s`, i+1, strings.ReplaceAll(name, "/", `\`)), Data: b})
		}
	}
	return cab.Pack(files)
}

// hasDrivers tells whether there is any driver for setup.exe.
func hasDrivers(data string) bool { return hasINF(filepath.Join(data, driversDir)) }

func hasINF(dir string) (found bool) {
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && isINF(p) {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

// withDrivers is a medium with DATA/drivers as its folder drivers.
type withDrivers struct {
	fs.FS
	data string
}

func (w withDrivers) Open(name string) (fs.File, error) {
	if name == driversDir || strings.HasPrefix(name, driversDir+"/") {
		if rest := strings.TrimPrefix(strings.TrimPrefix(name, driversDir), "/"); rest != "" {
			return os.OpenInRoot(filepath.Join(w.data, driversDir), filepath.FromSlash(rest))
		}
		return os.Open(filepath.Join(w.data, driversDir))
	}
	return w.FS.Open(name)
}
