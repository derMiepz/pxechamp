package server

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// theme is a color theme of the user, a CSS file in DATA/custom/themes/.
type theme struct {
	Name    string `json:"name"`    // of the file
	Version int64  `json:"version"` // another one after each change
}

func themeDir(data string) string { return filepath.Join(data, "custom", "themes") }

// themes reads the folder each time, so a new file needs no restart. No links and no hidden files.
func themes(data string) []theme {
	files, _ := os.ReadDir(themeDir(data))
	list := []theme{}
	for _, f := range files {
		name := f.Name()
		if strings.HasPrefix(name, ".") || !strings.EqualFold(filepath.Ext(name), ".css") || !utf8.ValidString(name) || !f.Type().IsRegular() {
			continue
		}
		if st, err := f.Info(); err == nil {
			list = append(list, theme{name, st.ModTime().UnixMilli()})
		}
	}
	return list
}

func (app *webApp) handleTheme(w http.ResponseWriter, r *http.Request) {
	name, data := r.PathValue("name"), app.about.Data
	if !slices.ContainsFunc(themes(data), func(t theme) bool { return t.Name == name }) {
		problem(w, http.StatusNotFound, "no such theme")
		return
	}
	b, err := fs.ReadFile(os.DirFS(themeDir(data)), name)
	if errors.Is(err, fs.ErrNotExist) {
		problem(w, http.StatusNotFound, "no such theme")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(b)
}
