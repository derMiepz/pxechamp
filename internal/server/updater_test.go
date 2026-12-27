package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// slowUpstream offers version 1 of any entry as /ID.tar.gz: it sends the first byte and the
// rest when the test opens the gate of the entry. A gate opened with false gives a broken file.
type slowUpstream struct {
	*httptest.Server
	mu    sync.Mutex
	gates map[string]chan bool
	size  int64 // the Content-Length, 0 = the true one
}

func (s *slowUpstream) gate(id string) chan bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gates[id] == nil {
		s.gates[id] = make(chan bool, 10)
	}
	return s.gates[id]
}

// newSlowApp runs an updater with the entries ids, all from a slowUpstream.
func newSlowApp(t *testing.T, ids ...string) (*updater, *slowUpstream) {
	s := &slowUpstream{gates: map[string]chan bool{}}
	tgz := makeTar(t, bootFiles, "gz")
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		size := int64(len(tgz))
		if s.size > 0 {
			size = s.size
		}
		gate := s.gate(strings.Trim(strings.TrimSuffix(r.URL.Path, ".tar.gz"), "/"))
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		w.Write(tgz[:1])
		w.(http.Flusher).Flush()
		select {
		case ok := <-gate:
			gate <- ok // stays open: this may be a canceled request, and the next one needs it
			if ok {
				w.Write(tgz[1:])
			} else {
				w.Write(make([]byte, len(tgz)-1))
			}
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(s.Close)
	var entries []*Entry
	for _, id := range ids {
		entries = append(entries, &Entry{ID: id, Name: id, Extract: []string{"boot/**"},
			Resolve: `function resolve() { return {version: "1", url: "` + s.URL + "/" + id + `.tar.gz"}; }`})
	}
	u := newTestApp(t, entries...).app.upd
	go u.run()
	t.Cleanup(func() { u.drop(ids...) }) // nothing writes into the folder of the test after it
	for _, id := range ids {
		if err := u.setEnabled(id, true); err != nil {
			t.Fatal(err)
		}
	}
	return u, s
}

// is tells the state of an entry in a word: its phase, queued, installed, failed or "".
func (u *updater) is(id string) string {
	run, p := u.status(id)
	st, _ := loadStates(u.db)
	switch {
	case p != nil:
		return p.Phase
	case run != "":
		return run
	case st[id].Error != "":
		return "failed"
	case installed(u.data, id) != "":
		return "installed"
	}
	return ""
}

// wait waits until the entries are in the states: "a downloading, b queued".
func (u *updater) wait(t *testing.T, want string) {
	t.Helper()
	var got string
	for range 1000 {
		var all []string
		for _, w := range strings.Split(want, ", ") {
			id, _, _ := strings.Cut(w, " ")
			all = append(all, id+" "+u.is(id))
		}
		if got = strings.Join(all, ", "); got == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("got  %s\nwant %s", got, want)
}

// The start of serve updates an image without the shim of entry.yaml, unless that downloads all of it again.
func TestStartNoShim(t *testing.T) {
	for _, extract := range [][]string{nil, {"boot/**"}} {
		e := &Entry{ID: "a", Name: "a", Shim: "shimx64.efi", Extract: extract, Boot: &Boot{Kernel: "linux"}, Resolve: "-"}
		u := newTestApp(t, e).app.upd
		dir := filepath.Join(u.data, "entries/a")
		os.MkdirAll(filepath.Join(dir, "1"), 0o755)
		os.Symlink("1", filepath.Join(dir, "current"))
		if _, err := u.db.Exec("UPDATE entries SET enabled = 1, version = '1' WHERE id = 'a'"); err != nil {
			t.Fatal(err)
		}
		u.enqueueEnabled(true)
		if got := u.is("a"); (got == "queued") != (extract == nil) {
			t.Errorf("extract %q: %q", extract, got)
		}
		os.WriteFile(filepath.Join(dir, "1/shimx64.efi"), nil, 0o644)
		u.queue = nil
		if u.enqueueEnabled(true); u.is("a") == "queued" {
			t.Errorf("extract %q: queued with its shim", extract)
		}
	}
}

// Three run, the fourth waits; a slow one holds up nobody, and one that fails stops nobody.
func TestParallel(t *testing.T) {
	u, s := newSlowApp(t, "a", "b", "c", "d", "e")
	u.wait(t, "a downloading, b downloading, c downloading, d queued, e queued")
	s.gate("b") <- true
	u.wait(t, "a downloading, b installed, c downloading, d downloading, e queued")
	s.gate("c") <- false
	u.wait(t, "a downloading, b installed, c failed, d downloading, e downloading")
	if _, err := lockUpdates(u.data); err == nil {
		t.Error("pxechamp update could run next to the downloads")
	}
	for _, id := range []string{"a", "d", "e"} {
		s.gate(id) <- true
	}
	u.wait(t, "a installed, b installed, c failed, d installed, e installed")
	unlock, err := lockUpdates(u.data)
	if err != nil {
		t.Fatal("still locked after the last update: ", err)
	}
	unlock()
}

// Turning one off neither waits for the others nor stops them, and it can be turned on again.
func TestParallelOff(t *testing.T) {
	u, s := newSlowApp(t, "a", "b", "c", "d")
	u.wait(t, "a downloading, b downloading, c downloading, d queued")
	u.setEnabled("a", false)
	u.wait(t, "a , b downloading, c downloading, d downloading")
	if _, err := os.Stat(filepath.Join(u.data, "tmp", "a")); err == nil {
		t.Error("the download of a is still there")
	}
	u.setEnabled("a", true)
	u.wait(t, "a queued, d downloading")
	s.gate("b") <- true
	u.wait(t, "a downloading, b installed, c downloading, d downloading")
	for range 5 { // while it runs
		u.setEnabled("a", false)
		u.setEnabled("a", true)
	}
	s.gate("a") <- true
	u.wait(t, "a installed, b installed, c downloading, d downloading")
	u.setEnabled("b", false) // no update of it runs
	u.wait(t, "b , c downloading, d downloading")
	if err := u.drop("c"); err != nil {
		t.Fatal(err)
	}
	u.wait(t, "a installed, c , d downloading")
}

func TestUnpackAlone(t *testing.T) {
	unpacking <- struct{}{} // another update unpacks
	u, s := newSlowApp(t, "a", "b", "c")
	for _, id := range []string{"a", "b"} {
		s.gate(id) <- true
	}
	u.wait(t, "a extract-waiting, b extract-waiting, c downloading")
	u.setEnabled("b", false) // does not wait for its turn
	u.wait(t, "a extract-waiting, b , c downloading")
	<-unpacking
	u.wait(t, "a installed, c downloading")

	var n, most atomic.Int32
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			unpackAlone(context.Background(), func(string, int64, int64) {}, func() error {
				if n.Add(1) > 1 {
					most.Store(2)
				}
				time.Sleep(time.Millisecond)
				n.Add(-1)
				return nil
			})
		})
	}
	wg.Wait()
	if most.Load() > 0 {
		t.Error("two unpacked at the same time")
	}
}

