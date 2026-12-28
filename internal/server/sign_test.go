package server

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rsa"
	"encoding/base64"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/clearsign"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"golang.org/x/crypto/blake2b"
)

func pgpKey(t *testing.T, c packet.Config) *openpgp.Entity {
	c.Algorithm = packet.PubKeyAlgoEdDSA
	k, err := openpgp.NewEntity("Maker", "", "maker@test.invalid", &c)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func pgpSign(t *testing.T, k *openpgp.Entity, text []byte, c *packet.Config) []byte {
	var b bytes.Buffer
	if err := openpgp.ArmoredDetachSign(&b, k, bytes.NewReader(text), c); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func signInline(t *testing.T, k *openpgp.Entity, text string) string {
	var b bytes.Buffer
	w, err := clearsign.Encode(&b, k.PrivateKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(w, text)
	w.Close()
	return b.String()
}

func TestSignature(t *testing.T) {
	maker, other := pgpKey(t, packet.Config{}), pgpKey(t, packet.Config{})
	u := newTestUpstream(t)
	e := testEntry(t, u.URL, toolYAML)
	e.keys = openpgp.EntityList{maker}
	e.Resolve = `function resolve() {
		const u = "` + u.URL + `/", v = http.get(u + "version"), how = http.get(u + "how");
		const f = {url: u + "tool-" + v + ".tar.gz"};
		if (how == "file") f.sigUrl = f.url + ".asc";
		if (how == "list") Object.assign(f, {sumsUrl: u + "SUMS", sigUrl: u + "SUMS.asc"});
		if (how == "inline") Object.assign(f, {sumsUrl: u + "SUMS", sigUrl: u + "SUMS"});
		if (how == "js") f.sha256 = http.signed(u + "SUMS").match(/^([0-9a-f]{64})  tool-/m)[1];
		return {version: v, files: [f]};
	}`
	data := t.TempDir()
	n := 0
	var when *packet.Config // the maker signs
	// release publishes a new version with everything signed by the maker, change breaks it
	try := func(how string, want error, change func(file, sums, sig string)) {
		t.Helper()
		n++
		v := fmt.Sprintf("1.%d", n)
		old := installed(data, "tool")
		tgz := makeTar(t, bootFiles, "gz")
		file := "/tool-" + v + ".tar.gz"
		sums := []byte(sum256(tgz) + "  " + file[1:] + "\n")
		u.files = map[string][]byte{"/version": []byte(v), "/how": []byte(how), file: tgz, file + ".asc": pgpSign(t, maker, tgz, when), "/SUMS": sums, "/SUMS.asc": pgpSign(t, maker, sums, when)}
		sig := "/SUMS.asc"
		switch how {
		case "file":
			sig = file + ".asc"
		case "inline", "js":
			u.files["/SUMS"] = []byte(signInline(t, maker, string(sums)))
			sig = "/SUMS"
		}
		if change != nil {
			change(file, "/SUMS", sig)
		}
		_, err := updateEntry(context.Background(), data, e, func(string, int64, int64) {})
		if err != want {
			t.Errorf("%s %s: %v, want %v", how, v, err, want)
		}
		if want == nil {
			old = v
		}
		if got := installed(data, "tool"); got != old {
			t.Errorf("%s %s: installed %s, want %s", how, v, got, old)
		}
	}
	for _, how := range []string{"file", "list", "inline", "js"} {
		signed := func(f, s string) string { // what is signed
			if how == "file" {
				return f
			}
			return s
		}
		resign := func(k *openpgp.Entity, f, s, sig string) {
			if how == "inline" || how == "js" {
				block, _ := clearsign.Decode(u.files[s])
				u.files[s] = []byte(signInline(t, k, string(block.Plaintext)))
			} else {
				u.files[sig] = pgpSign(t, k, u.files[signed(f, s)], nil)
			}
		}
		try(how, nil, nil)
		try(how, errSignature, func(f, s, sig string) { // one byte
			b := u.files[signed(f, s)]
			i := bytes.Index(b, []byte("tool-")) - 3 // in the checksum
			if how == "file" {
				i = len(b) / 2
			}
			b[i] ^= 1
		})
		try(how, errNewKey, func(f, s, sig string) { resign(other, f, s, sig) })
		if how == "file" || how == "list" {
			try(how, errNoSignature, func(f, s, sig string) { delete(u.files, sig) })
			try(how, errSignature, func(f, s, sig string) { u.files[sig] = []byte("<html>") })
			continue
		}
		try(how, errNoSignature, func(f, s, sig string) { // the list alone
			block, _ := clearsign.Decode(u.files[s])
			u.files[s] = block.Plaintext
		})
	}

	// text outside of what is signed does not count
	evil := strings.Repeat("0", 64) + "  tool-"
	for _, how := range []string{"inline", "js"} {
		try(how, nil, func(f, s, sig string) {
			u.files[s] = []byte(evil + f[6:] + "\n" + string(u.files[s]) + evil + f[6:] + "\n")
		})
	}
	// two makers sign, we know one
	try("file", nil, func(f, s, sig string) {
		var both bytes.Buffer
		openpgp.DetachSign(&both, other, bytes.NewReader(u.files[f]), nil)
		openpgp.DetachSign(&both, maker, bytes.NewReader(u.files[f]), nil)
		u.files[sig] = both.Bytes()
	})
	// a list that fits the signature, but not the file
	u.files["/version"], u.files["/how"] = []byte("9"), []byte("list")
	u.files["/SUMS"] = []byte(evil + "9.tar.gz\n")
	u.files["/SUMS.asc"] = pgpSign(t, maker, u.files["/SUMS"], nil)
	u.files["/tool-9.tar.gz"] = makeTar(t, bootFiles, "gz")
	if _, err := updateEntry(context.Background(), data, e, func(string, int64, int64) {}); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Errorf("another file: %v", err)
	}
	// a key that has expired in our copy signs on, one that was revoked does not
	past := func() time.Time { return time.Now().Add(-48 * time.Hour) }
	maker = pgpKey(t, packet.Config{Time: past, KeyLifetimeSecs: 3600})
	e.keys = openpgp.EntityList{maker}
	when = &packet.Config{Time: past}
	try("file", nil, nil)
	try("file", errSignature, func(f, s, sig string) {
		maker.RevokeKey(packet.KeyCompromised, "", nil)
	})
	e.keys = nil
	if _, err := resolve(context.Background(), e, func(string) {}); err == nil || !strings.Contains(err.Error(), "has no keys") {
		t.Errorf("without keys: %v", err)
	}
}

// keys names files beside entry.yaml, or in the folder of all entries.
func TestEntryKeys(t *testing.T) {
	dir := testEntryDir(t, "", toolYAML+"keys: [own.asc, shared.asc]\n")
	for _, name := range []string{"tool/own.asc", "shared.asc"} {
		if _, err := loadEntries(dir); err == nil || !strings.Contains(err.Error(), filepath.Base(name)) {
			t.Errorf("without %s: %v", name, err)
		}
		var b bytes.Buffer
		w, _ := armor.Encode(&b, openpgp.PublicKeyType, nil)
		pgpKey(t, packet.Config{}).Serialize(w)
		w.Close()
		os.WriteFile(filepath.Join(dir, name), b.Bytes(), 0o644)
	}
	entries, err := loadEntries(dir)
	if err != nil || len(entries[0].keys) != 2 {
		t.Errorf("%v %+v", err, entries)
	}
}

// Every key that we ship is in KEYS.md, has nothing weak, and is used.
func TestShippedKeys(t *testing.T) {
	fsys, _ := fs.Sub(embeddedFiles, "entries")
	doc, _ := fs.ReadFile(fsys, "KEYS.md")
	files, _ := fs.Glob(fsys, "*.asc")
	entries, _ := loadEntries("")
	used := map[string]bool{}
	for _, e := range entries {
		for _, k := range e.Keys {
			used[k] = true
		}
	}
	for _, e := range entries {
		for _, k := range regexp.MustCompile(`"(RW[A-Za-z0-9+/=]{54})"`).FindAllStringSubmatch(e.Resolve, -1) {
			if !bytes.Contains(doc, []byte("| "+k[1])) {
				t.Errorf("%s: %s is not in KEYS.md", e.ID, k[1])
			}
		}
	}
	for _, f := range files {
		b, _ := fs.ReadFile(fsys, f)
		keys, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(b))
		if err != nil || !used[f] || !bytes.Contains(doc, []byte("| "+f+" |")) {
			t.Errorf("%s: %v, used %v", f, err, used[f])
		}
		for _, k := range keys {
			if fp := fmt.Sprintf("%X", k.PrimaryKey.Fingerprint); !bytes.Contains(doc, []byte(fp)) {
				t.Errorf("%s: %s is not in KEYS.md", f, fp)
			}
			if r, ok := k.PrimaryKey.PublicKey.(*rsa.PublicKey); ok && r.N.BitLen() < 2048 {
				t.Errorf("%s: a key of %d bits", f, r.N.BitLen())
			}
		}
	}
}

// testdata/sha1 has a key and two signatures of the word "text" that gpg made with it (--digest-algo).
func TestWeakSignature(t *testing.T) {
	b, _ := os.ReadFile("testdata/sha1/key.asc")
	keys, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]error{"sha256.sig": nil, "sha1.sig": errSignature} {
		sig, _ := os.ReadFile("testdata/sha1/" + name)
		if err := checkSignature(keys, name, strings.NewReader("text"), sig); err != want {
			t.Errorf("%s: %v, want %v", name, err, want)
		}
	}
}

