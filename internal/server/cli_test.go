package server

import (
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Options count before, between and behind the arguments, up to "--".
func TestParseFlags(t *testing.T) {
	for args, want := range map[string]string{
		"":                       "/default false []",
		"a b":                    "/default false [a b]",
		"--data /d --watch a b":  "/d true [a b]",
		"a --data /d b --watch":  "/d true [a b]",
		"a b --data=/d":          "/d false [a b]",
		"a -data /d":             "/d false [a]",
		"a -- --watch b":         "/default false [a --watch b]",
		"--watch -- a --data /d": "/default true [a --data /d]",
		"-- a":                   "/default false [a]",
		"a --":                   "/default false [a]",
		"a - --watch":            "/default true [a -]",
		"--colour a":             "flag provided but not defined: -colour\n  pxechamp check --help",
		"a --colour":             "flag provided but not defined: -colour\n  pxechamp check --help",
		"--data":                 "flag needs an argument: -data\n  pxechamp check --help",
		"a --data":               "flag needs an argument: -data\n  pxechamp check --help",
		"a --help":               "help",
	} {
		var data string
		var watch bool
		rest, err := parseFlags(io.Discard, "check", checkUsage, strings.Fields(args), func(fs *flag.FlagSet) {
			fs.StringVar(&data, "data", "/default", "")
			fs.BoolVar(&watch, "watch", false, "")
		})
		got := data + map[bool]string{false: " false", true: " true"}[watch] + " [" + strings.Join(rest, " ") + "]"
		if err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("%q: %q, want %q", args, got, want)
		}
	}
}

// The commands with arguments take their options behind them, too.
func TestOptionsBehind(t *testing.T) {
	data, away := t.TempDir(), t.TempDir()
	writePlugin(t, data, "mine", ownFiles())
	for name, text := range ownFiles() {
		os.WriteFile(filepath.Join(away, name), []byte(text), 0o644)
	}
	path := filepath.Join(away, "my-linux")
	os.CopyFS(path, os.DirFS(away))
	for _, c := range []struct {
		run  func([]string) error
		args []string
		want string
	}{
		{checkCmd, []string{path + "/", "--data", data}, "checked " + path + "\n"},
		{checkCmd, []string{"mine", "--data", data}, "looked in " + pluginDir(data)},
		{checkCmd, []string{"mine", "--", "--data"}, `no image`},
		{updateCmd, []string{"mine", "--data", data}, "mine"},
		{completionCmd, []string{"tcsh", "--install"}, "name the shell"},
		{completionCmd, []string{"bash", "--install", "--uninstall"}, "either --install or --uninstall"},
		{serve, []string{"now", "--daemon"}, "serve takes no arguments, not now"},
	} {
		out := printed(t, func() {
			if err := c.run(c.args); err != nil {
				os.Stdout.WriteString(err.Error())
			}
		})
		if !strings.Contains(out, c.want) || c.args[0] == "mine" && c.args[1] == "--data" && strings.Contains(out, "no image") {
			t.Errorf("%v: %q, want %q", c.args, out, c.want)
		}
	}
}
