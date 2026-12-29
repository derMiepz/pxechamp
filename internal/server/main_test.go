package server

import (
	"log/slog"
	"regexp"
	"strings"
	"testing"
)

// The log of serve begins with the build, and only with what the build knows. With --daemon the one in the
// background writes it.
func TestLogBuild(t *testing.T) {
	oldLog, oldCommit, oldBuilt := slog.Default(), commit, buildTime
	defer func() { slog.SetDefault(oldLog); commit, buildTime = oldCommit, oldBuilt }()
	dev := map[bool]string{true: " dev=true"}[devBuild]
	for _, c := range []struct{ commit, built, args, want string }{
		{"abc1234", "2026-12-29T13:01:04Z", "", ` commit=abc1234 built=2026-12-29T13:01:04Z go=go1\.\S+`},
		{"", "", "", ` go=go1\.\S+`},
		{"dev", "", "", ` go=go1\.\S+`},
		{"abc1234", "", "--daemon", ""},
	} {
		var log strings.Builder
		slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
		commit, buildTime = c.commit, c.built
		if serve(append([]string{"--entries", "/nowhere"}, strings.Fields(c.args)...)) == nil {
			t.Fatal("it serves without entries")
		}
		want := "^$"
		if c.want != "" {
			want = `^time=\S+ level=INFO msg=pxechamp version=\S+` + c.want + dev + "\n"
		}
		if !regexp.MustCompile(want).MatchString(log.String()) {
			t.Errorf("%+v: %q", c, &log)
		}
	}
}
