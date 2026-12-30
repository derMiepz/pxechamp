package server

import (
	"cmp"
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/wubbl0rz/pxechamp/guide"
)

var update = flag.Bool("update", false, "write the Usage blocks of guide/ from the --help texts")

// Each command has guide/COMMAND.md with its --help under "## Usage"; README.md links every
// page; the --help texts keep the rules (≤ 24 lines, ≤ 80 columns, examples).
func TestGuideUsage(t *testing.T) {
	for _, c := range commands {
		lines := strings.Split(strings.TrimSuffix(c.usage, "\n"), "\n")
		if len(lines) > 24 || !strings.HasPrefix(c.usage, "Usage: pxechamp "+c.name) || !strings.Contains(c.usage, "\nExamples:\n") ||
			!strings.Contains(c.usage, "-h, --help") {
			t.Errorf("%s --help: %d lines, needs Usage, Examples and -h, --help", c.name, len(lines))
		}
		for _, l := range lines {
			if utf8.RuneCountInString(l) > 80 {
				t.Errorf("%s --help: longer than 80 columns: %q", c.name, l)
			}
		}
		path := filepath.Join("guide", c.name+".md")
		b, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("%s has no guide page: %v", c.name, err)
			continue
		}
		md := string(b)
		_, rest, ok := strings.Cut(md, "\n## Usage\n\n```text\n")
		block, _, ok2 := strings.Cut(rest, "```\n")
		if !ok || !ok2 {
			t.Errorf("%s: no \"## Usage\" with a ```text block under it", path)
			continue
		}
		if block != c.usage {
			if *update {
				md = strings.Replace(md, "```text\n"+block+"```", "```text\n"+c.usage+"```", 1)
				if err := os.WriteFile(path, []byte(md), 0o644); err != nil {
					t.Fatal(err)
				}
			} else {
				t.Errorf("%s: the Usage block is stale (go test ./internal/server -run TestGuideUsage -update)", path)
			}
		}
	}
	pages, err := guidePages(guide.Pages)
	if err != nil {
		t.Fatal(err)
	}
	readme, _ := fs.ReadFile(guide.Pages, "README.md")
	for _, p := range pages[1:] {
		if !strings.Contains(string(readme), "("+p+")") {
			t.Errorf("guide/README.md does not link %s", p)
		}
	}
	for _, c := range commands {
		if !slices.Contains(pages, c.name+".md") {
			t.Errorf("no guide page for %s", c.name)
		}
	}
}

// Links to a page or heading of the guide lead somewhere.
func TestGuideLinks(t *testing.T) {
	pages, err := guidePages(guide.Pages)
	if err != nil {
		t.Fatal(err)
	}
	targets := map[string]bool{}
	links := map[string]string{} // target: where it was found
	fence := regexp.MustCompile("(?s)```.*?```")
	for _, p := range pages {
		b, _ := fs.ReadFile(guide.Pages, p)
		md, name := fence.ReplaceAllString(string(b), ""), strings.TrimSuffix(p, ".md")
		targets[name] = true
		for _, m := range regexp.MustCompile(`(?m)^#+ (.+)`).FindAllStringSubmatch(md, -1) {
			// as web/guide.js makes the ids
			id := regexp.MustCompile(`[^\p{L}\p{N} _-]`).ReplaceAllString(strings.ToLower(m[1]), "")
			id = name + "#" + strings.ReplaceAll(id, " ", "-")
			if targets[id] {
				t.Errorf("guide/%s has two headings %q", p, m[1])
			}
			targets[id] = true
		}
		for _, m := range regexp.MustCompile(`\]\((?:([A-Za-z-]+)\.md)?(#[^)]+)?\)`).FindAllStringSubmatch(md, -1) {
			links[cmp.Or(m[1], name)+m[2]] = "guide/" + p
		}
	}
	for _, f := range []string{"plugins/tinycore/entry.yaml", "plugins/tinycore/resolve.js", "plugins/talos/entry.yaml", "plugins/talos/resolve.js", "plugins/winpe.example/entry.yaml", "plugins/winpe.example/resolve.js.example"} {
		b, _ := os.ReadFile(f)
		m := regexp.MustCompile(`/guide/([a-z-]+)\.md(#\S+)?`).FindStringSubmatch(string(b))
		if m == nil {
			t.Errorf("%s does not link the guide", f)
			continue
		}
		links[m[1]+m[2]] = f
	}
	for l, where := range links {
		if !targets[l] {
			t.Errorf("%s links %s, which the guide does not have", where, l)
		}
	}
}

func TestRoff(t *testing.T) {
	r := roff("# pxechamp x\n\nText with `code` and [a link](x.md).\n\n- one\n\n```text\n.not a macro\n```\n| a | b |\n|---|---|\n| 1 | 2 |\n")
	for _, want := range []string{".SH \"PXECHAMP X\"", "Text with \\fBcode\\fR and a link.", ".IP \\(bu 2\none", ".nf\n\\&.not a macro\n.fi", "\\&a  b\n.br\n\\&1  2"} {
		if !strings.Contains(r, want) {
			t.Errorf("roff lacks %q:\n%s", want, r)
		}
	}
}
