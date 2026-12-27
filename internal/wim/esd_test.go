package wim

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

// TestESD reads a real ESD file, all of images 1 and 3 and "Windows 11 Pro":
//
//	PXECHAMP_ESD=win11.esd PXECHAMP_ESD_OUT=dir go test ./internal/wim -run ESD -v -timeout 60m
//
// With PXECHAMP_ESD_OUT, it writes media/ (image 1) and boot.wim (image 3) to that directory.
func TestESD(t *testing.T) {
	name, out := os.Getenv("PXECHAMP_ESD"), os.Getenv("PXECHAMP_ESD_OUT")
	if name == "" {
		t.Skip("PXECHAMP_ESD is not set")
	}
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st, _ := f.Stat()
	w, err := Open(f, st.Size())
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range w.Images {
		if m.Index != 1 && m.Index != 3 && m.Name != "Windows 11 Pro" {
			continue
		}
		t.Run(m.Name, func(t *testing.T) {
			metadata, err := w.readMetadata(m.Index)
			if err != nil {
				t.Fatal(err)
			}
			list, err := entries(metadata)
			if err != nil {
				t.Fatal(err)
			}
			blobs, err := w.contents(list)
			if err != nil {
				t.Fatal(err)
			}
			files := 0
			for _, e := range list {
				if e.attrs&attrDir == 0 {
					files++
				}
			}
			var size int64
			err = w.read(blobs, func(b blob, r io.Reader) error {
				size += b.size
				_, err := io.Copy(io.Discard, r)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%d entries, %d files with %d different contents, %d bytes: SHA-1 right", len(list), files, len(blobs), size)
		})
	}
	if out == "" {
		return
	}
	t.Run("extract", func(t *testing.T) {
		dir := filepath.Join(out, "media")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := w.Extract(1, dir); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("export", func(t *testing.T) {
		f, err := os.Create(filepath.Join(out, "boot.wim"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := w.Export(3, f); err != nil {
			t.Fatal(err)
		}
	})
}