// Two downloads that fit one by one but not together: the second fails, and fits later.
func TestParallelSpace(t *testing.T) {
	defer func(p time.Duration) { resumePause = p }(resumePause)
	resumePause = time.Millisecond
	u, s := newSlowApp(t)
	free, _ := diskSpace(u.data)
	s.size = int64(free / 10 * 6)
	get := func(ctx context.Context, id string, need *space) error {
		defer need.release()
		return download(ctx, File{URL: s.URL + "/" + id, Name: id}, filepath.Join(t.TempDir(), id), need, func(string, int64, int64) {})
	}
	ctx, cancel := context.WithCancel(context.Background())
	first, a := make(chan error), &space{}
	go func() { first <- get(ctx, "a", a) }()
	for reserved := false; !reserved; time.Sleep(time.Millisecond) {
		spaceMu.Lock()
		reserved = spaces[a]
		spaceMu.Unlock()
	}
	if err := get(context.Background(), "b", &space{}); err == nil || !strings.Contains(err.Error(), "are free") {
		t.Errorf("no space for b: %v", err)
	}
	cancel()
	<-first
	s.gate("b") <- true
	if err := get(context.Background(), "b", &space{}); err == nil || strings.Contains(err.Error(), "are free") {
		t.Errorf("b alone: %v, want only a short download", err)
	}
}

// A browser that is behind misses progress, never the end of an update.
func TestEventsProgress(t *testing.T) {
	ev := newEvents()
	c, done := ev.subscribe()
	defer done()
	for i := range 1000 {
		ev.send("progress", i)
	}
	ev.send("run", nil)
	ev.send("images", nil)
	var got string
	for len(c) > 0 {
		got += <-c
	}
	for _, kind := range []string{"run", "images"} {
		if !strings.Contains(got, fmt.Sprintf("event: %s\n", kind)) {
			t.Errorf("no %s event", kind)
		}
	}
}
