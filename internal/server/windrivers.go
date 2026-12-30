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
	"time"

	"github.com/wubbl0rz/pxechamp/internal/cab"
)

// Drivers that Windows does not have, in DATA/drivers: folders of the user, and in microsoft/ what
// PXEChamp downloads from the Update Catalog of Microsoft. WinPE gets those of network cards and disks in
// drivers.cab, as it has no network before, and setup.exe all of them from the share, an older one those of the cabinet.
// Each Windows gets only the ones made for it.
const (
	driversDir = "drivers"
	driversCab = "drivers.cab"
)

// Products as the catalog names them. The drivers for a server are for the Windows of a PC of the same age, too.
const (
	windows11    = "Windows 11 Client, version 24H2 and later, Upgrade"
	server2025Up = "Windows - Server, version 24H2 and later, Upgrade"
	server2016Up = "Windows Server 2016 and Later Servicing Drivers"
)

// catalogDrivers are the drivers to download: a name for the folder, the card, and the products of the update.
var catalogDrivers = []struct{ name, card, products string }{
	{"rtl8127", `PCI\VEN_10EC&DEV_8127&REV_05`, windows11},
	{"rtl8127ap", `PCI\VEN_10EC&DEV_8127&REV_04`, windows11}, // with remote management, a driver of its own
	// VirtIO in virtual machines, from Red Hat
	{"netkvm", `PCI\VEN_1AF4&DEV_1041`, server2025Up},
	{"netkvm-old", `PCI\VEN_1AF4&DEV_1041`, server2016Up},
	{"vioscsi", `PCI\VEN_1AF4&DEV_1048`, server2025Up},
	{"vioscsi-old", `PCI\VEN_1AF4&DEV_1048`, server2016Up},
	{"viostor", `PCI\VEN_1AF4&DEV_1042`, server2025Up},
	{"viostor-old", `PCI\VEN_1AF4&DEV_1042`, server2016Up},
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
	for _, d := range catalogDrivers {
		ctx, cancel := context.WithTimeout(ctx, hookTimeout)
		version, err := updateDriver(ctx, data, d.name, d.card, d.products)
		cancel()
		if err != nil {
			logf("the driver " + d.name + " of the Microsoft Update Catalog: " + err.Error())
		} else if version != "" {
			logf("the driver " + d.name + " " + version + " is new")
		}
	}
}

// updateDriver returns the version when it is a new one.
func updateDriver(ctx context.Context, data, name, card, products string) (string, error) {
	h := hostAPI{ctx: ctx}
	page, err := h.get(updateCatalog+"/Search.aspx?q="+url.QueryEscape(card), "")
	if err != nil {
		return "", err
	}
	id, version := newestDriver(page, products)
	if id == "" {
		return "", errors.New("the search finds none for " + products)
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
		return "", fmt.Errorf("%s has no driver of a network card or a disk", u[1])
	}
	if err := moveTree(tmp, dir); err != nil {
		return "", err
	}
	for _, o := range old {
		os.RemoveAll(o)
	}
	return version, nil
}

// newestDriver returns the id and the version of the newest driver for the products in a page of results.
func newestDriver(page, products string) (id, version string) {
	for _, row := range catalogRow.FindAllStringSubmatch(page, -1) {
		cells := map[string]string{}
		for _, c := range catalogCell.FindAllStringSubmatch(row[0], -1) {
			cells[c[1]] = strings.Join(strings.Fields(c[2]), " ")
		}
		if v := cells["5"]; strings.Contains(cells["2"], products) &&
			versionRE.MatchString(v) && (version == "" || semverCompare(v, version) > 0) {
			id, version = row[1], v
		}
	}
	return id, version
}

// readDrivers is what DATA/drivers has. A pack has thousands of files, so they are read once, until one of them changes.
var readDrivers struct {
	sync.Mutex
	dir, stamp string
	looked     time.Time
	found      []foundDriver
	picked     map[int][]string // by build
}

type foundDriver struct {
	file    string // the .inf
	inf     inf
	problem string
}

// driversOf returns the drivers in DATA/drivers and those of them that a build of Windows gets. It looks for changes when the
// last look is older than age.
func driversOf(data string, build int, age time.Duration) ([]foundDriver, []string) {
	r, dir := &readDrivers, filepath.Join(data, driversDir)
	r.Lock()
	defer r.Unlock()
	if r.dir != dir || time.Since(r.looked) > age {
		if stamp := driversStamp(dir); r.dir != dir || r.stamp != stamp {
			r.dir, r.stamp, r.found, r.picked = dir, stamp, findDrivers(dir), map[int][]string{}
		}
		r.looked = time.Now()
	}
	picked, ok := r.picked[build]
	if !ok {
		picked = pickFrom(r.found, catalogDir(data), build)
		r.picked[build] = picked
	}
	return r.found, picked
}

// driversStamp is another one when a file in dir is new, gone or changed.
func driversStamp(dir string) string {
	h := sha256.New()
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil {
			if st, err := d.Info(); err == nil {
				fmt.Fprintln(h, p, st.Size(), st.ModTime().UnixNano())
			}
		}
		return nil
	})
	return string(h.Sum(nil))
}

func findDrivers(dir string) (found []foundDriver) {
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && isINF(p) {
			rel, _ := filepath.Rel(dir, p)
			i := readINF(dir, rel)
			found = append(found, foundDriver{p, i, i.problem(folderFiles(filepath.Dir(p)))})
		}
		return nil
	})
	return found
}

