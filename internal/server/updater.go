package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// maxUpdates is how many updates of serve run at the same time, so that a slow server does not
// hold up every other entry.
const maxUpdates = 3

// updater runs the updates of serve, up to maxUpdates at a time: queued by the web UI, by turning
// an entry on and by the daily schedule. It owns the list of entries (dev builds add fake ones).
type updater struct {
	db   *sql.DB
	data string
	ev   *events

	mu      sync.Mutex
	entries []*Entry
	queue   []string        // entry ids waiting
	running map[string]*job // by entry id
	wake    chan struct{}   // the queue got work, or a job ended
	resched chan struct{}   // the update time changed

	lockMu sync.Mutex // guards the lock on the data directory, which all updates share
	users  int
	unlock func()

	gone func(*Entry) // an entry has left the menu, nil: nobody wants to know
}

// job is an update of an entry or the removal of its files: one per entry at a time.
type job struct {
	ctx    context.Context // canceled: the entry was turned off
	cancel context.CancelFunc
	prog   *progressEvent
	remove bool // remove the files at the end
	done   chan struct{}
}

func newJob(id string) *job {
	ctx, cancel := context.WithCancel(context.Background())
	return &job{ctx: ctx, cancel: cancel, prog: &progressEvent{ID: id, Phase: "waiting"}, done: make(chan struct{})}
}

type progressEvent struct {
	ID    string `json:"id"`
	Phase string `json:"phase"` // waiting, resolving, downloading, extract-waiting, extracting
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
	File  string `json:"file,omitempty"` // of an entry with systems: the one that this is about
}

func newUpdater(db *sql.DB, data string, entries []*Entry) (*updater, error) {
	if err := syncEntries(db, data, entries); err != nil {
		return nil, err
	}
	return &updater{db: db, data: data, ev: newEvents(), entries: entries, running: map[string]*job{},
		wake: make(chan struct{}, 1), resched: make(chan struct{}, 1)}, nil
}

func (u *updater) list() []*Entry {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.entries)
}

func (u *updater) entry(id string) *Entry {
	u.mu.Lock()
	defer u.mu.Unlock()
	if i := slices.IndexFunc(u.entries, func(e *Entry) bool { return e.ID == id }); i >= 0 {
		return u.entries[i]
	}
	return nil
}

// add puts entries into the list (dev builds: fake entries), replacing ones with the same id.
func (u *updater) add(entries ...*Entry) error {
	u.mu.Lock()
	for _, e := range entries {
		u.entries = slices.DeleteFunc(u.entries, func(o *Entry) bool { return o.ID == e.ID })
		u.entries = append(u.entries, e)
	}
	u.mu.Unlock()
	return syncEntries(u.db, u.data, entries)
}

// take takes an entry out of the list. Its row stays.
func (u *updater) take(id string) {
	e := u.entry(id)
	u.mu.Lock()
	u.entries = slices.DeleteFunc(u.entries, func(e *Entry) bool { return e.ID == id })
	u.mu.Unlock()
	u.left(e)
	u.ev.send("images", nil)
}

// left tells that e is not in the menu any more, whichever way it went. The caller does not hold mu.
func (u *updater) left(e *Entry) {
	if e != nil && u.gone != nil {
		u.gone(e)
	}
}

// drop turns entries off, deletes their files and rows and takes them out of the list.
func (u *updater) drop(ids ...string) error {
	for _, id := range ids {
		u.setEnabled(id, false)
	}
	u.mu.Lock()
	u.entries = slices.DeleteFunc(u.entries, func(e *Entry) bool { return slices.Contains(ids, e.ID) })
	u.mu.Unlock()
	for _, id := range ids {
		u.mu.Lock()
		j := u.running[id]
		u.mu.Unlock()
		if j != nil {
			<-j.done
		}
		removeFiles(u.data, id)
		if _, err := u.db.Exec(`DELETE FROM entries WHERE id = ?`, id); err != nil {
			return err
		}
	}
	u.ev.send("images", nil)
	return nil
}

