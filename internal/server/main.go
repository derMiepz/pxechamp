package server

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"runtime"
	"runtime/debug"

	"github.com/wubbl0rz/pxechamp/internal/ui"
)

// commands are the commands in the order of the overview; usage is their --help.
var commands = []struct{ name, summary, usage string }{
	{"serve", "serve the machines and the web UI until stopped", serveUsage},
	{"start", "run the server in the background", startUsage},
	{"stop", "stop the server", stopUsage},
	{"update", "update images once", updateUsage},
	{"check", "look for new versions, and for faults in image plugins", checkUsage},
	{"skill", "print the skill for AI agents that write images", skillUsage},
	{"passwd", "set the admin password of the web UI", passwdUsage},
	{"self-upgrade", "replace this program by the newest release", selfUpgradeUsage},
	{"completion", "complete commands and images with Tab in your shell", completionUsage},
	{"version", "show the version", versionUsage},
	{"help", "show this overview; --guide: the whole guide", helpUsage},
}

const versionUsage = `Usage: pxechamp version

Show the version: a release (1.4.2), or a build from git
(dev-<12 hex>, with -modified when it had uncommitted changes).

Options:
  -h, --help    show this help

Examples:
  pxechamp version
  pxechamp --version
`

// Main runs the command line. files is what the program has in it.
func Main(files fs.FS) {
	useFiles(files)
	if len(os.Args) < 2 {
		overview()
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	run := map[string]func([]string) error{
		"serve": func(args []string) error { return orOld(serve(args)) }, "stop": stop, "start": start, "update": updateCmd, "check": checkCmd, "help": helpCmd, "version": versionCmd, "skill": skillCmd,
		"completion":    completionCmd,
		"passwd":        func(args []string) error { return passwd(args, os.Stdin, os.Stdout) },
		"self-upgrade":  selfUpgrade,
		"package-files": packageFiles, // for the build of the packages, not in the overview
	}
	switch cmd {
	case "--version":
		cmd = "version"
	case "-h", "--help":
		cmd = "help"
	}
	f := run[cmd]
	if f == nil {
		ui.Error(os.Stdout, fmt.Errorf("unknown command %q\n  pxechamp help", cmd))
		os.Exit(2)
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(io.MultiWriter(os.Stderr, &serverLog), nil)))
	err := f(args)
	var usage usageError
	switch {
	case err == nil, err == errHelp:
	case err == errReported:
		os.Exit(1)
	case errors.As(err, &usage):
		ui.Error(os.Stdout, err)
		os.Exit(2)
	default:
		ui.Error(os.Stdout, err)
		os.Exit(1)
	}
}

func versionCmd(args []string) error {
	if _, err := parseFlags(os.Stdout, "version", versionUsage, args, func(*flag.FlagSet) {}); err != nil {
		return err
	}
	if len(args) > 0 {
		return usageError{"version", "version takes no arguments"}
	}
	fmt.Println(version())
	return nil
}

// release is the version of a release (1.4.2), set by scripts/build.sh (-ldflags -X).
var release string

// version is the release, or "dev-<12 hex>[-modified]" for builds from git.
func version() string {
	if release != "" {
		return release
	}
	v := "dev"
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return v
	}
	var rev, modified string
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			if s.Value == "true" {
				modified = "-modified"
			}
		}
	}
	if len(rev) >= 12 {
		v += "-" + rev[:12] + modified
	}
	return v
}

// logBuild is the first line of the log.
func logBuild() {
	var is []any
	for _, a := range [][2]string{{"version", version()}, {"commit", commit}, {"built", buildTime}, {"go", runtime.Version()}} {
		if a[1] != "" && a != [2]string{"commit", "dev"} { // build.sh outside of git
			is = append(is, a[0], a[1])
		}
	}
	if devBuild {
		is = append(is, "dev", true)
	}
	slog.Info("pxechamp", is...)
}
