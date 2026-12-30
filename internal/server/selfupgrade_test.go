package server

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

// fakeReleases is a server with the release 1.2.0 of program and a key of its own. files are what it
// has; sign signs its checksums.
func fakeReleases(t *testing.T, program string) (name string, files map[string]string, sign func(by *openpgp.Entity), key, other *openpgp.Entity) {
	oldKey, oldReleases := releaseKey, releases
	newKey := func() (*openpgp.Entity, []byte) {
		e, err := openpgp.NewEntity("throwaway", "", "", &packet.Config{Algorithm: packet.PubKeyAlgoEdDSA})
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		w, _ := armor.Encode(&b, openpgp.PublicKeyType, nil)
		e.Serialize(w)
		w.Close()
		return e, b.Bytes()
	}
	key, releaseKey = newKey()
	other, _ = newKey()

	name = "pxechamp-1.2.0-linux-" + runtime.GOARCH
	files = map[string]string{"/download/v1.2.0/" + name: program}
	sign = func(by *openpgp.Entity) {
		files["/latest/download/SHA256SUMS"] = fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte(program)), name)
		var sig bytes.Buffer
		if err := openpgp.ArmoredDetachSign(&sig, by, strings.NewReader(files["/latest/download/SHA256SUMS"]), nil); err != nil {
			t.Fatal(err)
		}
		files["/latest/download/SHA256SUMS.asc"] = sig.String()
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f, ok := files[r.URL.Path]; ok {
			w.Write([]byte(f))
			return
		}
		http.NotFound(w, r)
	}))
	releases = s.URL
	t.Cleanup(func() { s.Close(); releaseKey, releases = oldKey, oldReleases })
	return name, files, sign, key, other
}

func TestSelfUpgrade(t *testing.T) {
	program := "#!/bin/sh\necho 1.2.0\n"
	name, files, sign, key, other := fakeReleases(t, program)

	sign(other)
	if _, _, _, err := newestRelease(); err == nil || !strings.Contains(err.Error(), "wrong signature") {
		t.Errorf("signed by another key: %v", err)
	}
	sign(key)
	v, n, sum, err := newestRelease()
	if err != nil || v != "1.2.0" || n != name {
		t.Fatal(v, n, err)
	}
	files["/latest/download/SHA256SUMS"] += "x"
	if _, _, _, err := newestRelease(); err == nil {
		t.Error("changed checksums are taken")
	}

	exe := filepath.Join(t.TempDir(), "pxechamp")
	os.WriteFile(exe, []byte("old"), 0o755)
	url := releases + "/download/v1.2.0/" + name
	is := func(file, want string) {
		t.Helper()
		if b, _ := os.ReadFile(file); string(b) != want {
			t.Errorf("%s is %q, want %q", filepath.Base(file), b, want)
		}
	}
	files["/download/v1.2.0/"+name] = "something else"
	var done, total int64
	report := func(d, t int64) { done, total = d, t }
	if err := replaceProgram(exe, v, url, sum, report); err == nil {
		t.Error("a wrong checksum is taken")
	}
	broken := "#!/bin/sh\nexit 1\n"
	files["/download/v1.2.0/"+name] = broken
	if err := replaceProgram(exe, v, url, fmt.Sprintf("%x", sha256.Sum256([]byte(broken))), report); err == nil {
		t.Error("a program that does not run is taken")
	}
	is(exe, "old")
	files["/download/v1.2.0/"+name] = program
	if err := replaceProgram(exe, v, url, sum, report); err != nil {
		t.Fatal(err)
	}
	if n := int64(len(program)); done != n || total != n {
		t.Errorf("reported %d of %d", done, total)
	}
	is(exe, program)
	is(exe+".old", "old")
	if all, _ := os.ReadDir(filepath.Dir(exe)); len(all) != 2 {
		t.Errorf("left behind: %v", all)
	}
}
