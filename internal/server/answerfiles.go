package server

import (
	"crypto/rand"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/wubbl0rz/pxechamp/internal/ui"
)

// answerFile is an autounattend.xml of the user. Setup gets it as it is.
type answerFile struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Text  string   `json:"text,omitempty"` // never for the web UI
	Disks []string `json:"disks"`          // those that it erases or partitions, as disks.go names them
}

const (
	maxAnswerFile = 256 << 10 // the longest take scripts along
	ownFile       = "file:"   // before the ID, as the image of an installation
	byteOrderMark = string(rune(0xfeff))
)

// answerFile returns the file that is picked as image, nil when that is an edition.
func (d installDefaults) answerFile(image string) *answerFile {
	if id, ok := strings.CutPrefix(image, ownFile); ok {
		if i := slices.IndexFunc(d.AnswerFiles, func(f answerFile) bool { return f.ID == id }); i >= 0 {
			return &d.AnswerFiles[i]
		}
	}
	return nil
}

// read checks the file and finds its disks.
func (f *answerFile) read() error {
	noFile := errors.New("this is no answer file: it has to begin with <unattend>")
	f.Disks = []string{}
	if len(f.Text) > maxAnswerFile {
		return errors.New("the file is larger than " + ui.Bytes(maxAnswerFile))
	}
	if !utf8.ValidString(f.Text) {
		return errors.New("save the file as UTF-8")
	}
	var path []string
	seen := false
	for d := xml.NewDecoder(strings.NewReader(f.Text)); ; {
		t, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return errors.New("this is no complete XML file: " + strings.TrimPrefix(err.Error(), "XML syntax error on "))
		}
		switch t := t.(type) {
		case xml.StartElement:
			path, seen = append(path, t.Name.Local), true
			if path[0] != "unattend" {
				return noFile
			}
		case xml.EndElement:
			path = path[:len(path)-1]
		case xml.CharData:
			if n := strings.TrimSpace(string(t)); n != "" && strings.HasSuffix(strings.Join(path, "/"), "DiskConfiguration/Disk/DiskID") && !slices.Contains(f.Disks, "Disk "+n) {
				f.Disks = append(f.Disks, "Disk "+n)
			}
		}
	}
	if !seen {
		return noFile
	}
	return nil
}

func (app *webApp) handleAddAnswerFile(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name, Text string }
	if !readJSON(w, r, &in) {
		return
	}
	f := answerFile{ID: rand.Text(), Name: strings.TrimSpace(in.Name), Text: strings.TrimPrefix(in.Text, byteOrderMark)}
	app.changeInstallDefaults(w, func(d *installDefaults) (errs fieldErrors, _ error) {
		if f.Name == "" || utf8.RuneCountInString(f.Name) > 60 || plainText(f.Name, 60) != f.Name {
			errs.add("name", errors.New("enter a name of up to 60 characters"))
		}
		if slices.ContainsFunc(d.AnswerFiles, func(o answerFile) bool { return o.Name == f.Name }) {
			errs.add("name", errors.New("there is a file with this name already"))
		}
		errs.add("text", f.read())
		d.AnswerFiles = append(d.AnswerFiles, f)
		return errs, nil
	})
}

func (app *webApp) handleDeleteAnswerFile(w http.ResponseWriter, r *http.Request) {
	app.changeInstallDefaults(w, func(d *installDefaults) (fieldErrors, error) {
		d.AnswerFiles = slices.DeleteFunc(d.AnswerFiles, func(f answerFile) bool { return f.ID == r.PathValue("id") })
		return nil, nil
	})
}