// enqueue adds the downloads of entries to the queue, unless they wait or run already or nobody
// needs them.
func (u *updater) enqueue(ids ...string) {
	states, _ := loadStates(u.db)
	u.mu.Lock()
	for _, id := range ids {
		i := slices.IndexFunc(u.entries, func(e *Entry) bool { return e.ID == id })
		if i < 0 || !u.entries[i].downloads() {
			continue
		}
		id = u.entries[i].files()
		if j := u.running[id]; j != nil && j.ctx.Err() == nil || slices.Contains(u.queue, id) || userOf(u.entries, states, id) == nil {
			continue
		}
		u.queue = append(u.queue, id)
	}
	u.mu.Unlock()
	u.wakeUp()
	u.ev.send("images", nil)
}

// pick changes which systems of an entry are downloaded. When it is on, an update follows, also
// after one that runs already: that has the old ones. The file of one that is taken away goes at
// once, and its download stops. With none all files go.
func (u *updater) pick(e *Entry, change func(picked []string) []string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	states, err := loadStates(u.db)
	if err != nil {
		return err
	}
	st := states[e.ID]
	before := e.picked(st.Picked)
	st.Picked = strings.Join(change(strings.Fields(st.Picked)), " ")
	if _, err := u.db.Exec(`UPDATE entries SET picked = ? WHERE id = ?`, st.Picked, e.ID); err != nil {
		return err
	}
	states[e.ID] = st
	if userOf(u.entries, states, e.ID) == nil {
		u.dropFiles(e.ID)
	} else {
		after, j := e.picked(st.Picked), u.running[e.ID]
		for _, o := range before {
			if slices.Contains(after, o) {
				continue
			}
			os.Remove(filepath.Join(u.data, "entries", e.ID, "current", o.File))
			if j != nil && j.prog.File == o.File {
				j.cancel()
			}
		}
		if !slices.Contains(u.queue, e.ID) {
			u.queue = append(u.queue, e.ID)
		}
	}
	u.wakeUp()
	u.ev.send("images", nil)
	return nil
}

// speak changes the language of a Windows. When it is on, it is downloaded again, also in place of a download
// that runs already; the old one stays until then.
func (u *updater) speak(e *Entry, language string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if _, err := u.db.Exec(`UPDATE entries SET picked = ? WHERE id = ?`, language, e.ID); err != nil {
		return err
	}
	if j := u.running[e.ID]; j != nil {
		j.cancel()
	}
	if states, err := loadStates(u.db); err != nil {
		return err
	} else if states[e.ID].Enabled && !slices.Contains(u.queue, e.ID) {
		u.queue = append(u.queue, e.ID)
	}
	u.wakeUp()
	u.ev.send("images", nil)
	return nil
}

// enqueueNoShim queues the images from before `shim` in entry.yaml: they are downloaded again.
func (u *updater) enqueueNoShim() {
	states, _ := loadStates(u.db)
	var ids []string
	for _, e := range u.list() {
		if states[e.ID].Enabled && e.Shim != "" && installed(u.data, e.files()) != "" && !e.signed(u.data) {
			ids = append(ids, e.ID)
		}
	}
	u.enqueue(ids...)
}

func (u *updater) wakeUp() {
	select {
	case u.wake <- struct{}{}:
	default:
	}
}

// enqueueEnabled queues every download that is needed; missing: only those not installed, or not
// whole. Where nothing is extracted, that loads only the files that are new.
func (u *updater) enqueueEnabled(missing bool) {
	states, err := loadStates(u.db)
	if err != nil {
		slog.Error("update", "err", err)
		return
	}
	var ids []string
	entries := u.list()
	for _, e := range entries {
		lacks := e.missing(u.data) || e.Windows && len(missingDrivers(u.data)) > 0 || len(e.Extract) == 0 && !e.whole(u.data)
		if userOf(entries, states, e.ID) != nil && (!missing || lacks) {
			ids = append(ids, e.ID)
		}
	}
	u.enqueue(ids...)
	u.isoDrivers(missing)
}

// isoDrivers downloads the Windows drivers for ISOs of the user, which have no update that does it.
func (u *updater) isoDrivers(missing bool) {
	if missing && len(missingDrivers(u.data)) == 0 || !slices.ContainsFunc(u.list(), func(e *Entry) bool { return e.Windows && e.iso != nil }) {
		return
	}
	go func() {
		updateDrivers(context.Background(), u.data, func(s string) { slog.Info("windows drivers", "says", s) })
		u.ev.send("images", nil)
	}()
}

