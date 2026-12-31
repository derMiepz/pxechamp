package server

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// printed is what f writes to stdout.
func printed(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old, text := os.Stdout, make(chan string)
	go func() { b, _ := io.ReadAll(r); text <- string(b) }()
	os.Stdout = w
	defer func() { os.Stdout = old }()
	f()
	w.Close()
	return <-text
}

const jsYAML = "name: X\nboot: {kernel: k}\n"

// check says where it looked and what is wrong there, for DATA and for a folder anywhere.
func TestCheck(t *testing.T) {
	data, away := t.TempDir(), t.TempDir()
	repo, _ := os.Getwd()
	defer func(files fs.FS) { embeddedFiles = files }(embeddedFiles)
	embeddedFiles = os.DirFS(repo) // the test goes to other folders
	check := func(fails bool, args ...string) string {
		t.Helper()
		var err error
		out := printed(t, func() { err = checkCmd(append([]string{"--data", data}, args...)) })
		if err != nil && err != errReported {
			out += err.Error()
		}
		if (err != nil) != fails {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	has := func(out string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("no %q in\n%s", w, out)
			}
		}
	}
	has(check(false, "uefi-shell"), "looked in "+pluginDir(data)+" · there is no such folder, so no image plugins")
	os.MkdirAll(pluginDir(data), 0o755)
	has(check(true, "my-linux"), "looked in "+pluginDir(data)+" · no image plugins there", `no image "my-linux"`)

	put := func(id string, files map[string]string) string {
		for name, text := range files {
			path := filepath.Join(away, id, name)
			os.MkdirAll(filepath.Dir(path), 0o755)
			os.WriteFile(path, []byte(text), 0o644)
		}
		return filepath.Join(away, id)
	}
	put("my-linux", ownFiles())
	has(check(false, filepath.Join(away, "my-linux")+"/"), "checked "+away+"/my-linux\n", "my-linux", "downloads nothing", "in the boot menu:")
	has(check(true, put("js", map[string]string{"entry.yaml": jsYAML, "resolve.js": "\nfunction resolve( {\n"})), "error: js: ", "resolve.js:3")
	has(check(true, put("run", map[string]string{"entry.yaml": jsYAML, "resolve.js": "function resolve() {\n  log('here')\n  nope()\n}"})), "run: here\n", "nope is not defined at run/resolve.js:3")
	has(check(true, put("empty", map[string]string{"x": ""})), "there is no entry.yaml in the folder")
	has(check(true, put("debian-trixie", ownFiles())), `"debian-trixie" is already a built-in image. Give your folder another name.`)
	has(check(true, filepath.Join(away, "none")), "there is no folder "+away+"/none")
	has(check(true, filepath.Join(away, "js/entry.yaml")), "is a file, not the folder")

	// an example: that of DATA by its name, or a folder anywhere
	os.CopyFS(filepath.Join(pluginDir(data), "winpe.example"), os.DirFS(repo+"/plugins/winpe.example"))
	has(check(false, "--entries", pluginParent(t, "js")), "looked in "+pluginDir(data)+" · no image plugins there") // not the built-in ones: they ask the internet
	hint := "hint: winpe.example is an example: rename the folder to winpe to use it"
	has(check(false, "winpe.example"), "checked "+pluginDir(data)+"/winpe.example\n", `warning: winpe: entry.yaml:`, `the file "boot.wim"`, hint)
	has(check(false, pluginDir(data)+"/winpe.example/"), hint)

	// without a slash: an image with this ID first, then a folder here
	t.Chdir(away)
	writePlugin(t, data, "js", ownFiles())
	has(check(false, "js"), "looked in "+pluginDir(data)+" · 1 image plugin\n")
	has(check(false, "my-linux"), "checked "+away+"/my-linux\n")
	has(check(true, "./js"), "resolve.js:3")
	t.Chdir("my-linux")
	has(check(false, "."), "checked "+away+"/my-linux\n")

	// through a link; one in DATA is a fault, as for the server
	os.Symlink("my-linux", filepath.Join(away, "link"))
	os.Symlink(filepath.Join(away, "my-linux"), filepath.Join(pluginDir(data), "linked"))
	for _, path := range []string{filepath.Join(away, "link"), filepath.Join(pluginDir(data), "linked")} {
		t.Chdir(path)
		inData := filepath.Base(path) == "linked"
		want := map[bool]string{false: "checked " + away + "/my-linux\n", true: "this is a link: put the folder itself here"}[inData]
		has(check(inData, "."), want)
		has(check(inData, path+"/"), want)
	}
	os.Remove(filepath.Join(pluginDir(data), "linked"))
	t.Chdir(away)

	// what a stranger wrote does not reach the terminal as it is
	for _, js := range []string{`log("\x1b[2J\x1b]0;title\x07\r\u009bb\nsecond line"); return {version: "1", url: "ftp://x/a"}`, `throw new Error("\x1b[2Jb")`} {
		out := check(true, put("escape", map[string]string{"entry.yaml": jsYAML, "resolve.js": "function resolve() { " + js + " }"}))
		if strings.ContainsAny(out, "\x1b\x07\r\u009b") || !strings.Contains(out, "\ufffd[2J") {
			t.Errorf("%q", out)
		}
	}

	// --entries: the folder with the images itself, and one that has an ID of DATA, too
	has(check(false, "--entries", pluginDir(data), "js"), "looked in "+pluginDir(data)+" · ")
	has(check(false, "--entries", pluginParent(t, "js"), "js"), "js")
	writePlugin(t, data, "debian-trixie", ownFiles())
	has(check(true, "--entries", pluginParent(t, "debian-trixie"), "debian-trixie"), "already a built-in image")
}

