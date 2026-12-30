package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// writePlugin writes files of the plugin id into data.
func writePlugin(t *testing.T, data, id string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		writeCustom(t, data, map[string]string{"image-plugins/" + id + "/" + name: text})
	}
}

const ownYAML = "name: Mine\ncategory: tools\nboot:\n  kernel: vmlinuz\n  initrd: [sub/initrd]\n  cmdline: ks={{.URL}}/ks.cfg s={{.URL}}/seed/\n"

func ownFiles() map[string]string {
	return map[string]string{"entry.yaml": ownYAML, "vmlinuz": "kernel", "sub/initrd": "initrd", "ks.cfg": "ks", "seed/user-data": "seed", "secret": "secret"}
}

// A plugin comes, changes, breaks and goes while the server runs.
func TestPlugins(t *testing.T) {
	ts := newTestApp(t)
	c, data, p := ts.loggedIn(t), ts.app.about.Data, ts.app.plugins
	writePlugin(t, data, "mine", ownFiles())
	p.scan()
	if ts.row(t, "mine") != "off" || strings.Contains(ts.menu(t), "item mine ") {
		t.Fatalf("not off at first: %s", ts.row(t, "mine"))
	}
	var list struct{ Images []entryJSON }
	_, body := ts.call(t, c, "GET", "/api/v1/images", "")
	json.Unmarshal([]byte(body), &list)
	for _, e := range list.Images {
		if own := slices.Contains([]string{"mine", "tinycore", "talos"}, e.ID); own != (e.Own == "plugin") {
			t.Errorf("%s: own %q", e.ID, e.Own)
		}
	}
	ts.want(t, c, "PUT", "/api/entries/mine", `{"enabled":true}`, 204, "")
	if m := ts.menu(t); !strings.Contains(m, "item mine Mine\n") || !strings.Contains(m, "/files/mine/vmlinuz ks=http://10.0.0.2/files/mine/ks.cfg s=http://10.0.0.2/files/mine/seed/ ") {
		t.Fatalf("menu:\n%s", m)
	}
	for path, want := range map[string]int{"vmlinuz": 200, "sub/initrd": 200, "ks.cfg": 200, "seed/user-data": 200, "seed/none": 404,
		"secret": 404, "entry.yaml": 404, "seed/..%2fsecret": 400} {
		if status, _ := ts.call(t, http.DefaultClient, "GET", "/files/mine/"+path, ""); status != want {
			t.Errorf("%s: %d, want %d", path, status, want)
		}
	}
	// a script of the user puts a new kernel there: taken at once
	next := filepath.Join(p.dir, "mine", ".next")
	if err := errors.Join(os.WriteFile(next, []byte("newer"), 0o644), os.Rename(next, filepath.Join(p.dir, "mine", "vmlinuz"))); err != nil {
		t.Fatal(err)
	}
	ts.want(t, http.DefaultClient, "GET", "/files/mine/vmlinuz", "", 200, "newer")
	if to, ok := ts.app.target("mine", "efi"); !ok || to.problem != "" {
		t.Errorf("as the next boot: %+v", to)
	}

	writePlugin(t, data, "mine", map[string]string{"entry.yaml": ownYAML + "colour: red\n"})
	p.scan()
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"plugins":[{"id":"mine","problem":"entry.yaml:7: field colour not found"}]`)
	if strings.Contains(ts.menu(t), "item mine ") {
		t.Error("broken, but in the menu")
	}
	writePlugin(t, data, "mine", map[string]string{"entry.yaml": strings.Replace(ownYAML, "Mine", "Better", 1)})
	p.scan()
	if !strings.Contains(ts.menu(t), "item mine Better\n") { // still on
		t.Error("repaired, but not in the menu")
	}

	// taken out of the menu the folder stays, and without the folder nothing does
	ts.want(t, c, "PUT", "/api/entries/mine", `{"enabled":false}`, 204, "")
	if _, err := os.Stat(filepath.Join(p.dir, "mine/vmlinuz")); err != nil {
		t.Error(err)
	}
	install(t, data, "mine", "1")
	os.RemoveAll(filepath.Join(p.dir, "mine"))
	p.scan()
	states, _ := loadStates(ts.app.db)
	if _, there := states["mine"]; there || ts.app.upd.entry("mine") != nil || installed(data, "mine") != "" {
		t.Error("something of it is left")
	}
}

// The faults, each with its place.
func TestPluginFaults(t *testing.T) {
	ts := newTestApp(t)
	data, p := ts.app.about.Data, ts.app.plugins
	js := "function resolve() { return {} }"
	boot := "name: X\nboot: {kernel: k}\n"
	want := map[string]string{}
	for _, c := range []struct {
		id    string
		files map[string]string
		want  string
	}{
		{"no-yaml", map[string]string{"k": ""}, "entry.yaml"},
		{"syntax", map[string]string{"entry.yaml": "name: X\n  boot: y: z\n"}, "entry.yaml:"},
		{"category", map[string]string{"entry.yaml": "name: X\nscript: exit\ncategory: games\n"}, `entry.yaml:3: category "games" is none of install,`},
		{"no-file", map[string]string{"entry.yaml": boot}, `entry.yaml:2: boot has the file "k", which is not beside entry.yaml`},
		{"option", map[string]string{"entry.yaml": boot + "options: [{name: A}]\n", "k": ""}, "entry.yaml:3: option \"A\""},
		{"template", map[string]string{"entry.yaml": "name: X\nscript: '{{.Nope}}'\n"}, "entry.yaml:2: script: "},
		{"js", map[string]string{"entry.yaml": boot, "resolve.js": "\nfunction resolve( {\n"}, "resolve.js:"},
		{"always", map[string]string{"entry.yaml": boot + "always: true\n", "resolve.js": js}, "only for built-in images"},
		{"uses", map[string]string{"entry.yaml": boot + "uses: no-yaml\n"}, "uses no-yaml, which is no built-in image"},
		{"debian-trixie", map[string]string{"entry.yaml": boot, "resolve.js": js}, `"debian-trixie" is already a built-in image. Give your folder another name.`},
		{"Big", map[string]string{"entry.yaml": boot, "k": ""}, "only small letters"},
		{"menu", map[string]string{"entry.yaml": boot, "k": ""}, "itself. Give your folder another name."},
		{"iso-x", map[string]string{"entry.yaml": boot, "k": ""}, "itself. Give your folder another name."},
		{"good", map[string]string{"entry.yaml": boot, "k": ""}, ""},
	} {
		writePlugin(t, data, c.id, c.files)
		if c.want != "" {
			want[c.id] = c.want
		}
	}
	writePlugin(t, data, "link-out", map[string]string{"entry.yaml": boot})
	os.Symlink("/etc/passwd", filepath.Join(p.dir, "link-out/k"))
	os.Symlink("good", filepath.Join(p.dir, "linked"))
	want["link-out"], want["linked"] = "k: a link out of the folder", "this is a link"
	os.WriteFile(filepath.Join(p.dir, "README"), nil, 0o644) // no folder: nobody's business
	p.scan()
	for _, f := range p.faults() {
		if want[f.ID] == "" || !strings.Contains(f.Problem, want[f.ID]) || strings.Contains(f.Problem, "main.") {
			t.Errorf("%s: %q, want %q", f.ID, f.Problem, want[f.ID])
		}
		delete(want, f.ID)
	}
	if len(want) > 0 {
		t.Errorf("no fault: %v", want)
	}
	if ts.app.upd.entry("good") == nil || ts.app.upd.entry("debian-trixie").plugin {
		t.Error("the good one is missing, or a built-in one was replaced")
	}
	os.RemoveAll(filepath.Join(p.dir, "debian-trixie"))
	p.scan()
	if ts.app.upd.entry("debian-trixie") == nil {
		t.Error("the built-in image went with the plugin")
	}
}

// A folder x.example is no plugin until somebody renames it. The folder winpe of 0.1.0-beta.2 stays as it is.
func TestExampleFolder(t *testing.T) {
	ts := newTestApp(t)
	data, p, c := ts.app.about.Data, ts.app.plugins, ts.loggedIn(t)
	dir := filepath.Join(p.dir, "winpe")
	writePlugin(t, data, "my.example", map[string]string{"entry.yaml": "broken: ["})
	p.scan()
	if _, body := ts.call(t, c, "GET", "/api/v1/images", ""); strings.Contains(body, "winpe") || !strings.Contains(body, `"plugins":[]`) {
		t.Errorf("an example is in the web UI: %s", body)
	}
	if own, faults, err := loadPlugins(data, nil); len(own) != 2 || len(faults) != 0 || err != nil {
		t.Errorf("check: %v %v %v", own, faults, err)
	}
	writePlugin(t, data, "winpe.example", map[string]string{"boot.wim": "wim"})
	if err := os.Rename(dir+example, dir); err != nil {
		t.Fatal(err)
	}
	p = newPlugins(data, ts.app.upd, nil) // it does not come back
	if e := ts.app.upd.entry("winpe"); e == nil || e.warning != "" || len(p.faults()) != 0 || isDir(dir+example) {
		t.Errorf("renamed: %+v, faults %v", e, p.faults())
	}

	setSetting(ts.app.db, "examples", "talos tinycore winpe") // of 0.1.0-beta.2
	os.Remove(filepath.Join(dir, "boot.wim"))
	newPlugins(data, ts.app.upd, nil)
	if e := ts.app.upd.entry("winpe"); e == nil || !strings.Contains(e.warning, `"boot.wim"`) || isDir(dir+example) {
		t.Errorf("of beta.2, without boot.wim: %+v", e)
	}
	os.RemoveAll(dir)
	newPlugins(data, ts.app.upd, nil)
	if isDir(dir) || isDir(dir+example) {
		t.Error("deleted, it came back")
	}
}

// A script that starts a file that is nowhere stays in the menu, as in 0.1.0-beta.2: it may have another way.
func TestPluginWarns(t *testing.T) {
	ts := newTestApp(t)
	data, p, c := ts.app.about.Data, ts.app.plugins, ts.loggedIn(t)
	const warning = `entry.yaml:2: script has the file \"a.efi\", which is not beside entry.yaml, and no resolve.js downloads it`
	writePlugin(t, data, "mine", map[string]string{"entry.yaml": "name: X\nscript: |\n  # chain {{.URL}}/old.efi\n  initrd {{.URL}}/extra x ||\n  chain {{.URL}}/a.efi || goto failed\n"})
	p.scan()
	ts.want(t, c, "PUT", "/api/entries/mine", `{"enabled":true}`, 204, "")
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"warning":"`+warning+`"`)
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"plugins":[]`)
	if !strings.Contains(ts.menu(t), "item mine X\n") {
		t.Error("not in the menu")
	}
	writePlugin(t, data, "mine", map[string]string{"a.efi": "efi"})
	p.scan()
	if e := ts.app.upd.entry("mine"); e == nil || e.warning != "" {
		t.Errorf("with the file: %+v", e)
	}
}