// setEnabled turns an entry on (and queues its first download) or off (out of the menu at
// once; when no other entry needs its files, a running update is stopped and they are deleted).
func (u *updater) setEnabled(id string, on bool) error {
	if err := setEnabled(u.db, id, on); err != nil {
		return err
	}
	if e := u.entry(id); e != nil && e.system != nil {
		if !on {
			u.left(e)
		}
		return u.pick(u.entry(e.Uses), func(picked []string) []string {
			picked = slices.DeleteFunc(picked, func(s string) bool { return s == e.system.id() })
			if on {
				picked = append(picked, e.system.id())
			}
			return picked
		})
	}
	if on {
		u.enqueue(id)
		return nil
	}
	defer u.ev.send("images", nil)
	u.left(u.entry(id))
	u.mu.Lock()
	defer u.mu.Unlock()
	if i := slices.IndexFunc(u.entries, func(e *Entry) bool { return e.ID == id }); i >= 0 {
		id = u.entries[i].files()
	}
	states, err := loadStates(u.db)
	if err != nil || userOf(u.entries, states, id) != nil {
		return err
	}
	u.dropFiles(id)
	return nil
}

// dropFiles stops the update of id and deletes its files. The caller holds mu.
func (u *updater) dropFiles(id string) {
	u.queue = slices.DeleteFunc(u.queue, func(q string) bool { return q == id })
	j := u.running[id]
	if j == nil {
		j = newJob(id)
		u.running[id] = j
		go u.finish(id, j)
	}
	j.cancel() // turned on again, it queues anew
	j.remove = true
}

// finish ends a job: it removes the files that nobody needs any more and makes room for the
// next update.
func (u *updater) finish(id string, j *job) {
	u.mu.Lock()
	for j.remove { // set again when the entry is turned off during the removal
		j.remove = false
		u.mu.Unlock()
		if st, err := loadStates(u.db); err == nil && userOf(u.list(), st, id) == nil { // not on again meanwhile
			removeFiles(u.data, id)
			u.db.Exec(`UPDATE entries SET version = NULL, size = NULL, installed_at = NULL, error = NULL WHERE id = ?`, id)
		}
		u.mu.Lock()
	}
	delete(u.running, id)
	u.mu.Unlock()
	j.cancel()
	close(j.done)
	u.wakeUp()
	u.ev.send("images", nil)
}

// removeFiles deletes the files of an entry, current first: cut off by a crash, what is left
// does not count as installed.
func removeFiles(data, id string) {
	dir := filepath.Join(data, "entries", id)
	os.Remove(filepath.Join(dir, "current"))
	os.RemoveAll(dir)
}

// status of the updater for the state of an entry: "updating", "queued" or "".
func (u *updater) status(id string) (string, *progressEvent) {
	u.mu.Lock()
	defer u.mu.Unlock()
	j := u.running[id]
	switch {
	case j != nil && j.ctx.Err() == nil:
		return "updating", j.prog
	case slices.Contains(u.queue, id):
		return "queued", nil
	}
	return "", nil
}

// run works through the queue until the process ends.
func (u *updater) run() {
	for range u.wake {
		u.mu.Lock()
		for i := 0; i < len(u.queue) && len(u.running) < maxUpdates; {
			id := u.queue[i]
			if u.running[id] != nil { // turned off and on again: the old job ends first
				i++
				continue
			}
			u.queue = slices.Delete(u.queue, i, i+1)
			if e := slices.IndexFunc(u.entries, func(e *Entry) bool { return e.ID == id }); e >= 0 {
				j := newJob(id)
				u.running[id] = j
				go func(e *Entry) {
					u.update(j, e)
					u.finish(id, j)
				}(u.entries[e])
			}
		}
		u.mu.Unlock()
	}
}

// lock takes the lock on the data directory for an update, or joins the updates that have it.
func (u *updater) lock() error {
	u.lockMu.Lock()
	defer u.lockMu.Unlock()
	if u.users == 0 {
		unlock, err := lockUpdates(u.data)
		if err != nil {
			return err
		}
		u.unlock = unlock
	}
	u.users++
	return nil
}

