package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/net/websocket"
)

func TestFileName(t *testing.T) {
	for name, want := range map[string]string{
		"network.conf": "network.conf", "a b's \"c\" $(id);`x`.sh": "a b's \"c\" $(id);`x`.sh", "🧚.txt": "🧚.txt", ".bashrc": ".bashrc",
		"-rf": "_rf", "../../etc/passwd": ".._.._etc_passwd", "a\nb\x00\x1b[31m": "a_b__[31m", "\xff.txt": "_.txt",
		"": "file", ".": "file", "..": "file",
	} {
		if got := fileName(name); got != want {
			t.Errorf("%q is %q, want %q", name, got, want)
		}
	}
	for _, long := range []string{strings.Repeat("ü", 300) + ".conf", "x." + strings.Repeat("é", 300)} {
		if got := fileName(long); len(got) > 200 || len(got) < 199 || !utf8.ValidString(got) || strings.HasSuffix(long, ".conf") != strings.HasSuffix(got, ".conf") {
			t.Errorf("%d bytes: %q", len(got), got)
		}
	}
}

func TestDropFile(t *testing.T) {
	ts := withTool(t)
	c := ts.loggedIn(t)
	ts.typedLinux(t, mac1, "nas")
	at := func(mac, query string) string { return "/api/clients/" + mac + "/file?" + query }
	ts.want(t, http.DefaultClient, "GET", at(mac1, "name=a&size=1"), "", 401, "")
	ts.want(t, c, "GET", at(mac1, "name=a"), "", 400, "size")
	ts.want(t, c, "GET", at("52:54:00:99:00:02", "name=a&size=1"), "", 404, "")
	u, _ := url.Parse(ts.URL)
	drop := func(name, size string, parts ...string) (last fileState) {
		config, _ := websocket.NewConfig(strings.Replace(ts.URL, "http", "ws", 1)+at(mac1, url.Values{"name": {name}, "size": {size}}.Encode()), ts.URL)
		for _, k := range c.Jar.Cookies(u) {
			config.Header.Add("Cookie", k.String())
		}
		ws, err := websocket.DialConfig(config)
		if err != nil {
			t.Fatal(err)
		}
		defer ws.Close()
		for {
			var text string
			if websocket.Message.Receive(ws, &text) != nil {
				return last
			}
			last = fileState{}
			json.Unmarshal([]byte(text), &last)
			if len(parts) > 0 {
				websocket.Message.Send(ws, []byte(parts[0]))
				parts = parts[1:]
			}
		}
	}
	if f := drop("-a\nb", "6", "one", "two"); f.Path != "/root/_a_b=onetwo" || f.Done != 6 {
		t.Errorf("%+v", f)
	}
	if f := drop("empty", "0"); f.Path != "/root/empty=" {
		t.Errorf("%+v", f)
	}
	if f := drop("big", "1001"); f.Free == nil || *f.Free != 1000 {
		t.Errorf("%+v", f)
	}
	if f := drop("more", "4", "one", "two"); f.Path != "" {
		t.Errorf("more than it said: %+v", f)
	}
	ts.want(t, c, "GET", "/api/v1/machines/"+mac1+"/log", "", 200, "File from the web UI: /root/_a_b=onetwo")
	ts.app.consoles.get(mac1).scr.linux.Files = false
	ts.want(t, c, "GET", at(mac1, "name=a&size=1"), "", 404, "")
}
