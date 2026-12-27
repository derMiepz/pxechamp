// Package ui formats the terminal output of pxechamp the vmchamp way
// (docs: output-style): reports, key/value blocks, tables, results and
// problems git-style. Colors only when stdout is a terminal and NO_COLOR is
// unset; every colored word reads the same without them.
package ui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"golang.org/x/term"
)

// Terminal tells whether stdout is a terminal; only looks depend on it.
var Terminal = term.IsTerminal(int(os.Stdout.Fd()))

var color = Terminal && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"

// SetColor turns colors on or off and returns what they were (tests).
func SetColor(on bool) (old bool) {
	old, color = color, on
	return old
}

func paint(code string) func(string) string {
	return func(s string) string {
		if !color || s == "" {
			return s
		}
		return "\033[" + code + "m" + s + "\033[0m"
	}
}

// Bold is for names and titles, Dim for secondary text, Cyan for commands, Green, Yellow
// and Red for state words (ok, to look at, broken).
var Bold, Dim, Cyan, Green, Yellow, Red = paint("1"), paint("2"), paint("36"), paint("32"), paint("33"), paint("31")

// Aside is a dim " · s", the extra information of a value; "" for "".
func Aside(s string) string {
	if s == "" {
		return ""
	}
	return " " + Dim("· "+s)
}

// Header prints the first line of a report: "NAME  state", the name bold.
func Header(w io.Writer, name, state string) {
	fmt.Fprintf(w, "%s  %s\n", Bold(name), state)
}

// Section prints the title of a block: a blank line, then the title bold.
func Section(w io.Writer, title string) {
	fmt.Fprintf(w, "\n%s\n", Bold(title))
}

// KV is a block of key/value lines: indent 4, the keys dim in a column as wide as the
// widest (at least 10), then two spaces.
type KV [][2]string

func (kv *KV) Add(key, f string, a ...any) { *kv = append(*kv, [2]string{key, fmt.Sprintf(f, a...)}) }

func (kv KV) Write(w io.Writer) {
	width := 10
	for _, r := range kv {
		width = max(width, len([]rune(r[0])))
	}
	for _, r := range kv {
		fmt.Fprintf(w, "    %s  %s\n", Dim(fmt.Sprintf("%-*s", width, r[0])), r[1])
	}
}

// Table prints rows under a dim lower-case head, indent 2, two spaces between columns,
// the columns in right right-aligned and, on a terminal, the lines cut to its width.
func Table(w io.Writer, head []string, rows [][]string, right ...int) {
	all := append([][]string{head}, rows...)
	width := make([]int, len(head))
	for _, r := range all {
		for i, c := range r {
			width[i] = max(width[i], visible(c))
		}
	}
	cols, _, err := term.GetSize(int(os.Stdout.Fd()))
	for n, r := range all {
		var b strings.Builder
		for i, c := range r {
			pad := strings.Repeat(" ", width[i]-visible(c))
			switch {
			case slices.Contains(right, i):
				c = pad + c
			case i < len(r)-1:
				c += pad
			}
			if i > 0 {
				b.WriteString("  ")
			}
			b.WriteString(c)
		}
		line := "  " + b.String()
		if Terminal && err == nil && visible(line) > cols {
			line = cut(line, cols)
		}
		if n == 0 {
			line = Dim(line)
		}
		fmt.Fprintln(w, line)
	}
}

// Problem prints "kind: what" (error, warning or hint), then the fix on the next line,
// indented 2: a command in cyan, a " · aside" after it dim.
func Problem(w io.Writer, kind, what, fix string) {
	tag := map[string]func(string) string{"error": Red, "warning": Yellow}[kind]
	if tag == nil {
		tag = Dim
	}
	fmt.Fprintf(w, "%s %s\n", tag(kind+":"), what)
	if fix != "" {
		cmd, aside, _ := strings.Cut(fix, " · ")
		if strings.HasPrefix(cmd, "pxechamp ") || strings.HasPrefix(cmd, "sudo ") {
			cmd = Cyan(cmd)
		}
		fmt.Fprintf(w, "  %s%s\n", cmd, Aside(aside))
	}
}

// Error prints err git-style. The lines of its message after the first are the fix:
// errors.New("no terminal\n  pxechamp passwd --stdin").
func Error(w io.Writer, err error) {
	what, fix, _ := strings.Cut(err.Error(), "\n")
	Problem(w, "error", what, strings.TrimSpace(fix))
}

// Fix is an error whose message names the command that fixes it, the form Error reads.
func Fix(err error, fix string) error { return errors.New(err.Error() + "\n  " + fix) }

// Bytes formats n in IEC units: 512 B, 4.0 KiB, 120 MiB, 3.1 GiB.
func Bytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	f, unit := float64(n)/1024, 0
	for f >= 1024 && unit < 4 {
		f, unit = f/1024, unit+1
	}
	if f >= 100 {
		return fmt.Sprintf("%.0f %s", f, []string{"KiB", "MiB", "GiB", "TiB", "PiB"}[unit])
	}
	return fmt.Sprintf("%.1f %s", f, []string{"KiB", "MiB", "GiB", "TiB", "PiB"}[unit])
}

// Dur formats d: 850ms, 3.4s, 1m12s, 2m, 1h.
func Dur(d time.Duration) string {
	unit := time.Second
	switch {
	case d < time.Second:
		unit = time.Millisecond
	case d < time.Minute:
		unit = 100 * time.Millisecond
	}
	s := d.Round(unit).String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	return strings.Replace(s, "h0m", "h", 1)
}

// Ago formats how long before now t was: just now, 5m ago, 3h ago, 2d ago.
func Ago(t, now time.Time) string {
	switch d := now.Sub(t); {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

// visible is how many runes s shows: without color codes.
func visible(s string) int {
	n, esc := 0, false
	for _, r := range s {
		switch {
		case r == '\033':
			esc = true
		case esc:
			esc = r != 'm'
		default:
			n++
		}
	}
	return n
}

// cut shortens s to n visible runes, the last one "…".
func cut(s string, n int) string {
	var b strings.Builder
	shown, esc := 0, false
	for _, r := range s {
		switch {
		case r == '\033' || esc:
			esc = r != 'm'
		case shown == n-1:
			if color {
				return b.String() + "…\033[0m"
			}
			return b.String() + "…"
		default:
			shown++
		}
		b.WriteRune(r)
	}
	return b.String()
}