// signifyKey returns a public key and what signs with it: "Ed" as signify, "ED" as minisign.
func signifyKey(t *testing.T) (pub string, sign func(kind, text string) string) {
	p, k, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	b64 := base64.StdEncoding.EncodeToString
	return b64(append([]byte("Ed"+string(p[:8])), p...)), func(kind, text string) string {
		m := []byte(text)
		if kind == "ED" {
			sum := blake2b.Sum512(m)
			m = sum[:]
		}
		return "untrusted comment: test\n" + b64(append([]byte(kind+string(p[:8])), ed25519.Sign(k, m)...)) + "\n"
	}
}

func TestSignify(t *testing.T) {
	u := newTestUpstream(t)
	h := hostAPI{ctx: context.Background()}
	pub, sign := signifyKey(t)
	_, other := signifyKey(t)
	const text = "SHA256 (a) = 1\n"
	for _, kind := range []string{"Ed", "ED"} {
		for name, c := range map[string]struct {
			sig, text string
			want      error
		}{
			"right":        {sign(kind, text), text, nil},
			"another text": {sign(kind, text), "SHA256 (a) = 2\n", errSignature},
			"another key":  {other(kind, text), text, errNewKey},
			"cut":          {sign(kind, text)[:60] + "\n", text, errSignature},
			"none":         {"", text, errNoSignature},
		} {
			u.files = map[string][]byte{"/both": []byte(c.sig + c.text), "/text": []byte(c.text)}
			if c.sig != "" {
				u.files["/sig"] = []byte(c.sig + "trusted comment: x\n")
			}
			for _, sig := range []string{"", u.URL + "/sig"} {
				from := u.URL + "/text"
				if sig == "" {
					from = u.URL + "/both"
				}
				for _, check := range []func(u, sig string, keys []string) (string, error){h.signed, h.signify} {
					got, err := check(from, sig, []string{pub})
					if err != c.want || err == nil && got != text {
						t.Errorf("%s %s %q: %q, %v, want %v", kind, name, sig, got, err, c.want)
					}
				}
			}
		}
	}
}

