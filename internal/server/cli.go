package server

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wubbl0rz/pxechamp/internal/ui"
)

const updateUsage = `Usage: pxechamp update [options] [IMAGE...]

Download the newest versions of the images. Without a name: of all that you
have added. A name adds the image, too. When a download fails, the old
version stays.

Options:
  --data DIR    the data of the server (default /var/lib/pxechamp)
  -h, --help    show this help

Examples:
  sudo pxechamp update
  sudo pxechamp update --data /srv/pxechamp debian-trixie
`

const checkUsage = `Usage: pxechamp check [options] [IMAGE...]

Look for new versions of the images without downloading them. Without a
name: of all. Finds faults in your image plugins, too. Exits with 1 when
one fails.

Options:
  --data DIR    the data of the server (default /var/lib/pxechamp)
  -h, --help    show this help

Examples:
  pxechamp check
  pxechamp check systemrescue clonezilla
`

// errHelp: --help printed the usage; exit 0.
var errHelp = errors.New("help")

// usageError is a bad command line: exit 2, and point at --help.
type usageError struct{ cmd, msg string }

func (e usageError) Error() string {
	if strings.Contains(e.msg, "\n") {
		return e.msg // has its own fix
	}
	return e.msg + "\n  pxechamp " + e.cmd + " --help"
}

// parseFlags parses the args of command cmd. --help prints usage on out.
func parseFlags(out io.Writer, cmd, usage string, args []string, define func(fs *flag.FlagSet)) ([]string, error) {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	define(fs)
	if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(out, usage)
		return nil, errHelp
	} else if err != nil {
		return nil, usageError{cmd, err.Error()}
	}
	return fs.Args(), nil
}

