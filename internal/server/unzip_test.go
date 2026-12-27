package server

import (
	"archive/zip"
	"bytes"
	"io"
	"io/fs"
	"strings"
	"testing"
)

// zipped makes a ZIP. A file with the text "link" is a link.
func zipped(t *testing.T, files map[string]string) string {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, text := range files {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		if text == "link" {
			h.SetMode(fs.ModeSymlink | 0o777)
		}
		w, err := z.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(text))
	}
	z.Close()
	return b.String()
}

func TestUnzip(t *testing.T) {
	limits := zipLimits{files: 2, size: 10}
	try := func(b string, change func(*zip.File)) (names string, err error) {
		files, err := zipFiles(strings.NewReader(b), int64(len(b)), limits)
		if err != nil {
			return "", err
		}
		for _, f := range files {
			change(f)
		}
		return names, unzip(files, limits, func(f *zip.File, r io.Reader) error {
			b, err := io.ReadAll(r)
			names += f.Name + "=" + string(b)
			return err
		})
	}
	nothing := func(*zip.File) {}
	if s, err := try(zipped(t, map[string]string{"a/b": "text", "a/": ""}), nothing); s != "a/b=text" || err != nil {
		t.Errorf("%q %v", s, err)
	}
	large := strings.Repeat("x", 11)
	for want, files := range map[string]map[string]string{"links": {"a": "link"}, "larger than": {"a": large}, "more than 2": {"a": "", "b": "", "c": ""}} {
		if _, err := try(zipped(t, files), nothing); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	if _, err := try("PK", nothing); err == nil {
		t.Error("no ZIP is fine")
	}
	// a bomb says that it is small
	limits.size = 11
	b := zipped(t, map[string]string{"a": large})
	if _, err := try(b, func(*zip.File) { limits.size = 10 }); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("a bomb: %v", err)
	}
}