// A script gets wimboot from the program, and what follows it in the menu never starts by itself.
func TestPluginScript(t *testing.T) {
	ts := newTestApp(t, &Entry{ID: "pe", Name: "PE", Always: true, Script: "kernel ${server}/client/wimboot\nboot || goto failed\n"})
	if m := ts.menu(t); !strings.Contains(m, "/client/wimboot\nboot || goto failed\nimgfree\nchain --replace --autofree --timeout 10000 ${server}/boot.ipxe${own} || goto menu\n") {
		t.Errorf("menu:\n%s", m)
	}
	ts.want(t, http.DefaultClient, "GET", "/client/wimboot", "", 200, string(embedded("windows/wimboot")))
}

// The labels of the menu itself are no ID.
func TestMenuLabels(t *testing.T) {
	ts := newTestApp(t, &Entry{ID: "x", Name: "x", Script: "exit"})
	labels := map[string]bool{}
	for _, own := range []string{"", "?own=1"} {
		_, m := ts.call(t, http.DefaultClient, "GET", "/boot.ipxe"+own, "")
		for _, l := range regexp.MustCompile(`(?m)^:([a-z-]+)$`).FindAllStringSubmatch(m, -1) {
			if l[1] != "x" {
				labels[l[1]] = true
			}
		}
	}
	for l := range labels {
		if !slices.Contains(menuLabels, l) {
			t.Errorf("menuLabels lacks %s", l)
		}
	}
}