func updateCmd(args []string) error {
	var data, dir string
	ids, err := parseFlags(os.Stdout, "update", updateUsage, args, func(fs *flag.FlagSet) {
		fs.StringVar(&data, "data", defaultData, "")
		fs.StringVar(&dir, "entries", "", "")
	})
	if err != nil {
		return err
	}
	all, entries, problems, err := loadSelected(dir, data, ids)
	if err != nil {
		return err
	}
	if err := becomeOwner(data); err != nil {
		return err
	}
	unlock, err := lockUpdates(data)
	if err != nil {
		return err
	}
	defer unlock()
	db, err := openDB(filepath.Join(data, "pxechamp.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	if err := syncEntries(db, data, all); err != nil {
		return err
	}
	states, err := loadStates(db)
	if err != nil {
		return err
	}
	named := map[string]bool{} // the files of the entries in ids
	ran := 0
	for _, e := range entries {
		if len(ids) == 0 {
			break
		}
		if !accepted(db, e) && !states[e.ID].Enabled {
			return fmt.Errorf("%s needs a yes to its licence terms first\n  add it on the page Images of the web UI", e.Name)
		}
		if err := setEnabled(db, e.ID, true); err != nil {
			return err
		}
		if e.downloads() {
			named[e.files()] = true
		} else {
			ran++
			fmt.Printf("turned on %s%s\n", ui.Bold(e.ID), ui.Aside("it downloads nothing"))
		}
	}
	states, err = loadStates(db)
	if err != nil {
		return err
	}
	for _, e := range all {
		user := userOf(all, states, e.ID)
		if e.Resolve == "" || user == nil && !named[e.ID] || len(ids) > 0 && !named[e.ID] {
			continue
		}
		ran++
		if user == nil { // it is on, so it has systems
			problems = append(problems, finding{"error", e.ID + ": it has no system, add one on the page Quick install of the web UI", ""})
			continue
		}
		id := user.ID // what is on: hwtest, when only that needs the files of systemrescue
		p := newProgress(id)
		res, err := runUpdate(context.Background(), db, data, e, p.report)
		p.stop()
		took := ui.Bytes(res.Size) + " in " + ui.Dur(res.Took)
		switch {
		case err != nil:
			problems = append(problems, finding{"error", id + ": " + err.Error(), "pxechamp update " + id})
		case res.New == res.Old:
			fmt.Printf("kept %s %s%s\n", ui.Bold(id), res.New, ui.Aside("already current"))
		case res.Old == "":
			fmt.Printf("installed %s %s%s\n", ui.Bold(id), res.New, ui.Aside(took))
		default:
			fmt.Printf("updated %s %s → %s%s\n", ui.Bold(id), res.Old, res.New, ui.Aside(took))
		}
	}
	if ran == 0 && len(problems) == 0 {
		fmt.Printf("nothing updated%s\n", ui.Aside("you have added no image"))
		problems = append(problems, finding{"hint", "name an image to add and download it", "sudo pxechamp update debian-trixie"})
	}
	return report(problems, true)
}

func checkCmd(args []string) error {
	var data, dir string
	ids, err := parseFlags(os.Stdout, "check", checkUsage, args, func(fs *flag.FlagSet) {
		fs.StringVar(&data, "data", defaultData, "")
		fs.StringVar(&dir, "entries", "", "")
	})
	if err != nil {
		return err
	}
	_, entries, problems, err := loadSelected(dir, data, ids)
	if err != nil {
		return err
	}
	var rows [][]string
	for _, e := range entries {
		if e.Resolve == "" {
			if len(ids) > 0 {
				rows = append(rows, []string{ui.Bold(e.ID), "", ui.Dim("downloads nothing")})
			}
			continue
		}
		r, err := resolve(context.Background(), e, func(string) {})
		if err != nil {
			problems = append(problems, finding{"error", e.ID + ": " + err.Error(), ""})
			continue
		}
		var names []string
		for _, f := range r.Files {
			sum := "no checksum"
			if err := checkSigned(f); err != nil {
				problems = append(problems, finding{"error", e.ID + ": " + f.Name + ": " + hideLogin(err.Error()), ""})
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
		rows = append(rows, []string{ui.Bold(e.ID), r.Version, strings.Join(names, ", ")})
	}
	if len(rows) == 0 && len(problems) == 0 {
		fmt.Printf("checked nothing%s\n", ui.Aside("these images download nothing"))
	}
	if len(rows) > 0 {
		ui.Table(os.Stdout, []string{"image", "version", "files"}, rows)
	}
	if len(ids) == 1 && len(entries) == 1 && len(problems) == 0 { // to look at without a server
		lines, _ := entries[0].ipxe("http://SERVER:7930/files/"+entries[0].ID, "")
		fmt.Printf("\nin the boot menu:\n%s", lines)
	}
	return report(problems, len(rows) > 0)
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

// loadSelected returns all entries with the plugins in data, those named in ids (all when there are none), and
// what is wrong with the plugins among them.
func loadSelected(dir, data string, ids []string) (all, sel []*Entry, problems []finding, err error) {
	builtIn, err := loadEntries(dir)
	if err != nil {
		return nil, nil, nil, err
	}
	own, faults, err := loadPlugins(data, builtIn)
	if err != nil {
		return nil, nil, nil, err
	}
	all = slices.Concat(builtIn, own)
	named := slices.Clone(ids)
	for _, f := range faults {
		if len(ids) > 0 && !slices.Contains(ids, f.ID) {
			continue
		}
		problems = append(problems, finding{"error", f.ID + ": " + f.Problem, ""})
		if !hasEntry(builtIn, f.ID) {
			named = slices.DeleteFunc(named, func(id string) bool { return id == f.ID })
		}
	}
	if len(ids) > 0 && len(named) == 0 {
		return all, nil, problems, nil
	}
	sel, err = selectEntries(all, named)
	return all, sel, problems, err
}

// errReported means the errors are printed already; exit with 1 and say nothing more.
var errReported = errors.New("reported")

// finding is an error, warning or hint of a report, with the command that fixes it.
type finding struct{ kind, what, fix string }

// report prints the problems last, after a blank line when facts came before; an error
// among them is errReported.
func report(problems []finding, facts bool) error {
	var err error
	for i, p := range problems {
		if i == 0 && facts {
			fmt.Println()
		}
		ui.Problem(os.Stdout, p.kind, p.what, p.fix)
		if p.kind == "error" {
			err = errReported
		}
	}
	return err
}

// cliProgress shows the phases of one update: a spinner line on a terminal, else one
// line per phase.
type cliProgress struct {
	id    string
	mu    sync.Mutex
	phase string
	line  string
	start time.Time
	done  chan struct{}
}

func newProgress(id string) *cliProgress {
	p := &cliProgress{id: id, start: time.Now(), done: make(chan struct{})}
	if ui.Terminal {
		go p.spin()
	}
	return p
}

func (p *cliProgress) report(phase string, done, total int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !ui.Terminal && phase != p.phase {
		fmt.Printf("%s: %s\n", p.id, phase)
	}
	p.phase, p.line = phase, ""
	if total > 0 {
		p.line = fmt.Sprintf("%s of %s", ui.Bytes(done), ui.Bytes(total))
	} else if done > 0 {
		p.line = ui.Bytes(done)
	}
}

func (p *cliProgress) spin() {
	frames := []rune("⣾⣽⣻⢿⡿⣟⣯⣷")
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	for i := 0; ; i++ {
		select {
		case <-p.done:
			fmt.Print("\r\033[K")
			close(p.done)
			return
		case <-t.C:
		}
		p.mu.Lock()
		el := time.Since(p.start)
		s := fmt.Sprintf("%c %s %s %d:%02d", frames[i%len(frames)], p.id, p.phase, int(el.Minutes()), int(el.Seconds())%60)
		if p.line != "" {
			s += ui.Aside(p.line)
		}
		p.mu.Unlock()
		fmt.Print("\r\033[K" + s)
	}
}

func (p *cliProgress) stop() {
	if ui.Terminal {
		p.done <- struct{}{}
		<-p.done
	}
}
