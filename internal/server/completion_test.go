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
