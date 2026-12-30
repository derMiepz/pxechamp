package server

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/PuerkitoBio/goquery"
	"github.com/dlclark/regexp2/v2"
	"github.com/dop251/goja"
	"github.com/ulikunitz/xz"
	"github.com/wubbl0rz/pxechamp/internal/cab"
	"golang.org/x/sys/cpu"
)

var hookTimeout = 30 * time.Second

// The interrupt of hookTimeout does not reach a regular expression that backtracks forever.
func init() { regexp2.DefaultMatchTimeout = hookTimeout }

const hookMaxBody = 8 << 20 // a page or a checksum list, never an image

// httpClient is used by hooks and downloads; tests replace its transport.
var httpClient = &http.Client{
	Transport: transport{},
	CheckRedirect: func(r *http.Request, via []*http.Request) error {
		r.Header.Del("Referer") // SourceForge answers one with a web page instead of the file
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		// Go keeps the login of the address only for a relative redirect. Never for another host
		if last := via[len(via)-1].URL; r.URL.User == nil && r.URL.Scheme == last.Scheme && r.URL.Host == last.Host {
			r.URL.User = last.User
		}
		return nil
	},
}

// urlLogin is the login in an address: a resolve.js can have one, and no log and no error shows it.
var urlLogin = regexp.MustCompile(`(\w://)[^/?#\s"]+@`)

func hideLogin(s string) string { return urlLogin.ReplaceAllString(s, "$1***@") }

// withoutLogin is err with the logins hidden, err itself when it shows none.
func withoutLogin(err error) error {
	if err == nil || !urlLogin.MatchString(err.Error()) {
		return err
	}
	return hidden{err}
}

type hidden struct{ error }

func (h hidden) Error() string { return hideLogin(h.error.Error()) }
func (h hidden) Unwrap() error { return h.error }

// updateService is the host of Microsoft that windows-11-pro asks. Its certificate comes from a
// root of Microsoft that Linux does not know: trusted for this host only, and no other for it.
const updateService = "fe3.delivery.mp.microsoft.com"

var updateServiceTransport = sync.OnceValue(func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(embedded("windows/microsoft-root-2011.pem"))
	t.TLSClientConfig = &tls.Config{RootCAs: roots}
	return t
})

type transport struct{}

func (transport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Hostname() == updateService {
		return updateServiceTransport().RoundTrip(r)
	}
	_, no := noChaCha.Load(r.URL.Host)
	again := (r.Method == "GET" || r.Method == "HEAD") && (r.Body == nil || r.Body == http.NoBody)
	if !slowAES || no || !again || r.URL.Scheme != "https" {
		return http.DefaultTransport.RoundTrip(r)
	}
	resp, err := chachaTransport().RoundTrip(r)
	var op *net.OpError
	if err == nil || r.Context().Err() != nil || errors.As(err, &op) && op.Op == "dial" {
		return resp, err
	}
	if resp, err = http.DefaultTransport.RoundTrip(r); err == nil {
		noChaCha.Store(r.URL.Host, true) // it wants TLS 1.3 or AES
	}
	return resp, err
}

// slowAES: the CPU has no instructions for AES, like a Raspberry Pi 4. ChaCha20 is three times as fast there.
var slowAES = runtime.GOARCH == "arm64" && !cpu.ARM64.HasAES ||
	runtime.GOARCH == "amd64" && !(cpu.X86.HasAES && cpu.X86.HasPCLMULQDQ)

var noChaCha sync.Map // the hosts that refuse chachaTransport

// chachaTransport takes only ChaCha20. In TLS 1.3 the server chooses, and most choose AES.
var chachaTransport = sync.OnceValue(func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.TLSClientConfig = &tls.Config{MaxVersion: tls.VersionTLS12, CipherSuites: []uint16{
		tls.TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305_SHA256, tls.TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305_SHA256}}
	return t
})

// Resolved is what resolve() returns: the newest version and how to get it.
type Resolved struct {
	Version string `json:"version"`
	File
	Files []File `json:"files"`
	// Cmdline are kernel arguments that change with the version, for before those of the user.
	Cmdline string `json:"cmdline"`
}