// http.signed goes by the keys it is told: a signature of the other kind counts for nothing, a right one either.
func TestSignedKinds(t *testing.T) {
	u, maker := newTestUpstream(t), pgpKey(t, packet.Config{})
	pub, sign := signifyKey(t)
	const text = "SHA256 (a) = 1\n"
	u.files = map[string][]byte{"/text": []byte(text), "/pgp": pgpSign(t, maker, []byte(text), nil), "/pgp-in": []byte(signInline(t, maker, text)),
		"/signify": []byte(sign("Ed", text)), "/signify-in": []byte(sign("ED", text) + text)}
	e := testEntry(t, u.URL, toolYAML)
	for call, want := range map[string]error{
		`u + "text", u + "pgp"`:                 nil,
		`u + "pgp-in"`:                          nil,
		`u + "pgp-in", u + "pgp-in"`:            nil,
		`u + "text", u + "signify", K`:          nil,
		`u + "signify-in", "", K`:               nil,
		`u + "signify-in", u + "signify-in", K`: nil,
		`u + "text"`:                            errNoSignature,
		`u + "text", "", K`:                     errNoSignature,
		`u + "text", u + "signify"`:             errSignature,
		`u + "signify-in"`:                      errNoSignature,
		`u + "text", u + "pgp", K`:              errNoSignature,
		`u + "pgp-in", "", K`:                   errNoSignature,
		`u + "text", u + "signify", []`:         errNewKey,
		`u + "text", u + "pgp", []`:             errNoSignature,
	} {
		e.keys = openpgp.EntityList{maker}
		e.Resolve = `function resolve() { const u = "` + u.URL + `/", K = ["` + pub + `"];
			if (http.signed(` + call + `).trim() != "SHA256 (a) = 1") throw new Error("another text");
			return {version: "1", url: u + "text"}; }`
		if _, err := resolve(context.Background(), e, func(string) {}); err != want {
			t.Errorf("%s: %v, want %v", call, err, want)
		}
		if e.keys = nil; !strings.Contains(call, "K") && want == nil {
			if _, err := resolve(context.Background(), e, func(string) {}); err != errNewKey {
				t.Errorf("%s, no key: %v", call, err)
			}
		}
	}
}
