package server

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"

	"github.com/wubbl0rz/pxechamp/guide"
	"github.com/wubbl0rz/pxechamp/internal/ui"
)

const helpUsage = `Usage: pxechamp help [--guide]

Show the overview of the commands, or the whole guide.

Options:
  --guide       show the whole guide in a pager, with contents
  -h, --help    show this help

Examples:
  pxechamp help
  pxechamp help --guide
`

func overview() {
	fmt.Printf("%s %s\nNetwork-boot x86_64 machines from a generated menu of installers and\n", ui.Bold("PXEChamp"), version())
	fmt.Printf("rescue systems, kept current.\n\n%s pxechamp COMMAND [options]\n", ui.Bold("Usage:"))
	fmt.Printf("\n%s\n", ui.Bold("Commands:"))
	for _, c := range commands {
		fmt.Printf("  %s  %s\n", ui.Cyan(fmt.Sprintf("%-12s", c.name)), c.summary)
	}
	fmt.Printf("\n%s\n  %s  show this help\n  %s   show the version\n", ui.Bold("Options:"), ui.Cyan("-h, --help"), ui.Cyan("--version"))
	fmt.Printf("\nRun %s for the options of a command,\n%s for the whole guide.\n%s %s\n",
		ui.Cyan("pxechamp COMMAND --help"), ui.Cyan("pxechamp help --guide"), ui.Bold("Online:"), repo+"/tree/master/guide")
}

func helpCmd(args []string) error {
	var all *bool
	rest, err := parseFlags(os.Stdout, "help", helpUsage, args, func(fs *flag.FlagSet) {
		all = fs.Bool("guide", false, "")
	})
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return usageError{"help", fmt.Sprintf("help takes only --guide, not %s\n  pxechamp %s --help · the help of a command", rest[0], rest[0])}
	}
	if *all {
		return showGuide(os.Stdout)
	}
	overview()
	return nil
}

// guidePages are the pages in the order of README.md (first), then any other by name.
func guidePages(fsys fs.FS) ([]string, error) {
	readme, err := fs.ReadFile(fsys, "README.md")
	if err != nil {
		return nil, err
	}
	pages := []string{"README.md"}
	for _, m := range regexp.MustCompile(`\]\(([a-z-]+\.md)\)`).FindAllStringSubmatch(string(readme), -1) {
		pages = append(pages, m[1])
	}
	all, err := fs.Glob(fsys, "*.md")
	for _, p := range all {
		if !slices.Contains(pages, p) {
			pages = append(pages, p)
		}
	}
	return pages, err
}

// showGuide shows every page: through man -l as one man page when man is there, else as
// Markdown through $PAGER or less, else on w. Pagers pass it through when w is no terminal.
func showGuide(w io.Writer) error {
	pages, err := guidePages(guide.Pages)
	if err != nil {
		return err
	}
	var md strings.Builder
	md.WriteString("# pxechamp guide\n\nEvery page of the guide, one after the other.\n\n## Contents\n\n")
	for _, p := range pages {
		b, _ := fs.ReadFile(guide.Pages, p)
		title, _, _ := strings.Cut(string(b), "\n")
		fmt.Fprintf(&md, "- %s\n", strings.TrimPrefix(title, "# "))
	}
	for _, p := range pages {
		b, err := fs.ReadFile(guide.Pages, p)
		if err != nil {
			return err
		}
		md.WriteString("\n")
		md.Write(b)
	}
	var cmd *exec.Cmd
	text := md.String()
	if man, err := exec.LookPath("man"); err == nil {
		cmd, text = exec.Command(man, "-l", "-"), roff(text)
	} else if p := strings.TrimSpace(os.Getenv("PAGER")); p != "" {
		cmd = exec.Command("/bin/sh", "-c", p)
	} else if less, err := exec.LookPath("less"); err == nil {
		cmd = exec.Command(less, "-FRX")
	} else {
		_, err := io.WriteString(w, text)
		return err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(text), w, os.Stderr
	err = cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() < 0 {
		return nil // the user quit the pager early (SIGPIPE, ^C)
	}
	return err
}

// roff turns the Markdown of the guide into a man page: headings, paragraphs, lists,
// code blocks and tables (as they are). Enough for these pages, not for any Markdown.
func roff(md string) string {
	esc := func(s string) string {
		s = strings.ReplaceAll(s, "\\", "\\e")
		s = regexp.MustCompile("`([^`]+)`").ReplaceAllString(s, `\fB$1\fR`)
		s = regexp.MustCompile(`\*\*([^*]+)\*\*`).ReplaceAllString(s, `\fB$1\fR`)
		s = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`).ReplaceAllString(s, "$1")
		if strings.HasPrefix(s, ".") || strings.HasPrefix(s, "'") {
			s = `\&` + s
		}
		return s
	}
	var b strings.Builder
	b.WriteString(".TH PXECHAMP 7 \"\" \"pxechamp " + version() + "\" \"pxechamp guide\"\n")
	code := false
	for _, l := range strings.Split(md, "\n") {
		switch {
		case strings.HasPrefix(strings.TrimSpace(l), "```"):
			code = !code
			b.WriteString(map[bool]string{true: ".PP\n.RS 4\n.nf\n", false: ".fi\n.RE\n"}[code])
		case code || strings.HasPrefix(l, "|"):
			if !code && strings.Trim(l, "|-: ") == "" {
				continue // the line under the head of a table
			}
			if !code {
				l = strings.Trim(strings.ReplaceAll(l, " | ", "  "), "| ")
				b.WriteString(".br\n")
			}
			b.WriteString(`\&` + strings.ReplaceAll(l, "\\", "\\e") + "\n")
		case strings.HasPrefix(l, "# "):
			b.WriteString(".SH \"" + strings.ToUpper(strings.TrimPrefix(l, "# ")) + "\"\n")
		case strings.HasPrefix(l, "## "), strings.HasPrefix(l, "### "):
			b.WriteString(".SS \"" + strings.TrimLeft(l, "# ") + "\"\n")
		case strings.HasPrefix(l, "- "), regexp.MustCompile(`^\d+\. `).MatchString(l):
			_, item, _ := strings.Cut(l, " ")
			b.WriteString(".IP \\(bu 2\n" + esc(item) + "\n")
		case strings.TrimSpace(l) == "":
			b.WriteString(".PP\n")
		case strings.HasPrefix(l, "<!--"):
		default:
			b.WriteString(esc(strings.TrimSpace(l)) + "\n")
		}
	}
	return b.String()
}