// File is one download; SumsURL names a checksum list with a line for it.
type File struct {
	URL     string `json:"url"`
	Name    string `json:"name"`
	SHA256  string `json:"sha256"`
	SHA512  string `json:"sha512"`
	SHA1    string `json:"sha1"` // only where the maker has no better one: nobody can make another file for a given SHA-1
	SumsURL string `json:"sumsUrl"`
	SigURL  string `json:"sigUrl"` // the signature of SumsURL (the same address when it is inside), without one of the file
	// NarSHA256 is the checksum of the archive of Nix in it, which is what NixOS signs (nix.go).
	NarSHA256 string `json:"narSha256"`
	Member    string `json:"member"`  // the file is a Debian package: only what this pattern finds in it is kept, as Name
	Variant   string `json:"variant"` // the boot variant this is, for entries with variants
	keys      openpgp.EntityList
	signed    bool      // by the maker: the file or its checksum
	split     *isoSplit // writes the files of the ISO instead of the ISO, may be nil
}

var versionRE = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+~-]*$`)

// resolve runs resolve.js of e in a sandbox that has only the host API.
func resolve(ctx context.Context, e *Entry, logf func(string)) (_ *Resolved, err error) {
	defer func() { err = withoutLogin(err) }()
	ctx, cancel := context.WithTimeout(ctx, hookTimeout)
	defer cancel()
	vm := goja.New()
	stop := context.AfterFunc(ctx, func() { vm.Interrupt("timeout after " + hookTimeout.String()) })
	defer stop()
	var signed strings.Builder
	for name, fns := range (hostAPI{ctx, e.keys, &signed}).objects() {
		o := vm.NewObject()
		for k, f := range fns {
			o.Set(k, f)
		}
		vm.Set(name, o)
	}
	vm.Set("log", func(c goja.FunctionCall) goja.Value {
		var s []string
		for _, a := range c.Arguments {
			s = append(s, a.String())
		}
		logf(hideLogin(strings.Join(s, " ")))
		return goja.Undefined()
	})
	if _, err := vm.RunScript(e.ID+"/resolve.js", e.Resolve); err != nil {
		return nil, hookError(err)
	}
	fn, ok := goja.AssertFunction(vm.Get("resolve"))
	if !ok {
		return nil, errors.New("resolve.js has no function resolve()")
	}
	files := []string{}
	for _, o := range e.Options {
		if o.File != "" {
			files = append(files, o.File)
		}
	}
	v, err := fn(goja.Undefined(), vm.ToValue(files), vm.ToValue(e.installed), vm.ToValue(cmp.Or(e.language, "en-us")))
	if err != nil {
		return nil, hookError(err)
	}
	b, err := json.Marshal(v.Export())
	if err != nil {
		return nil, err
	}
	var r Resolved
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("resolve.js: resolve() returned %s: %w", b, err)
	}
	if r.Version == e.installed && r.Version != "" { // it may have stopped there
		return &r, nil
	}
	if err := r.check(); err != nil {
		return &r, err
	}
	for i := range r.Files {
		f := &r.Files[i]
		if f.SigURL != "" && e.keys == nil {
			return &r, errors.New("resolve.js: resolve() returned a sigUrl, but entry.yaml has no keys")
		}
		f.keys = e.keys
		sum := f.SHA256 + f.SHA512
		f.signed = f.SigURL != "" || f.NarSHA256 != "" || sum != "" && strings.Contains(signed.String(), sum)
	}
	seen := map[string]bool{}
	for _, f := range r.Files {
		if e.Variants != "" && (!versionRE.MatchString(f.Variant) || seen[f.Variant]) {
			return &r, fmt.Errorf("resolve.js: resolve() returned the variant %q for %s, want a name of its own with letters, digits and ._+~-", f.Variant, f.Name)
		}
		seen[f.Variant] = true
	}
	return &r, nil
}

// check validates r and moves a single url into Files.
func (r *Resolved) check() error {
	if !versionRE.MatchString(r.Version) {
		return fmt.Errorf("resolve.js: resolve() returned the version %q, want letters, digits and ._+~-", r.Version)
	}
	if err := checkArgs(r.Cmdline); err != nil {
		return fmt.Errorf("resolve.js: resolve() returned the cmdline %q: %w", r.Cmdline, err)
	}
	if r.URL != "" {
		r.Files = append([]File{r.File}, r.Files...)
		r.File = File{}
	}
	if len(r.Files) == 0 {
		return errors.New("resolve.js: resolve() returned no url and no files")
	}
	for i := range r.Files {
		f := &r.Files[i]
		u, err := url.Parse(f.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return fmt.Errorf("resolve.js: resolve() returned the url %q, want http(s)", f.URL)
		}
		if f.SigURL != "" && f.SumsURL != "" && f.SHA256+f.SHA512+f.SHA1 != "" {
			return fmt.Errorf("resolve.js: resolve() returned both a checksum and a signed list for %s", f.URL)
		}
		if f.Name == "" {
			f.Name, _ = url.PathUnescape(path.Base(u.Path))
		}
		if f.Name != path.Base(f.Name) || f.Name == "." || f.Name == ".." || f.Name == "/" {
			return fmt.Errorf("resolve.js: resolve() returned the file name %q, want a plain name", f.Name)
		}
	}
	return nil
}

// hookError turns a JS exception into its message plus the place in resolve.js.
func hookError(err error) error {
	for _, sig := range []error{errSignature, errNewKey, errNoSignature} {
		if errors.Is(err, sig) {
			return sig
		}
	}
	var ex *goja.Exception
	if errors.As(err, &ex) {
		// a host API error happens in a native frame: name the line of resolve.js instead
		msg := ex.Error()
		if st := ex.Stack(); len(st) > 0 {
			var top bytes.Buffer
			st[0].Write(&top)
			if m, ok := strings.CutSuffix(msg, " at "+top.String()); ok {
				msg = m
				for _, f := range st {
					if p := f.Position(); p.Line > 0 {
						msg += " at " + p.String()
						break
					}
				}
			}
		}
		return errors.New(strings.TrimPrefix(msg, "GoError: "))
	}
	var in *goja.InterruptedError
	if errors.As(err, &in) {
		return fmt.Errorf("resolve.js: %v", in.Value())
	}
	return err
}

type hostAPI struct {
	ctx  context.Context
	keys openpgp.EntityList // of the entry
	// all that was signed, or whose checksum was in there
	trusted *strings.Builder
}

// objects are what resolve.js can call, next to log(). skill/SKILL.md describes them.
func (h hostAPI) objects() map[string]map[string]any {
	return map[string]map[string]any{ // signify is for plugins of 0.1.0-beta.1, signed does that now
		"http":   {"get": h.get, "json": h.json, "location": h.location, "signed": h.signed, "signify": h.signify},
		"nix":    {"narinfo": h.narinfo},
		"cab":    {"first": h.firstOfCab},
		"html":   {"select": h.selectHTML},
		"page":   {"match": h.match},
		"github": {"latest": h.githubLatest},
		"semver": {"sort": semverSort, "max": semverMax},
	}
}

// fetch GETs u, or POSTs body to it, and returns the response body, at most hookMaxBody bytes.
func (h hostAPI) fetch(u string, header map[string]string, body []byte) (*http.Response, []byte, error) {
	method := "GET"
	if body != nil {
		method = "POST"
	}
	req, err := http.NewRequestWithContext(h.ctx, method, u, bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", "pxechamp")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, hookMaxBody+1))
	if err != nil {
		return nil, nil, err
	}
	if len(b) > hookMaxBody {
		return nil, nil, fmt.Errorf("%s %s: more than %d MiB", method, u, hookMaxBody>>20)
	}
	return resp, b, nil
}

func (h hostAPI) raw(u string) ([]byte, error) {
	resp, b, err := h.fetch(u, nil, nil)
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("GET %s: %s", u, resp.Status)
	}
	return b, err
}

// get returns the text at u. What is there has to have the SHA-256 sum, unless that is empty.
func (h hostAPI) get(u, sum string) (string, error) {
	b, err := h.raw(u)
	if err != nil {
		return "", err
	}
	if got := sha256.Sum256(b); sum != "" && hex.EncodeToString(got[:]) != sum {
		return "", fmt.Errorf("checksum mismatch for %s", u)
	}
	trust := sum != "" && strings.Contains(h.trusted.String(), sum)
	if bytes.HasPrefix(b, []byte("\xfd7zXZ")) { // xz: the lists of packages of Debian
		z, err := xz.NewReader(bytes.NewReader(b))
		if err != nil {
			return "", fmt.Errorf("GET %s: %w", u, err)
		}
		if b, err = io.ReadAll(io.LimitReader(z, hookMaxBody)); err != nil {
			return "", fmt.Errorf("GET %s: %w", u, err)
		}
	}
	if trust {
		h.trusted.Write(b)
	}
	return string(b), nil
}

// firstOfCab returns the text of the first file in the cabinet at u, which has to have the
// SHA-256 sum (base64, as Microsoft writes it).
func (h hostAPI) firstOfCab(u, sum string) (string, error) {
	s, err := h.get(u, "")
	if err != nil {
		return "", err
	}
	if got := sha256.Sum256([]byte(s)); base64.StdEncoding.EncodeToString(got[:]) != sum {
		return "", fmt.Errorf("checksum mismatch for %s", u)
	}
	b, err := cab.First([]byte(s))
	if err != nil {
		return "", fmt.Errorf("%s: %w", u, err)
	}
	return string(b), nil
}

// location returns the address u leads to after all redirects.
func (h hostAPI) location(u string) (string, error) {
	req, err := http.NewRequestWithContext(h.ctx, "HEAD", u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "pxechamp")
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HEAD %s: %s", u, resp.Status)
	}
	return resp.Request.URL.String(), nil
}

// json returns the JSON at u, or the answer to body when there is one.
func (h hostAPI) json(u string, body map[string]any) (any, error) {
	var data []byte
	header := map[string]string{"Accept": "application/json"}
	if body != nil {
		data, _ = json.Marshal(body)
		header["Content-Type"] = "application/json"
	}
	resp, b, err := h.fetch(u, header, data)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s %s: %s", resp.Request.Method, u, resp.Status)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("%s: %w", u, err)
	}
	return v, nil
}

func (h hostAPI) selectHTML(text, css string) ([]map[string]any, error) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(text))
	if err != nil {
		return nil, err
	}
	var out []map[string]any
	doc.Find(css).Each(func(_ int, s *goquery.Selection) {
		out = append(out, map[string]any{
			"attr": func(name string) string { return s.AttrOr(name, "") },
			"text": func() string { return strings.TrimSpace(s.Text()) },
		})
	})
	return out, nil
}

// match fetches u and returns the first match of re (Go syntax): "0" is the whole
// match, "1" the first group, and named ones are there by name, too. No match is an error.
func (h hostAPI) match(u, re string) (map[string]string, error) {
	r, err := regexp.Compile(re)
	if err != nil {
		return nil, err
	}
	s, err := h.get(u, "")
	if err != nil {
		return nil, err
	}
	m := r.FindStringSubmatch(s)
	if m == nil {
		return nil, fmt.Errorf("no match for %s in %s", re, u)
	}
	out := map[string]string{}
	for i, name := range r.SubexpNames() {
		out[strconv.Itoa(i)] = m[i]
		if name != "" {
			out[name] = m[i]
		}
	}
	return out, nil
}

// githubLatest returns the newest release of repo and its first asset whose name
// matches re: version (the tag without a leading v), url, name and sha256.
func (h hostAPI) githubLatest(repo, re string) (map[string]string, error) {
	r, err := regexp.Compile(re)
	if err != nil {
		return nil, err
	}
	u := "https://api.github.com/repos/" + repo + "/releases/latest"
	resp, b, err := h.fetch(u, map[string]string{"Accept": "application/vnd.github+json"}, nil)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		if resp.Header.Get("X-RateLimit-Remaining") == "0" {
			reset, _ := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64)
			return nil, fmt.Errorf("GitHub API rate limit reached (60 requests an hour), try again after %s",
				time.Unix(reset, 0).Format("15:04"))
		}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", u, resp.Status)
	}
	var rel struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(b, &rel); err != nil {
		return nil, fmt.Errorf("GET %s: %w", u, err)
	}
	for _, a := range rel.Assets {
		if r.MatchString(a.Name) {
			sha, _ := strings.CutPrefix(a.Digest, "sha256:")
			return map[string]string{"version": strings.TrimPrefix(rel.Tag, "v"), "url": a.URL, "name": a.Name, "sha256": sha}, nil
		}
	}
	return nil, fmt.Errorf("%s %s has no asset matching %s", repo, rel.Tag, re)
}

// semverCompare orders versions by their runs of digits and of other characters, so
// "2.10" > "2.9" and "13.04" > "13.02+2.4.4" > "13.02".
func semverCompare(a, b string) int {
	for a != "" && b != "" {
		na, ra := splitRun(a)
		nb, rb := splitRun(b)
		ia, errA := strconv.ParseUint(na, 10, 64)
		ib, errB := strconv.ParseUint(nb, 10, 64)
		var c int
		if errA == nil && errB == nil {
			c = cmpUint(ia, ib)
		} else {
			c = strings.Compare(na, nb)
		}
		if c != 0 {
			return c
		}
		a, b = ra, rb
	}
	return strings.Compare(a, b)
}

func splitRun(s string) (string, string) {
	digit := s[0] >= '0' && s[0] <= '9'
	i := 1
	for i < len(s) && (s[i] >= '0' && s[i] <= '9') == digit {
		i++
	}
	return s[:i], s[i:]
}

func cmpUint(a, b uint64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func semverSort(list []string) []string {
	s := slices.Clone(list)
	slices.SortFunc(s, semverCompare)
	return s
}

func semverMax(list []string) (string, error) {
	if len(list) == 0 {
		return "", errors.New("semver.max of an empty list")
	}
	return slices.MaxFunc(list, semverCompare), nil
}
