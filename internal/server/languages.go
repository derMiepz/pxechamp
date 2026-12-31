package server

import (
	"cmp"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"
)

// A Windows can be there in several languages. The first one is the entry itself, each other one an entry of its
// own, windows-11-pro.de-de, with its own files, share, update and error. The menu and the web UI show them as one image.

// languageNames are the names in the menu: short, and no two are the same.
var languageNames = map[string]string{
	"ar-sa": "Arabic", "bg-bg": "Bulgarian", "cs-cz": "Czech", "da-dk": "Danish", "de-de": "German", "el-gr": "Greek", "en-gb": "British English",
	"en-us": "English", "es-es": "Spanish", "es-mx": "Mexican Spanish", "et-ee": "Estonian", "fi-fi": "Finnish", "fr-ca": "Canadian French",
	"fr-fr": "French", "he-il": "Hebrew", "hr-hr": "Croatian", "hu-hu": "Hungarian", "it-it": "Italian", "ja-jp": "Japanese", "ko-kr": "Korean",
	"lt-lt": "Lithuanian", "lv-lv": "Latvian", "nb-no": "Norwegian", "nl-nl": "Dutch", "pl-pl": "Polish", "pt-br": "Brazilian Portuguese",
	"pt-pt": "Portuguese", "ro-ro": "Romanian", "ru-ru": "Russian", "sk-sk": "Slovak", "sl-si": "Slovenian", "sr-latn-rs": "Serbian",
	"sv-se": "Swedish", "th-th": "Thai", "tr-tr": "Turkish", "uk-ua": "Ukrainian", "zh-cn": "Simplified Chinese", "zh-tw": "Traditional Chinese",
}

// base is the ID of the image that e is a language of, mostly its own.
func (e *Entry) base() string {
	id, _, _ := strings.Cut(e.ID, ".")
	return id
}

// in returns the Windows e in one more language.
func (e *Entry) in(language string) *Entry {
	o := *e
	o.ID, o.language = e.ID+"."+language, language
	return &o
}

