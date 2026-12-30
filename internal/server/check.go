package server

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/wubbl0rz/pxechamp/internal/ui"
)

const checkUsage = `Usage: pxechamp check [options] [IMAGE | FOLDER]...

Look for new versions of the images without downloading them, and for
faults in your image plugins. Without a name: of all. Exits with 1 when
one fails.

FOLDER is the folder of one image plugin, anywhere on this machine.

Options:
  --data DIR    the data of the server (default /var/lib/pxechamp)
  --watch       check image plugins again at each save, until Ctrl+C
  -h, --help    show this help

Examples:
  pxechamp check
  pxechamp check systemrescue clonezilla
  pxechamp check --watch ./my-linux/
`

func checkCmd(args []string) error {
	var data, dir string
	var watch bool
	names, err := parseFlags(os.Stdout, "check", checkUsage, args, func(fs *flag.FlagSet) {
		fs.StringVar(&data, "data", defaultData, "")
		fs.StringVar(&dir, "entries", "", "")
		fs.BoolVar(&watch, "watch", false, "")
	})
	if err != nil {
		return err
	}
	builtIn, err := loadEntries(dir)
	if err != nil {
		return err
	}
	var ids, folders []string
	for _, name := range names {
		if own := filepath.Join(pluginDir(data), name); !strings.Contains(name, "/") && strings.HasSuffix(name, example) && isDir(own) {
			folders = append(folders, own)
		} else if !isFolder(name, data, builtIn) {
			ids = append(ids, name)
		} else if path, err := pluginFolder(name, data); err != nil {
			return err
		} else {
			folders = append(folders, path)
		}
	}
	ctx := context.Background()
	if watch {
		ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stop()
		return watchPlugins(ctx, os.Stdout, data, builtIn, ids, folders)
	}

	var entries []*Entry
	var problems []finding
	if len(ids) > 0 || len(folders) == 0 {
		if dir != "" {
			lookedIn(os.Stdout, dir)
		}
		lookedIn(os.Stdout, pluginDir(data))
		if _, entries, problems, err = loadSelected(builtIn, dir, data, ids); err != nil {
			return err
		}
	}
	for _, path := range folders {
		fmt.Printf("checked %s\n", path)
		e, err := loadPlugin(filepath.Dir(path), filepath.Base(path), builtIn)
		if err != nil {
			problems = append(problems, finding{"error", filepath.Base(path) + ": " + err.Error(), ""})
			continue
		}
		entries = append(entries, e)
		if name := filepath.Base(path); name != e.ID {
			problems = append(problems, finding{"hint", fmt.Sprintf("%s is an example: rename the folder to %s to use it", name, e.ID), ""})
		}
	}
	var rows [][]string
	for _, e := range entries {
		if e.Resolve == "" && !e.plugin && len(ids) == 0 {
			continue
		}
		version, files, faults := checkEntry(ctx, os.Stdout, e)
		for _, f := range faults {
			problems = append(problems, finding{"error", e.ID + ": " + f, ""})
		}
		if e.warning != "" {
			problems = append(problems, finding{"warning", e.ID + ": " + e.warning, ""})
		}
		if files != "" {
			rows = append(rows, []string{ui.Bold(e.ID), version, files})
		}
	}
	if len(rows) > 0 {
		fmt.Println()
		ui.Table(os.Stdout, []string{"image", "version", "files"}, rows)
	}
	if len(names) == 1 && len(entries) == 1 && len(problems) == 0 { // to look at without a server
		lines, _ := entries[0].ipxe("http://SERVER:7930/files/"+entries[0].ID, "")
		fmt.Printf("\nin the boot menu:\n%s", lines)
	}
	return report(problems, true)
}

// isFolder tells a folder from the ID of an image: it has a slash, or it is there and no image has this ID.
func isFolder(name, data string, builtIn []*Entry) bool {
	if strings.Contains(name, "/") || name == "." || name == ".." {
		return true
	}
	if _, err := os.Lstat(filepath.Join(pluginDir(data), name)); err == nil || hasEntry(builtIn, name) {
		return false
	}
	return isDir(name)
}

func isDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// pluginFolder is the whole path of a folder that somebody typed. Links to it do not matter, but the server takes none in
// data: loadPlugin says so.
func pluginFolder(name, data string) (string, error) {
	st, err := os.Stat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", fmt.Errorf("there is no folder %s", name)
	case err != nil:
		return "", err
	case !st.IsDir():
		return "", ui.Fix(fmt.Errorf("%s is a file, not the folder of an image plugin", name), "pxechamp check "+filepath.Dir(name)+"/")
	}
	path, err := filepath.Abs(name)
	if err != nil || sameFile(filepath.Dir(path), pluginDir(data)) {
		return path, err
	}
	return filepath.EvalSymlinks(path)
}