// pluginParent makes a folder with the plugin id in it.
func pluginParent(t *testing.T, id string) string {
	dir := t.TempDir()
	writePlugin(t, dir, id, ownFiles())
	return pluginDir(dir)
}

type watchOutput struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *watchOutput) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *watchOutput) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// next waits for want and forgets what came before it.
func (s *watchOutput) next(t *testing.T, want string) {
	t.Helper()
	for range 500 {
		s.mu.Lock()
		if _, rest, ok := strings.Cut(s.b.String(), want); ok {
			s.b.Reset()
			s.b.WriteString(rest)
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no %q in\n%s", want, s)
}

func TestCheckWatch(t *testing.T) {
	old := watchEvery
	watchEvery = 5 * time.Millisecond
	defer func() { watchEvery = old }()
	data := t.TempDir()
	writePlugin(t, data, "mine", ownFiles())
	for _, c := range []struct{ ids, folders []string }{{}, {ids: []string{"mine"}}, {folders: []string{filepath.Join(pluginDir(data), "mine")}}} {
		ctx, cancel := context.WithCancel(context.Background())
		var out watchOutput
		ended := make(chan error)
		go func() { ended <- watchPlugins(ctx, &out, data, nil, c.ids, c.folders) }()
		out.next(t, "mine  all fine · downloads nothing\n")
		writePlugin(t, data, "mine", map[string]string{"entry.yaml": ownYAML + "colour: red\n"})
		out.next(t, "mine  broken\nerror: entry.yaml:7: field colour not found\n")
		writePlugin(t, data, "mine", map[string]string{"entry.yaml": "name: X\nscript: chain {{.URL}}/a.efi\n"})
		out.next(t, "mine  one warning · downloads nothing\nwarning: entry.yaml:2: script has the file \"a.efi\"")
		out.next(t, "downloads it\n")
		writePlugin(t, data, "mine", map[string]string{".entry.yaml.swp": "vim"})
		time.Sleep(50 * time.Millisecond)
		if s := out.String(); s != "" {
			t.Errorf("checked again for the file of an editor: %s", s)
		}
		writePlugin(t, data, "mine", map[string]string{"entry.yaml": ownYAML})
		out.next(t, "mine  all fine")
		if c.ids == nil && c.folders == nil {
			writePlugin(t, data, "later", ownFiles())
			out.next(t, "later  all fine")
			os.RemoveAll(filepath.Join(pluginDir(data), "later"))
			out.next(t, "later  gone\n")
		}
		cancel()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	}
	if err := watchPlugins(context.Background(), io.Discard, data, nil, []string{"none"}, nil); err == nil {
		t.Error("watches what is not there")
	}
}
