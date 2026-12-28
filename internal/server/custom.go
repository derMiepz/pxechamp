package server

import (
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// validFile is a name that iPXE takes as one word, and FAT too.
var validFile = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._+-]*$`)

// loadCustom gets the list of files when the shell starts, not with the menu: that may have been on the screen for long.
const loadCustom = "chain --autofree --timeout 10000 ${server}/client/uefi-shell || prompt --timeout 10000 Your files did not load, press any key to go on without them ||\n"

func (app *webApp) handleShellList(w http.ResponseWriter, r *http.Request) {
	io.WriteString(w, "#!ipxe\n"+customFiles(app.about.Data, app.net.Load().base, "uefi-shell"))
}

// customFiles returns the iPXE lines that load the files of DATA/custom/ID/, no folders, links or
// hidden files. One that does not load is named on the screen, and the rest goes on.
func customFiles(data, base, id string) string {
	files, _ := os.ReadDir(filepath.Join(data, "custom", id))
	lines := ""
	for _, f := range files {
		name := f.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if !f.Type().IsRegular() || !validFile.MatchString(name) {
			slog.Warn("custom file left out: want a plain file, its name only of letters, digits and ._+-", "folder", id, "name", name)
			continue
		}
		lines += "initrd --timeout 60000 --name " + name + " " + base + "/custom/" + id + "/" + name +
			" || prompt --timeout 10000 " + name + " did not load, press any key to go on without it ||\n"
	}
	return lines
}

// handleShellFile serves a file of the user for the UEFI Shell, one that customFiles lists.
func (app *webApp) handleShellFile(w http.ResponseWriter, r *http.Request) {
	name, dir := r.PathValue("file"), filepath.Join(app.about.Data, "custom", "uefi-shell")
	if st, err := os.Lstat(filepath.Join(dir, name)); !validFile.MatchString(name) || err != nil || !st.Mode().IsRegular() {
		app.clients.sending(remoteIP(r), "HTTP", name, -1, false)
		http.NotFound(w, r)
		return
	}
	app.sendFile(w, r, os.DirFS(dir), name, "custom/uefi-shell/"+name)
}