// withLanguages returns entries and the languages that were added to them, in that order.
func withLanguages(db *sql.DB, entries []*Entry) ([]*Entry, error) {
	rows, err := db.Query(`SELECT id FROM entries WHERE enabled AND id LIKE '%.%' ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries = slices.Clone(entries)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		base, language, _ := strings.Cut(id, ".")
		if i := slices.IndexFunc(entries, func(e *Entry) bool { return e.ID == base && e.Languages != nil }); i >= 0 {
			entries = append(entries, entries[i].in(language))
		}
	}
	return entries, rows.Err()
}

// spoken returns the languages of the image of e that are on, of any other image e itself when it is. states nil: all are.
func spoken(entries []*Entry, states map[string]entryState, e *Entry) (on []*Entry) {
	for _, o := range entries {
		if o.base() == e.base() && (states == nil || states[o.ID].Enabled) {
			on = append(on, o)
		}
	}
	return on
}

// startable returns those of spoken that are downloaded.
func startable(entries []*Entry, states map[string]entryState, e *Entry, data string) []*Entry {
	return slices.DeleteFunc(spoken(entries, states, e), func(o *Entry) bool { return o.missing(data) })
}

// allChoices returns the choices of an image in all these languages, with their whole IDs. With several each has its
// language in front: "German (Setup)".
func allChoices(langs []*Entry, states map[string]entryState, data string) (list []choice, def int) {
	for i, e := range langs {
		own, d := e.choices(data)
		if i == 0 {
			def = d
		}
		for _, c := range own {
			c.id, c.of = e.ID+"/"+c.id, e
			if len(langs) > 1 {
				c.name = languageNames[states[e.ID].language(e)] + " (" + c.name + ")"
			}
			list = append(list, c)
		}
	}
	return list, def
}

// fullName is the name of e, with its language when the image is on in others, too.
func (u *updater) fullName(e *Entry) string {
	states, err := loadStates(u.db)
	if err != nil || !slices.ContainsFunc(spoken(u.list(), states, e), func(o *Entry) bool { return o.ID != e.ID }) {
		return e.Name
	}
	return e.Name + " " + languageNames[states[e.ID].language(e)]
}

// speak adds a language to the Windows e, or picks the one that it is added in while it is off.
func (u *updater) speak(e *Entry, language string) error {
	states, err := loadStates(u.db)
	if err != nil {
		return err
	}
	on := spoken(u.list(), states, e)
	if slices.ContainsFunc(on, func(o *Entry) bool { return states[o.ID].language(o) == language }) {
		return nil
	}
	if !states[e.ID].Enabled && (len(on) == 0 || installed(u.data, e.ID) == "") { // else its old files still go
		if _, err := u.db.Exec(`UPDATE entries SET picked = ? WHERE id = ?`, language, e.ID); err != nil || len(on) == 0 {
			return err
		}
		return u.setEnabled(e.ID, true)
	}
	o := e.in(language)
	if err := u.add(o); err != nil {
		return err
	}
	return u.setEnabled(o.ID, true)
}

// turn turns an image on or off, a Windows in all its languages.
func (u *updater) turn(e *Entry, on bool) error {
	states, err := loadStates(u.db)
	if err != nil {
		return err
	}
	langs := spoken(u.list(), states, e)
	if e.Languages != nil && on && len(langs) > 0 {
		return nil
	}
	for _, o := range langs {
		if o != e && !on {
			err = errors.Join(err, u.setEnabled(o.ID, false))
		}
	}
	return errors.Join(err, u.setEnabled(e.ID, on))
}

// languageJSON is a language of a Windows that is on, as the web UI sees it.
type languageJSON struct {
	ID       string         `json:"id"`
	Language string         `json:"language"`
	Name     string         `json:"name"`
	Version  string         `json:"version"`
	Size     int64          `json:"size"`
	Status   string         `json:"status"`
	Error    string         `json:"error"`
	Progress *progressEvent `json:"progress"`
}

// forget deletes a language of the Windows e, not the last one.
func (u *updater) forget(e *Entry, language string) error {
	states, err := loadStates(u.db)
	if err != nil {
		return err
	}
	on := spoken(u.list(), states, e)
	i := slices.IndexFunc(on, func(o *Entry) bool { return states[o.ID].language(o) == language })
	switch {
	case i < 0:
		return nil
	case len(on) == 1:
		return refused{errors.New(e.Name + " is in no other language: delete the image")}
	}
	return u.setEnabled(on[i].ID, false)
}

// addLanguages puts the languages of a Windows that are on into j, and what all of them together are: their size, and the
// status of the one that has most to say.
func (app *webApp) addLanguages(j *entryJSON, on []*Entry, states map[string]entryState) {
	if len(on) == 0 {
		return
	}
	j.entryState, j.InstalledAt, j.CheckedAt, j.Language = entryState{Enabled: true}, nil, nil, states[on[0].ID].language(on[0])
	most := func(a, b *time.Time) *time.Time {
		if a == nil || b != nil && b.After(*a) {
			return b
		}
		return a
	}
	news := []string{"updating", "queued", "failed", "pending", "ok"}
	for _, o := range on {
		st := states[o.ID]
		l := languageJSON{ID: o.ID, Language: st.language(o), Name: languageNames[st.language(o)], Version: st.Version, Size: st.Size, Error: st.Error}
		l.Status, l.Progress = app.imageStatus(o, st, st)
		j.Added = append(j.Added, l)
		j.Version, j.Size = cmp.Or(j.Version, l.Version), j.Size+l.Size
		j.InstalledAt, j.CheckedAt = most(j.InstalledAt, unixTime(st.InstalledAt)), most(j.CheckedAt, unixTime(st.CheckedAt))
		if j.Status == "" || slices.Index(news, l.Status) < slices.Index(news, j.Status) {
			j.Status, j.Progress, j.Files, j.Error = l.Status, l.Progress, l.ID, l.Error
			if l.Error != "" && len(on) > 1 {
				j.Error = l.Name + ": " + l.Error
			}
		}
	}
}
