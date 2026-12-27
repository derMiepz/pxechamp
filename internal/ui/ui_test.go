package ui

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPlain(t *testing.T) {
	defer SetColor(SetColor(false))
	var b strings.Builder
	Header(&b, "pxechamp", "all fine")
	Section(&b, "paths")
	kv := KV{}
	kv.Add("data", "/var/lib/pxechamp")
	kv.Add("custom folder", "%s", "/var/lib/pxechamp/custom")
	kv.Write(&b)
	b.WriteString("\n")
	Table(&b, []string{"entry", "size"}, [][]string{{"debian-trixie", "40 MiB"}, {"local", "0 B"}}, 1)
	Error(&b, errors.New("no terminal to ask\n  pxechamp passwd --stdin"))
	Problem(&b, "hint", "turn one on", "sudo pxechamp update local · downloads it")
	Problem(&b, "warning", "low space", "")
	want := `pxechamp  all fine

paths
    data           /var/lib/pxechamp
    custom folder  /var/lib/pxechamp/custom

  entry            size
  debian-trixie  40 MiB
  local             0 B
error: no terminal to ask
  pxechamp passwd --stdin
hint: turn one on
  sudo pxechamp update local · downloads it
warning: low space
`
	if b.String() != want {
		t.Errorf("got\n%s\nwant\n%s", b.String(), want)
	}
	if Aside("") != "" || Aside("x") != " · x" {
		t.Error("Aside")
	}
}

func TestColor(t *testing.T) {
	defer SetColor(SetColor(true))
	var b strings.Builder
	Problem(&b, "error", "broken", "pxechamp check · again")
	if want := "\033[31merror:\033[0m broken\n  \033[36mpxechamp check\033[0m \033[2m· again\033[0m\n"; b.String() != want {
		t.Errorf("%q, want %q", b.String(), want)
	}
	if v := visible(Bold("abc") + " · " + Dim("x")); v != 7 {
		t.Errorf("visible %d", v)
	}
	if c := cut(Bold("abcdef"), 4); visible(c) != 4 || !strings.HasSuffix(c, "…\033[0m") {
		t.Errorf("cut %q", c)
	}
}

func TestUnits(t *testing.T) {
	for n, want := range map[int64]string{512: "512 B", 4096: "4.0 KiB", 120 << 20: "120 MiB", 3328599654: "3.1 GiB"} {
		if got := Bytes(n); got != want {
			t.Errorf("Bytes(%d) = %s, want %s", n, got, want)
		}
	}
	for d, want := range map[time.Duration]string{850 * time.Millisecond: "850ms", 3400 * time.Millisecond: "3.4s", 72 * time.Second: "1m12s", 2 * time.Minute: "2m", time.Hour: "1h"} {
		if got := Dur(d); got != want {
			t.Errorf("Dur(%s) = %s, want %s", d, got, want)
		}
	}
	now := time.Now()
	for d, want := range map[time.Duration]string{10 * time.Second: "just now", 5 * time.Minute: "5m ago", 3 * time.Hour: "3h ago", 72 * time.Hour: "3d ago"} {
		if got := Ago(now.Add(-d), now); got != want {
			t.Errorf("Ago(%s) = %s, want %s", d, got, want)
		}
	}
}