// The examples are there at first, work, and do not come back. One that is new comes to who has another one still.
func TestExamplePlugins(t *testing.T) {
	ts := newTestApp(t)
	data := ts.app.about.Data
	withTransport(t, upstream{})
	for id, version := range map[string]string{"tinycore": "17.1", "talos": "1.15.0"} {
		e := ts.app.upd.entry(id)
		if e == nil || ts.row(t, id) != "off" {
			t.Fatalf("no %s, or it is on", id)
		}
		r, err := resolve(context.Background(), e, func(string) {})
		if err != nil || r.Version != version || len(r.Files) != 2 || r.Files[1].Name != e.Boot.Initrd[0].File || r.Files[0].Name != e.Boot.Kernel {
			t.Errorf("%+v %v", r, err)
		}
	}
	remove := func(id string) { os.RemoveAll(filepath.Join(pluginDir(data), id)) }
	known := func(what string, want ...string) {
		t.Helper()
		if p := newPlugins(data, ts.app.upd, nil); !slices.Equal(slices.Sorted(maps.Keys(p.known)), want) {
			t.Errorf("%s: %v, want %v", what, p.known, want)
		}
	}
	remove("talos")
	known("deleted", "tinycore")
	forget := func() { ts.app.db.Exec("DELETE FROM settings WHERE key = 'examples'") }
	forget()
	known("from 0.1.0-beta.1", "talos", "tinycore")
	remove("talos")
	remove("winpe.example")
	remove("tinycore")
	known("all deleted")
	forget()
	known("from 0.1.0-beta.1, deleted there")
	writePlugin(t, data, "talos", map[string]string{"entry.yaml": ownYAML, "vmlinuz": "", "sub/initrd": ""})
	os.CopyFS(filepath.Join(pluginDir(data), "tinycore"), os.DirFS("plugins/tinycore"))
	known("one of their own with that name", "talos", "tinycore")
	if b, _ := os.ReadFile(filepath.Join(pluginDir(data), "talos/entry.yaml")); string(b) != ownYAML {
		t.Error("the folder of the user is another one now")
	}
}