func (u *updater) release() {
	u.lockMu.Lock()
	defer u.lockMu.Unlock()
	if u.users--; u.users == 0 {
		u.unlock()
	}
}

func (u *updater) update(j *job, e *Entry) {
	u.ev.send("images", nil)
	for err := u.lock(); err != nil; err = u.lock() { // pxechamp update runs: wait for it
		slog.Info("update", "image", e.ID, "waiting", err)
		select {
		case <-j.ctx.Done():
			return
		case <-time.After(10 * time.Second):
		}
	}
	defer u.release()
	res, err := runUpdate(j.ctx, u.db, u.data, e, func(phase string, done, total int64) {
		phase, file, _ := strings.Cut(phase, " ")
		p := &progressEvent{e.ID, phase, done, total, file}
		u.mu.Lock()
		j.prog = p
		u.mu.Unlock()
		if j.ctx.Err() == nil {
			u.ev.send("progress", p)
		}
	})
	for _, l := range res.Log {
		slog.Info("update", "image", e.ID, "log", l)
	}
	result, name := outcome(res, err), e.Name
	if states, err := loadStates(u.db); err == nil {
		if user := userOf(u.list(), states, e.ID); user != nil {
			name = user.Name
		}
	}
	ev := map[string]string{"id": e.ID, "name": name, "result": result, "old": res.Old, "new": res.New}
	if err != nil {
		ev["error"] = err.Error()
		slog.Error("update", "image", e.ID, "version", res.Old, "err", err)
	} else {
		slog.Info("update", "image", e.ID, "result", result, "old", res.Old, "new", res.New)
	}
	u.ev.send("run", ev)
}

// schedule calls daily each day at the update time (settings).
func (u *updater) schedule(at func() string, daily func()) {
	for {
		h, m := 4, 0
		fmt.Sscanf(at(), "%d:%d", &h, &m)
		now := time.Now()
		next := time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, now.Location())
		if !next.After(now) {
			next = next.AddDate(0, 0, 1)
		}
		select {
		case <-time.After(time.Until(next)):
			daily()
		case <-u.resched:
		}
	}
}

func (u *updater) reschedule() {
	select {
	case u.resched <- struct{}{}:
	default:
	}
}

// runUpdate updates e and stores the result in the database.
func runUpdate(ctx context.Context, db *sql.DB, data string, e *Entry, prog progress) (Result, error) {
	states, err := loadStates(db)
	if err != nil {
		return Result{}, err
	}
	picked := *e
	picked.Options, picked.language = e.picked(states[e.ID].Picked), states[e.ID].language(e)
	res, uerr := updateEntry(ctx, data, &picked, prog)
	if uerr != nil && ctx.Err() != nil { // resolve.js hides the reason in an error of its own
		uerr = errors.New("stopped: the image was deleted")
	}
	if err := saveResult(db, e.ID, res, uerr); err != nil {
		slog.Error("update", "image", e.ID, "err", err)
	}
	return res, uerr
}

// outcome is the result of an update in a word: failed, current, installed, updated.
func outcome(res Result, err error) string {
	switch {
	case err != nil:
		return "failed"
	case res.New == res.Old:
		return "current"
	case res.Old == "":
		return "installed"
	}
	return "updated"
}

// events fans server-sent events out to the browsers that listen (GET /api/v1/events).
type events struct {
	mu   sync.Mutex
	subs map[chan string]bool
}

func newEvents() *events { return &events{subs: map[chan string]bool{}} }

// send sends an event to every listener; a listener that is behind misses it. Progress takes
// only half of the room, so that it never pushes out another event.
func (ev *events) send(kind string, v any) {
	b, _ := json.Marshal(v)
	msg := "event: " + kind + "\ndata: " + string(b) + "\n\n"
	ev.mu.Lock()
	defer ev.mu.Unlock()
	for c := range ev.subs {
		if kind == "progress" && len(c) >= cap(c)/2 {
			continue
		}
		select {
		case c <- msg:
		default:
		}
	}
}

func (ev *events) subscribe() (chan string, func()) {
	c := make(chan string, 64)
	ev.mu.Lock()
	ev.subs[c] = true
	ev.mu.Unlock()
	return c, func() {
		ev.mu.Lock()
		delete(ev.subs, c)
		ev.mu.Unlock()
	}
}

var hhmm = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
