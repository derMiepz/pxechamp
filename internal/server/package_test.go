package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The man pages have no warnings, the completions are valid and know every command.
func TestPackageFiles(t *testing.T) {
	dir := t.TempDir()
	if err := packageFiles([]string{dir}); err != nil {
		t.Fatal(err)
	}
	pages, _ := filepath.Glob(filepath.Join(dir, "man?", "*"))
	if len(pages) < len(commands)+5 {
		t.Errorf("only %d man pages", len(pages))
	}
	if _, err := exec.LookPath("groff"); err == nil {
		for _, p := range pages {
			if out, err := exec.Command("groff", "-k", "-man", "-Tutf8", "-ww", "-z", p).CombinedOutput(); err != nil || len(out) > 0 {
				t.Errorf("%s: %v\n%s", p, err, out)
			}
		}
	}
	for _, sh := range []string{"bash", "zsh", "fish"} {
		file := filepath.Join(dir, "completions", sh)
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range commands {
			if !strings.Contains(string(b), c.name) {
				t.Errorf("%s does not know %s", sh, c.name)
			}
		}
		if _, err := exec.LookPath(sh); err == nil {
			if out, err := exec.Command(sh, "-n", file).CombinedOutput(); err != nil {
				t.Errorf("%s: %v\n%s", sh, err, out)
			}
		}
	}
	out, err := exec.Command("bash", "-c", `. "$1"; COMP_WORDS=(pxechamp update debian-t) COMP_CWORD=2; _pxechamp; echo "${COMPREPLY[@]}"`, "-", filepath.Join(dir, "completions", "bash")).Output()
	if err != nil || !strings.Contains(string(out), "debian-trixie") {
		t.Errorf("bash completes %q, %v", out, err)
	}
}