func lookedIn(w io.Writer, dir string) {
	ids, err := pluginIDs(dir)
	what := fmt.Sprintf("%d image plugins", len(ids))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		what = "there is no such folder, so no image plugins"
	case err != nil:
		what = "not readable"
	case len(ids) == 0:
		what = "no image plugins there"
	case len(ids) == 1:
		what = "1 image plugin"
	}
	fmt.Fprintf(w, "looked in %s%s\n", dir, ui.Aside(what))
}

// checkEntry asks for the newest version of e. What the resolve.js of a plugin logs goes to w.
func checkEntry(ctx context.Context, w io.Writer, e *Entry) (version, files string, faults []string) {
	if e.Resolve == "" {
		return "", ui.Dim("downloads nothing"), nil
	}
	r, err := resolve(ctx, e, func(text string) {
		if e.plugin {
			fmt.Fprintf(w, "%s: %s\n", e.ID, ui.Dim(noControl(text)))
		}
	})
	if err != nil {
		return "", "", []string{noControl(err.Error())}
	}
	var names []string
	for _, f := range r.Files {
		sum := "no checksum"
		if err := checkSigned(f); err != nil {
			faults = append(faults, noControl(f.Name+": "+hideLogin(err.Error())))
		}
		switch {
		case f.signed:
			sum = "signed"
		case f.SHA512 != "":
			sum = "sha512"
		case f.SHA256 != "":
			sum = "sha256"
		case f.SHA1 != "":
			sum = "sha1"
		case f.SumsURL != "":
			sum = "sums file"
		}
		names = append(names, f.Name+" "+ui.Dim(sum))
	}
	if n := len(names); n > 9 {
		names = append(names[:3], fmt.Sprintf("and %d more", n-3))
	}
	return r.Version, strings.Join(names, ", "), faults
}

// noControl is text that can neither color nor clear the terminal: it can be from a page, or somebody else's script.
func noControl(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return unicode.ReplacementChar
		}
		return r
	}, text)
}

// checkSigned checks what is there without the download: a signed list, or whose key signed the file.
func checkSigned(f File) (err error) {
	ctx, cancel := context.WithTimeout(context.Background(), hookTimeout)
	defer cancel()
	switch {
	case f.SigURL == "":
	case f.SumsURL != "":
		_, _, err = expectedSum(ctx, f)
	default:
		_, err = hostAPI{ctx: ctx, keys: f.keys}.signature(f.SigURL)
	}
	return err
}

var watchEvery = 500 * time.Millisecond

// watchPlugins checks the plugins in ids and folders, all of DATA when there are none, and each again when a file
// of it has changed and rests.
func watchPlugins(ctx context.Context, w io.Writer, data string, builtIn []*Entry, ids, folders []string) error {
	dir := pluginDir(data)
	for _, id := range ids {
		if _, err := os.Stat(filepath.Join(dir, id)); err != nil {
			return fmt.Errorf("no image plugin %q in %s\n  pxechamp check --watch ./my-linux/ · a folder anywhere", id, dir)
		}
		folders = append(folders, filepath.Join(dir, id))
	}
	all := len(folders) == 0
	if all {
		lookedIn(w, dir)
	}
	for _, path := range folders {
		fmt.Fprintf(w, "watching %s\n", path)
	}
	seen, done := map[string]string{}, map[string]string{}
	for first := true; ; first = false {
		if all {
			folders = nil
			ids, _ := pluginIDs(dir)
			for _, id := range ids {
				folders = append(folders, filepath.Join(dir, id))
			}
			for path := range done {
				if !slices.Contains(folders, path) {
					fmt.Fprintf(w, "%s %s  gone\n", ui.Dim(time.Now().Format(time.TimeOnly)), ui.Bold(filepath.Base(path)))
					delete(done, path)
					delete(seen, path)
				}
			}
		}
		for _, path := range folders {
			stamp := pluginStamp(path)
			rests := first || seen[path] == stamp
			seen[path] = stamp
			if rests && done[path] != stamp {
				done[path] = stamp
				checkAgain(ctx, w, path, builtIn)
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(watchEvery):
		}
	}
}

func checkAgain(ctx context.Context, w io.Writer, path string, builtIn []*Entry) {
	id := filepath.Base(path)
	var version, files, warning string
	var faults []string
	if e, err := loadPlugin(filepath.Dir(path), id, builtIn); err != nil {
		faults = []string{err.Error()}
	} else {
		version, files, faults = checkEntry(ctx, w, e)
		warning = e.warning
	}
	if ctx.Err() != nil {
		return
	}
	state := ui.Green("all fine")
	if warning != "" {
		state = ui.Yellow("one warning")
	}
	if len(faults) > 0 {
		state, version, files = ui.Red("broken"), "", ""
	}
	fmt.Fprintf(w, "%s %s  %s%s%s\n", ui.Dim(time.Now().Format(time.TimeOnly)), ui.Bold(id), state, ui.Aside(version), ui.Aside(files))
	for _, f := range faults {
		ui.Problem(w, "error", f, "")
	}
	if warning != "" {
		ui.Problem(w, "warning", warning, "")
	}
}
