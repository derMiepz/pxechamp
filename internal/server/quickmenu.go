package server

import (
	"slices"
	"strings"
)

// Quick install installs Linux and each of our Windows that is on. With such a Windows it has a submenu:
// quick-install/linux, and quick-install/ID with the ID of the Windows.
const (
	quickInstall = "quick-install"
	quickLinux   = quickInstall + "/linux"
)

// quickWindows returns the Windows that Quick install offers, in the order of the menu. An ISO or a plugin of the user is none.
func quickWindows(entries []*Entry, states map[string]entryState, data string) []*Entry {
	return slices.DeleteFunc(menuOrder(entries), func(e *Entry) bool {
		return !e.Windows || e.iso != nil || e.plugin || !states[e.ID].Enabled || installed(data, e.ID) == ""
	})
}

func (app *webApp) quickWindows() []*Entry {
	states, _ := loadStates(app.db)
	return quickWindows(app.upd.list(), states, app.about.Data)
}

// quickWindow returns the Windows of an id quick-install/ID, nil for any other.
func (app *webApp) quickWindow(id string) *Entry {
	id, ok := strings.CutPrefix(id, quickInstall+"/")
	if i := slices.IndexFunc(app.quickWindows(), func(e *Entry) bool { return e.ID == id }); ok && i >= 0 {
		return app.quickWindows()[i]
	}
	return nil
}

// startID is where the menu starts id without a question: the Linux of Quick install is behind the submenu, if there is one.
func (app *webApp) startID(id string) string {
	switch menu := len(app.quickWindows()) > 0; {
	case id == quickInstall && menu:
		return quickLinux
	case id == quickLinux && !menu:
		return quickInstall
	}
	return id
}

// quickTarget is target for what is below Quick install.
func (app *webApp) quickTarget(id, arch string) (t target, ok bool) {
	if e := app.quickWindow(id); e != nil {
		t, ok = app.target(e.ID, arch)
		t.name, t.variant = app.upd.entry(quickInstall).Name, e.Name
		for i, f := range t.files {
			t.files[i] = quickFile(f)
		}
	} else {
		t, ok = app.target(quickInstall, arch)
		if t.variant = "Linux"; id != quickLinux {
			t.variant, t.problem, ok = strings.TrimPrefix(id, quickInstall+"/"), "is no longer in the menu", false
		}
	}
	t.label = t.image()
	return t, ok
}

// quickFile: Quick install starts a Windows with two other files of ours, see windowsFS. They have the same names in a
// folder: with UEFI wimboot takes the name of a file from its URL.
func quickFile(s string) string {
	return strings.NewReplacer("/winpeshl.ini", "/quick/winpeshl.ini", "/pxechamp.cmd", "/quick/pxechamp.cmd").Replace(s)
}

// quickSections returns the lines of the submenu of Quick install, and the sections that they start. linux: the script of
// its small Linux, "" = no system is there.
func quickSections(linux string, wins []*Entry, base string, line func(e *Entry, what string) string) (picks, sections []string) {
	if linux != "" {
		picks, sections = append(picks, "item "+quickLinux+" Linux"), append(sections, ":"+quickLinux+"\n"+linux)
	}
	for _, e := range wins {
		id := quickInstall + "/" + e.ID
		lines, _ := e.ipxe(base+"/files/"+e.ID, "")
		picks, sections = append(picks, line(e, id+" "+e.Name)), append(sections, ":"+id+"\n"+quickFile(lines))
	}
	return picks, sections
}