// pickDrivers returns the .inf files that a build of Windows gets, 0 = the newest.
func pickDrivers(data string, build int) []string {
	_, picked := driversOf(data, build, 0)
	return picked
}

// pickFrom: of several drivers for the same card a Windows gets the one made for it, one of the user before ours, and then the
// one for the newest Windows. Only those of the same class compete: a chipset or an extension names the card, too.
func pickFrom(found []foundDriver, ours string, build int) (picked []string) {
	type driver struct {
		file, class string
		ids         []string
		rank        int
	}
	if build == 0 {
		build = 1 << 20
	}
	var all []driver
	best := map[[2]string]int{} // by class and hardware ID
	for _, f := range found {
		i := f.inf
		if len(i.models) > 0 && !slices.ContainsFunc(i.models, func(m infModels) bool { return m.build <= build }) {
			continue
		}
		one := driver{f.file, strings.ToLower(i.class), i.ids(build), i.build}
		if i.build <= build {
			one.rank += 2 << 20
		}
		if !strings.HasPrefix(f.file, ours+string(filepath.Separator)) {
			one.rank += 1 << 20
		}
		if f.problem == "" {
			for _, id := range one.ids {
				best[[2]string{one.class, id}] = max(best[[2]string{one.class, id}], one.rank)
			}
		}
		all = append(all, one)
	}
	first := func(d driver, id string) bool { // a driver for PCI\VEN_1&DEV_1 is one for PCI\VEN_1&DEV_1&REV_1, too
		for ok := true; ok; id, ok = id[:max(strings.LastIndex(id, "&"), 0)], strings.Contains(id, "&") {
			if best[[2]string{d.class, id}] > d.rank {
				return false
			}
		}
		return true
	}
	for _, d := range all {
		if len(d.ids) == 0 || slices.ContainsFunc(d.ids, func(id string) bool { return first(d, id) }) {
			picked = append(picked, d.file)
		}
	}
	return picked
}

// driverFolders returns the folders below dir with a driver for x86_64 that WinPE needs.
func driverFolders(dir string) (dirs []string) {
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && isINF(p) && !slices.Contains(dirs, filepath.Dir(p)) {
			if rel, _ := filepath.Rel(dir, p); readINF(dir, rel).inWinPE() {
				dirs = append(dirs, filepath.Dir(p))
			}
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

// loadedDrivers returns the files that a build of Windows loads before its setup: by folder, their paths in it.
func loadedDrivers(data string, build int) (dirs []string, files map[string][]string) {
	found, picked := driversOf(data, build, 0)
	if oldWindows(build) { // its answer file names all of them, and the setup could stop at one that Windows refuses
		picked = slices.DeleteFunc(slices.Clone(picked), func(p string) bool {
			return slices.ContainsFunc(found, func(f foundDriver) bool { return f.file == p && f.problem != "" })
		})
	}
	files = map[string][]string{}
	for _, f := range found {
		dir := filepath.Dir(f.file)
		if files[dir] != nil || !f.inf.inWinPE() || !slices.ContainsFunc(picked, func(p string) bool { return filepath.Dir(p) == dir }) {
			continue
		}
		dirs = append(dirs, dir)
		files[dir] = slices.DeleteFunc(driverFiles(dir), func(name string) bool {
			return isINF(name) && !slices.Contains(picked, filepath.Join(dir, name))
		})
	}
	return dirs, files
}

// packDrivers returns drivers.cab. Each driver has a folder of its own in there: wimboot puts all
// its files into one, where two drivers could have files of the same name.
func packDrivers(data string, build int) []byte {
	var files []cab.File
	dirs, names := loadedDrivers(data, build)
	for i, dir := range dirs {
		for _, name := range names[dir] {
			b, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				slog.Warn("windows driver left out", "err", err)
				continue
			}
			files = append(files, cab.File{Name: fmt.Sprintf(`%d\%s`, i+1, strings.ReplaceAll(name, "/", `\`)), Data: b})
		}
	}
	if oldWindows(build) { // its setup.exe knows no /InstallDrivers, but this file
		files = append(files, cab.File{Name: "drivers.xml", Data: embedded("windows/drivers.xml")})
	}
	return cab.Pack(files)
}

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

// withDrivers is a medium with DATA/drivers as its folder drivers. The .inf files that are not for its Windows are not in the list.
type withDrivers struct {
	fs.FS
	data  string
	build int
}

func (w withDrivers) Open(name string) (fs.File, error) {
	rest, ok := strings.CutPrefix(name+"/", driversDir+"/")
	if !ok {
		return w.FS.Open(name)
	}
	dir := filepath.Join(w.data, driversDir)
	f, err := os.OpenInRoot(dir, filepath.Join(".", filepath.FromSlash(rest)))
	if err != nil {
		return nil, err
	}
	return driverFile{f, filepath.Join(dir, filepath.FromSlash(rest)), w}, nil
}

type driverFile struct {
	*os.File
	path   string
	medium withDrivers
}

func (f driverFile) ReadDir(n int) ([]fs.DirEntry, error) {
	list, err := f.File.ReadDir(n)
	if slices.ContainsFunc(list, func(d fs.DirEntry) bool { return isINF(d.Name()) }) {
		_, picked := driversOf(f.medium.data, f.medium.build, 2*time.Second) // setup.exe asks for one folder after the other
		list = slices.DeleteFunc(list, func(d fs.DirEntry) bool {
			return isINF(d.Name()) && !slices.Contains(picked, filepath.Join(f.path, d.Name()))
		})
	}
	return list, err
}
