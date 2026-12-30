package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// --install and --uninstall, each twice, in a home of their own. A .zshrc keeps all else that is in it.
func TestCompletionInstall(t *testing.T) {
	defer func(old map[string][]string) { packaged = old }(packaged)
	packaged = nil
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, v := range []string{"XDG_DATA_HOME", "XDG_CONFIG_HOME", "ZDOTDIR"} {
		t.Setenv(v, "")
	}
	run := func(want string, args ...string) {
		t.Helper()
		out := printed(t, func() {
			if err := completionCmd(args); err != nil && err != errReported {
				os.Stdout.WriteString(err.Error())
			}
		})
		if !strings.Contains(out, want) {
			t.Errorf("%v: %q, want %q", args, out, want)
		}
	}
	const rc = "alias a=b\nexport C=d" // without a newline at its end
	dotfiles := filepath.Join(home, "dotfiles")
	os.WriteFile(dotfiles, []byte(rc), 0o600)
	os.Symlink(dotfiles, filepath.Join(home, ".zshrc"))
	for shell, path := range map[string]string{"bash": ".local/share/bash-completion/completions/pxechamp", "zsh": ".zshrc", "fish": ".config/fish/completions/pxechamp.fish"} {
		path = filepath.Join(home, path)
		t.Setenv("SHELL", "/bin/"+shell)
		run("nothing removed", "--uninstall")
		run("installed the "+shell+" completion in "+path, "--install")
		run("already installed: "+path, "--install", shell)
		b, _ := os.ReadFile(path)
		if strings.Count(string(b), completionMark) != 1 {
			t.Errorf("%s:\n%s", path, b)
		}
		os.WriteFile(path, []byte(strings.Replace(string(b), "completion", "older", 1)), 0o600)
		run("installed the", "--install")
		if now, _ := os.ReadFile(path); string(now) != string(b) {
			t.Errorf("the line of an older one stays in %s:\n%s", path, now)
		}
		run("removed the "+shell+" completion from "+path, "--uninstall")
		run("nothing removed", "--uninstall")
		if b, _ := os.ReadFile(path); shell == "zsh" && string(b) != rc+"\n" || shell != "zsh" && b != nil {
			t.Errorf("left in %s: %q", path, b)
		}
		if shell == "zsh" {
			continue
		}
		os.WriteFile(path, []byte("mine\n"), 0o644)
		run("is not from pxechamp: remove it first", "--install")
		run("nothing removed", "--uninstall")
	}
	// the line of an older one, and behind it one of the user without a newline
	zshrc := "source old " + completionMark + "\nexport D=1"
	os.WriteFile(dotfiles, []byte(zshrc), 0o600)
	run("installed the zsh completion", "--install", "zsh")
	if b, _ := os.ReadFile(dotfiles); !strings.HasPrefix(string(b), "export D=1\n_pxechamp=") || strings.Count(string(b), "\n") != 2 {
		t.Errorf(".zshrc:\n%s", b)
	}
	// what the user has added to our file stays
	for shell, path := range map[string]string{"bash": ".local/share/bash-completion/completions/pxechamp", "fish": ".config/fish/completions/pxechamp.fish"} {
		path = filepath.Join(home, path)
		os.Remove(path)
		run("installed the", "--install", shell)
		appendFile(path, "complete mine\n")
		run("already installed", "--install", shell)
		run("removed the", "--uninstall", shell)
		if b, _ := os.ReadFile(path); string(b) != "complete mine\n" {
			t.Errorf("left in %s: %q", path, b)
		}
	}
	if st, _ := os.Stat(dotfiles); st.Mode().Perm() != 0o600 {
		t.Error("the mode of .zshrc is another one", st.Mode())
	}
	if to, _ := os.Readlink(filepath.Join(home, ".zshrc")); to != dotfiles {
		t.Error(".zshrc is no link any more")
	}
	packaged = map[string][]string{"bash": {dotfiles}}
	run("already installed: "+dotfiles+" · by the package", "--install", "bash")
	t.Setenv("SHELL", "/bin/tcsh")
	run("name the shell: bash, zsh or fish", "--install")
	run("either --install or --uninstall", "--install", "--uninstall")
}

// A pxechamp in PATH that does not know the command prints its help to stdout: the shell stays silent and runs none of it.
func TestCompletionOlder(t *testing.T) {
	home, bin := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	for _, v := range []string{"XDG_DATA_HOME", "XDG_CONFIG_HOME", "ZDOTDIR"} {
		t.Setenv(v, "")
	}
	program := filepath.Join(bin, "pxechamp")
	for _, shell := range shells {
		if _, err := exec.LookPath(shell); err != nil {
			continue
		}
		_, line, err := completionFile(shell)
		if err != nil {
			t.Fatal(err)
		}
		for text, want := range map[string]string{"echo echo the help; exit 1": "", "echo echo loaded": "loaded\n"} {
			os.WriteFile(program, []byte("#!/bin/sh\n"+text+"\n"), 0o755)
			out, err := exec.Command(shell, "-c", line).CombinedOutput()
			if string(out) != want || shell == "bash" && (err == nil) != (want != "") { // bash-completion tries again and again after a 0
				t.Errorf("%s, %s: %q, %v", shell, text, out, err)
			}
		}
	}
}

// The shells load the script and complete with it.
func TestCompletionShells(t *testing.T) {
	dir := t.TempDir()
	if err := packageFiles([]string{dir}); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	os.Mkdir("my-linux", 0o755)
	for _, c := range []struct{ shell, script, want string }{
		{"bash", `. completions/bash; compopt() { :; }; COMP_WORDS=(pxechamp check my) COMP_CWORD=2; _pxechamp; echo "${COMPREPLY[@]}"`, "my-linux"},
		{"bash", `. completions/bash; COMP_WORDS=(pxechamp completion --) COMP_CWORD=2; _pxechamp; echo "${COMPREPLY[@]}"`, "--install --uninstall --help"},
		{"bash", `. completions/bash; COMP_WORDS=(pxechamp check my-linux --w) COMP_CWORD=3; _pxechamp; echo "${COMPREPLY[@]}"`, "--watch"},
		{"fish", `source completions/fish; complete -C "pxechamp check my-linux --w"`, "--watch"},
		{"zsh", `source completions/zsh; print $_comps[pxechamp]`, "_pxechamp"},
		{"fish", `source completions/fish; complete -C "pxechamp check deb"`, "debian-trixie"},
		{"fish", `source completions/fish; complete -C "pxechamp check my"`, "my-linux/"},
		{"fish", `source completions/fish; complete -C "pxechamp completion "`, "zsh"},
	} {
		if _, err := exec.LookPath(c.shell); err != nil {
			continue
		}
		cmd := exec.Command(c.shell, "-c", c.script)
		cmd.Env = append(os.Environ(), "HOME="+dir, "XDG_CONFIG_HOME=", "XDG_DATA_HOME=")
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), c.want) {
			t.Errorf("%s: %q, %v, want %q", c.script, out, err, c.want)
		}
	}
}
