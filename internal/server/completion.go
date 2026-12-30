package server

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/wubbl0rz/pxechamp/internal/ui"
)

const completionUsage = `Usage: pxechamp completion SHELL
       pxechamp completion --install [SHELL]
       pxechamp completion --uninstall [SHELL]

Complete commands, options and images with Tab in bash, zsh or fish: print
the script for that, or install it for your user. The packages have it
already.

Options:
  --install     install it for $SHELL, or for SHELL
  --uninstall   remove what --install has installed
  -h, --help    show this help

Examples:
  pxechamp completion --install
  source <(pxechamp completion bash)
`

var shells = []string{"bash", "zsh", "fish"}

// packaged are the scripts of our packages. They do the same, so nothing is installed beside them.
var packaged = map[string][]string{
	"bash": {"/usr/share/bash-completion/completions/pxechamp"},
	"zsh":  {"/usr/share/zsh/vendor-completions/_pxechamp", "/usr/share/zsh/site-functions/_pxechamp"},
	"fish": {"/usr/share/fish/vendor_completions.d/pxechamp.fish"},
}

// completionMark is on each line that is ours.
const completionMark = "# added by pxechamp completion --install"

func completionCmd(args []string) error {
	var install, uninstall bool
	rest, err := parseFlags(os.Stdout, "completion", completionUsage, args, func(fs *flag.FlagSet) {
		fs.BoolVar(&install, "install", false, "")
		fs.BoolVar(&uninstall, "uninstall", false, "")
	})
	if err != nil {
		return err
	}
	shell := ""
	switch {
	case install && uninstall:
		return usageError{"completion", "either --install or --uninstall"}
	case len(rest) > 1:
		return usageError{"completion", "completion takes one shell"}
	case len(rest) == 1:
		shell = rest[0]
	case install || uninstall:
		shell = filepath.Base(os.Getenv("SHELL"))
	}
	if !slices.Contains(shells, shell) {
		return usageError{"completion", "name the shell: bash, zsh or fish"}
	}
	switch {
	case install:
		return installCompletion(shell)
	case uninstall:
		return uninstallCompletion(shell)
	}
	fmt.Print(completions()["completions/"+shell])
	return nil
}

// completionFile is the file of the user that loads the completion, and the line in it: it runs the pxechamp in PATH,
// else this one, so an upgrade needs nothing. One that does not know the command prints its help: that is not run.
func completionFile(shell string) (path, line string, err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", err
	}
	exe, err := os.Executable()
	if err != nil {
		return "", "", err
	}
	exe = shellQuote(exe)
	xdg := func(env, dir string) string {
		if v := os.Getenv(env); filepath.IsAbs(v) {
			return v
		}
		return filepath.Join(home, dir)
	}
	switch shell {
	case "bash":
		path = filepath.Join(xdg("XDG_DATA_HOME", ".local/share"), "bash-completion/completions/pxechamp")
		line = `if _pxechamp=$("$(type -P pxechamp || echo ` + exe + `)" completion bash 2>/dev/null); then eval "$_pxechamp"; else false; fi`
	case "zsh":
		path = filepath.Join(xdg("ZDOTDIR", ""), ".zshrc")
		line = `_pxechamp=$(${commands[pxechamp]:-` + exe + `} completion zsh 2>/dev/null) && eval "$_pxechamp"; unset -v _pxechamp`
	case "fish":
		path = filepath.Join(xdg("XDG_CONFIG_HOME", ".config"), "fish/completions/pxechamp.fish")
		line = `begin; set -l p (command -s pxechamp; or echo ` + exe + `); and $p completion fish >/dev/null 2>&1; and $p completion fish | source; end`
	}
	return path, line + " " + completionMark + "\n", nil
}

func installCompletion(shell string) error {
	for _, path := range packaged[shell] {
		if _, err := os.Stat(path); err == nil {
			fmt.Printf("already installed: %s%s\n", path, ui.Aside("by the package"))
			return nil
		}
	}
	path, line, err := completionFile(shell)
	if err != nil {
		return err
	}
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	rest, had := withoutMark(old)
	switch {
	case bytes.Contains(old, []byte(line)):
		fmt.Printf("already installed: %s\n", path)
		return nil
	case shell != "zsh" && len(rest) > 0 && !had:
		return fmt.Errorf("%s is not from pxechamp: remove it first", path)
	}
	if len(rest) > 0 && rest[len(rest)-1] != '\n' {
		line = "\n" + line
	}
	if had { // the line of an older one
		err = replaceFile(path, append(rest, line...))
	} else {
		err = appendFile(path, line)
	}
	if err != nil {
		return err
	}
	fmt.Printf("installed the %s completion in %s%s\n", shell, path, ui.Aside("open a new "+shell))
	if shell == "bash" && !slices.ContainsFunc([]string{"/usr/share/bash-completion/bash_completion", "/etc/bash_completion"}, func(f string) bool {
		_, err := os.Stat(f)
		return err == nil
	}) {
		return report([]finding{{"warning", "bash loads it only with the package bash-completion: install that", ""}}, false)
	}
	return nil
}

func uninstallCompletion(shell string) error {
	path, _, err := completionFile(shell)
	if err != nil {
		return err
	}
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	rest, had := withoutMark(old)
	switch {
	case !had:
		fmt.Printf("nothing removed%s\n", ui.Aside("--install has installed nothing for "+shell))
		return nil
	case shell == "zsh" || len(rest) > 0: // the user has added something
		err = replaceFile(path, rest)
	default:
		err = os.Remove(path)
	}
	if err == nil {
		fmt.Printf("removed the %s completion from %s\n", shell, path)
	}
	return err
}

// withoutMark is text without our line.
func withoutMark(text []byte) (rest []byte, had bool) {
	for l := range bytes.Lines(text) {
		if bytes.HasSuffix(bytes.TrimSpace(l), []byte(completionMark)) {
			had = true
		} else {
			rest = append(rest, l...)
		}
	}
	return rest, had
}

func appendFile(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close())
}

// replaceFile never leaves half a .zshrc. A link stays one, and the file keeps its mode.
func replaceFile(path string, text []byte) error {
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	next := path + ".pxechamp"
	defer os.Remove(next)
	if err := errors.Join(os.WriteFile(next, text, 0o600), os.Chmod(next, st.Mode().Perm())); err != nil {
		return err
	}
	return os.Rename(next, path)
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
