package server

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// schema is created on start. No migrations during development: change the tables here.
const schema = `
CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS entries (
	id TEXT PRIMARY KEY, enabled INT NOT NULL, version TEXT, size INT,
	installed_at INT, checked_at INT, error TEXT, args TEXT, picked TEXT, name TEXT
);
CREATE TABLE IF NOT EXISTS isos (
	file TEXT PRIMARY KEY, size INT NOT NULL, mtime INT NOT NULL, build TEXT NOT NULL, info TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS sessions (
	token_hash TEXT PRIMARY KEY, created_at INT NOT NULL, seen_at INT NOT NULL
);
CREATE TABLE IF NOT EXISTS tokens (
	id INTEGER PRIMARY KEY, token_hash TEXT NOT NULL UNIQUE, name TEXT NOT NULL, kind TEXT NOT NULL,
	created_at INT NOT NULL, expires_at INT NOT NULL, used_at INT NOT NULL
);
CREATE TABLE IF NOT EXISTS clients (
	mac TEXT PRIMARY KEY, hostname TEXT NOT NULL, ip TEXT NOT NULL, arch TEXT NOT NULL,
	model TEXT NOT NULL DEFAULT '', serial TEXT NOT NULL DEFAULT '',
	last_seen INT NOT NULL, next TEXT NOT NULL,
	last_entry TEXT NOT NULL, last_at INT NOT NULL, last_result TEXT NOT NULL, last_reason TEXT NOT NULL DEFAULT '',
	hwtest TEXT NOT NULL DEFAULT '', pass TEXT NOT NULL DEFAULT '', profile TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS logs (
	mac TEXT NOT NULL, at INT NOT NULL, started INT NOT NULL,
	label TEXT NOT NULL, result TEXT NOT NULL, reason TEXT NOT NULL, lines BLOB NOT NULL, PRIMARY KEY (mac, at)
);`

// dropBoots brings databases with names and a boot log of the clients to the schema above.
const dropBoots = `
ALTER TABLE clients DROP COLUMN name;
ALTER TABLE clients DROP COLUMN first_seen;
ALTER TABLE clients DROP COLUMN next_at;
ALTER TABLE clients ADD COLUMN last_reason TEXT NOT NULL DEFAULT '';
DROP TABLE boots;`