// The Windows PE that is built anew again and again: the resolve.js.example of the example.
// A machine that is loading the old boot.wim gets all of it.
func TestOwnWinPE(t *testing.T) {
	ts := newTestApp(t)
	c, data, up := ts.loggedIn(t), ts.app.about.Data, newTestUpstream(t)
	os.Rename(filepath.Join(pluginDir(data), "winpe.example"), filepath.Join(pluginDir(data), "winpe"))
	b, err := os.ReadFile(filepath.Join(pluginDir(data), "winpe/resolve.js.example"))
	js := string(b)
	if err != nil || !strings.Contains(js, "https://files.example.org/winpe/") {
		t.Fatal(err, js)
	}
	writePlugin(t, data, "winpe", map[string]string{"resolve.js": strings.Replace(js, "https://files.example.org/winpe/", up.URL+"/", 1)})
	ts.app.plugins.scan()
	e := ts.app.upd.entry("winpe")
	release := func(version, text string) {
		t.Helper()
		wim := bytes.Repeat([]byte(text), 4<<20) // more than the sockets hold
		up.files = map[string][]byte{"/version.txt": []byte(version + "\r\n"), "/boot.wim": wim, "/sha256sum.txt": []byte(sum256(wim) + "  boot.wim\n")}
		if _, err := updateEntry(context.Background(), data, e, func(string, int64, int64) {}); err != nil {
			t.Fatal(err)
		}
	}
	load := func() io.ReadCloser {
		t.Helper()
		r, err := http.Get(ts.URL + "/files/winpe/boot.wim")
		if err != nil || r.StatusCode != 200 {
			t.Fatal(r, err)
		}
		return r.Body
	}
	all := func(r io.ReadCloser, text string) {
		t.Helper()
		defer r.Close()
		if b, err := io.ReadAll(r); err != nil || !bytes.Equal(b, bytes.Repeat([]byte(text), 4<<20)) {
			t.Errorf("%d bytes, %v, want only %q", len(b), err, text)
		}
	}
	release("2026.1", "old.")
	setEnabled(ts.app.db, "winpe", true)
	if m := ts.menu(t); !strings.Contains(m, "item winpe My WinPE 2026.1\n") || !strings.Contains(m, "/files/winpe/boot.wim boot.wim") {
		t.Errorf("menu:\n%s", m)
	}
	loading := load()
	release("2026.2", "new.")
	all(loading, "old.")
	all(load(), "new.")
	ts.want(t, c, "GET", "/api/v1/images", "", 200, `"plugins":[]`)
}

// check and update know the plugins. update turns one on that has nothing to download, and extracts again
// when extract was changed.
func TestPluginCommands(t *testing.T) {
	up := newTestUpstream(t)
	data := t.TempDir()
	run := func(cmd func([]string) error, id string) error { return cmd([]string{"--data", data, id}) }
	writePlugin(t, data, "mine", ownFiles())
	writePlugin(t, data, "broken", map[string]string{"entry.yaml": "name: X\n"})
	if err := run(checkCmd, "mine"); err != nil {
		t.Errorf("check: %v", err)
	}
	if run(checkCmd, "broken") != errReported || run(updateCmd, "broken") != errReported {
		t.Error("nothing wrong with the broken one")
	}
	if err := run(updateCmd, "mine"); err != nil {
		t.Errorf("update: %v", err)
	}
	tool := testEntryDir(t, up.URL, toolYAML)
	js, _ := os.ReadFile(filepath.Join(tool, "tool/resolve.js"))
	tgz := makeTar(t, bootFiles, "gz")
	up.release("1.0", "tool-1.0.tar.gz", tgz, sum256(tgz))
	for _, yaml := range []string{toolYAML, strings.Replace(toolYAML, "[boot/**]", "[boot/**, docs/readme]", 1)} {
		writePlugin(t, data, "tool", map[string]string{"entry.yaml": yaml, "resolve.js": string(js)})
		if err := run(updateCmd, "tool"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(data, "entries/tool/current/docs/readme")); err != nil {
		t.Error(err)
	}
	db, err := openDB(filepath.Join(data, "pxechamp.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if states, _ := loadStates(db); !states["mine"].Enabled || !states["tool"].Enabled {
		t.Errorf("not on: %+v", states)
	}
}

// The skill has every field and function there is and no other, and its examples load.
func TestSkill(t *testing.T) {
	s := skill()
	if strings.Contains(s, "{{tinycore") || strings.Count(s, "\n") > 500 {
		t.Error("the example is not in it, or it is too long")
	}
	section := func(from, to string) string {
		_, rest, ok := strings.Cut(s, from)
		text, _, ok2 := strings.Cut(rest, to)
		if !ok || !ok2 {
			t.Fatalf("no part from %q to %q", from, to)
		}
		return text
	}
	same := func(what, text, name string, want []string) {
		t.Helper()
		var got []string
		for _, row := range regexp.MustCompile("(?m)^\\| (`[^|]*) \\|").FindAllStringSubmatch(text, -1) {
			for _, m := range regexp.MustCompile("`("+name+")[(`]").FindAllStringSubmatch(row[1], -1) {
				got = append(got, m[1])
			}
		}
		slices.Sort(got)
		got = slices.Compact(got) // http.signed has two rows
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s:\nskill %v\ncode  %v", what, got, want)
		}
	}
	tagged := func(v any, tag string, without ...string) (names []string) {
		for _, f := range reflect.VisibleFields(reflect.TypeOf(v)) {
			if n := f.Tag.Get(tag); n != "" && n != "-" && !slices.Contains(without, n) {
				names = append(names, n)
			}
		}
		return names
	}
	same("entry.yaml", section("\n## entry.yaml\n", "\n## "), `[a-z_]+`, tagged(Entry{}, "yaml", "always", "custom_files", "terms", "languages"))
	js := section("\n## resolve.js\n", "\n| function |")
	same("resolve()", js, `[A-Za-z0-9]+`, tagged(Resolved{}, "json", "sha1"))
	functions := []string{"log"}
	for o, fns := range (hostAPI{}).objects() {
		for f := range fns {
			if f != "signify" { // old, still there for plugins that have it
				functions = append(functions, o+"."+f)
			}
		}
	}
	same("functions", section("\n| function |", "\nAn error"), `[a-z.A-Z]+`, functions)

	data := t.TempDir()
	blocks := regexp.MustCompile("(?s)```yaml\n(.*?)```").FindAllStringSubmatch(s, -1)
	if len(blocks) != 4 {
		t.Fatalf("%d examples", len(blocks))
	}
	guide, _ := os.ReadFile("guide/custom.md")
	blocks = append(blocks, regexp.MustCompile("(?s)```yaml\n(.*?)```").FindAllStringSubmatch(string(guide), -1)...)
	for i, b := range blocks {
		id := string(rune('a' + i))
		if strings.Contains(b[1], "extract:") {
			writePlugin(t, data, id, map[string]string{"resolve.js": "function resolve() {}"})
		}
		writePlugin(t, data, id, map[string]string{"entry.yaml": b[1], "vmlinuz": "", "vmlinuz64": "", "initrd.img": "", "corepure64.gz": "", "boot.wim": ""})
		if _, err := loadPlugin(pluginDir(data), id, nil); err != nil {
			t.Errorf("example %d: %v", i, err)
		}
	}
}