func openDB(path string) (*sql.DB, error) {
	// it holds the password hash: only for its owner (sqlite gives -wal and -shm the same mode)
	if f, err := os.OpenFile(path, os.O_CREATE, 0o600); err == nil {
		f.Chmod(0o600)
		f.Close()
	}
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // sqlite: one writer, keeps it simple
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	db.Exec(`ALTER TABLE entries ADD COLUMN args TEXT`) // databases from before args; fails when it is there
	db.Exec(`ALTER TABLE entries ADD COLUMN picked TEXT`)
	db.Exec(`ALTER TABLE entries ADD COLUMN name TEXT`)
	db.Exec(`ALTER TABLE clients ADD COLUMN model TEXT NOT NULL DEFAULT ''`)
	db.Exec(`ALTER TABLE clients ADD COLUMN serial TEXT NOT NULL DEFAULT ''`)
	db.Exec(`ALTER TABLE clients ADD COLUMN pass TEXT NOT NULL DEFAULT ''`)
	db.Exec(`ALTER TABLE clients ADD COLUMN hwtest TEXT NOT NULL DEFAULT ''`)
	db.Exec(`UPDATE clients SET next = 'quick-install' WHERE next LIKE 'quick-install/%'`) // it had its systems in the menu
	db.Exec(`UPDATE clients SET next = 'hwinfo' WHERE next = 'hwtest/info-only'`)          // as in handleClient
	db.Exec(`UPDATE entries SET args = NULL WHERE id = 'quick-install'`)                   // it has no field for them any more
	db.Exec(`ALTER TABLE clients DROP COLUMN watch`)                                       // the screen of Linux was a wish for one start, too; fails when it is gone
	db.Exec(`DROP TABLE runs`)                                                             // databases with an update log; fails when it is gone
	if err := cleanUp(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	db.Exec(`ALTER TABLE clients ADD COLUMN profile TEXT NOT NULL DEFAULT ''`)
	return db, nil
}

func cleanUp(db *sql.DB) error {
	var old bool
	if err := db.QueryRow(`SELECT COUNT(*) > 0 FROM sqlite_master WHERE name = 'boots'`).Scan(&old); err != nil || !old {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(dropBoots); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	_, err = db.Exec(`VACUUM`) // the file shrinks
	return err
}

// getSetting reads a value of the settings table, "" = not set.
func getSetting(db *sql.DB, key string) (string, error) {
	var v string
	err := db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func setSetting(db *sql.DB, key, value string) error {
	_, err := db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// entryState is the row of an entry in the entries table. Times are unix seconds, 0 = never.
type entryState struct {
	Enabled     bool   `json:"enabled"`
	Version     string `json:"version"`
	Size        int64  `json:"size"`
	InstalledAt int64  `json:"-"`
	CheckedAt   int64  `json:"-"`
	Error       string `json:"error"`
	Args        string `json:"args"` // extra kernel arguments
	Picked      string `json:"-"`    // IDs of the systems to download, see Entry.picked; of a Windows its language
	Name        string `json:"-"`    // of an ISO, when somebody gave it another one
}

// language is that of the files of e, "" = it has none to pick.
func (st entryState) language(e *Entry) string {
	if len(e.Languages) == 0 {
		return ""
	}
	return cmp.Or(st.Picked, "en-us")
}

// accepted tells whether somebody has accepted the licence terms of e, if it has any.
func accepted(db *sql.DB, e *Entry) bool {
	return !e.Terms || slices.Contains(strings.Fields(settingOr(db, "terms", "")), e.ID)
}

func accept(db *sql.DB, e *Entry) error {
	if accepted(db, e) {
		return nil
	}
	_, err := db.Exec(`INSERT INTO settings (key, value) VALUES ('terms', ?)
		ON CONFLICT(key) DO UPDATE SET value = value || ' ' || excluded.value`, e.ID) // in one step: two at once lose none
	return err
}

// syncEntries adds rows for new entries and makes the versions match the files on disk
// (an update by an older build, files deleted by hand). A new entry is on when it is
// always on or has files already. An ISO that somebody put there is on as long as it is there.
func syncEntries(db *sql.DB, data string, entries []*Entry) error {
	states, err := loadStates(db)
	if err != nil {
		return err
	}
	for _, e := range entries {
		v := installed(data, e.ID)
		st, ok := states[e.ID]
		if !ok {
			if _, err := db.Exec(`INSERT INTO entries (id, enabled) VALUES (?, ?)`, e.ID, e.Always || v != "" || e.iso != nil); err != nil {
				return err
			}
		} else if (e.Always || e.iso != nil) && !st.Enabled { // removed when that was possible: it downloads nothing by itself now
			if _, err := db.Exec(`UPDATE entries SET enabled = 1, picked = '' WHERE id = ?`, e.ID); err != nil {
				return err
			}
		}
		if e.systems() && v != "" { // never picked, but there: from before the first one had to be picked
			var ids []string
			for _, o := range e.Options {
				if _, err := os.Stat(filepath.Join(data, "entries", e.ID, v, o.File)); o.File != "" && err == nil {
					ids = append(ids, o.id())
				}
			}
			if _, err := db.Exec(`UPDATE entries SET picked = ? WHERE id = ? AND picked IS NULL`, strings.Join(ids, " "), e.ID); err != nil {
				return err
			}
		}
		if st.Version != v {
			size, _ := dirSize(filepath.Join(data, "entries", e.ID, v))
			if v == "" {
				size = 0
			}
			if _, err := db.Exec(`UPDATE entries SET version = NULLIF(?, ''), size = ?, installed_at = ? WHERE id = ?`,
				v, size, modTime(filepath.Join(data, "entries", e.ID, "current")), e.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func modTime(path string) int64 {
	if st, err := os.Lstat(path); err == nil {
		return st.ModTime().Unix()
	}
	return 0
}

func loadStates(db *sql.DB) (map[string]entryState, error) {
	rows, err := db.Query(`SELECT id, enabled, COALESCE(version, ''), COALESCE(size, 0), COALESCE(installed_at, 0),
		COALESCE(checked_at, 0), COALESCE(error, ''), COALESCE(args, ''), COALESCE(picked, ''), COALESCE(name, '') FROM entries`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	states := map[string]entryState{}
	for rows.Next() {
		var id string
		var s entryState
		if err := rows.Scan(&id, &s.Enabled, &s.Version, &s.Size, &s.InstalledAt, &s.CheckedAt, &s.Error, &s.Args, &s.Picked, &s.Name); err != nil {
			return nil, err
		}
		states[id] = s
	}
	return states, rows.Err()
}

func setEnabled(db *sql.DB, id string, on bool) error {
	_, err := db.Exec(`UPDATE entries SET enabled = ? WHERE id = ?`, on, id)
	return err
}

// saveResult stores the outcome of an update of id. An error keeps the installed version.
func saveResult(db *sql.DB, id string, res Result, err error) error {
	now := time.Now().Unix()
	if err != nil {
		_, e := db.Exec(`UPDATE entries SET checked_at = ?, error = ? WHERE id = ?`, now, err.Error(), id)
		return e
	}
	if res.New != res.Old {
		_, e := db.Exec(`UPDATE entries SET checked_at = ?, version = NULLIF(?, ''), size = ?, installed_at = ?, error = NULL WHERE id = ?`,
			now, res.New, res.Size, now, id)
		return e
	}
	_, e := db.Exec(`UPDATE entries SET checked_at = ?, error = NULL WHERE id = ?`, now, id)
	return e
}
