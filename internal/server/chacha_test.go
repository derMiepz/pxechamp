package server

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// TestChaCha: a CPU without AES gets ChaCha20 where the server has it, and the usual way elsewhere.
func TestChaCha(t *testing.T) {
	start := func(c *tls.Config, h http.HandlerFunc) *httptest.Server {
		s := httptest.NewUnstartedServer(h)
		s.Config.ErrorLog = log.New(io.Discard, "", 0)
		s.TLS = c
		s.StartTLS()
		t.Cleanup(s.Close)
		return s
	}
	ok := func(http.ResponseWriter, *http.Request) {}
	any := start(&tls.Config{}, ok)
	only13 := start(&tls.Config{MinVersion: tls.VersionTLS13}, ok)
	onlyAES := start(&tls.Config{MaxVersion: tls.VersionTLS12, CipherSuites: []uint16{tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256}}, ok)
	hangsUp := start(&tls.Config{GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
		if !slices.Contains(h.SupportedVersions, tls.VersionTLS13) {
			h.Conn.Close() // like www.catalog.update.microsoft.com
		}
		return nil, nil
	}}, ok)
	moved := start(&tls.Config{}, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, onlyAES.URL, http.StatusFound) })

	roots := x509.NewCertPool()
	roots.AddCert(any.Certificate()) // httptest has one for all
	usual, slow := http.DefaultTransport, slowAES
	normal := usual.(*http.Transport).Clone()
	normal.TLSClientConfig = &tls.Config{RootCAs: roots}
	http.DefaultTransport = normal
	chachaTransport().TLSClientConfig.RootCAs = roots
	t.Cleanup(func() {
		http.DefaultTransport, slowAES = usual, slow
		chachaTransport().TLSClientConfig.RootCAs = nil
	})

	for _, c := range []struct {
		name, method string
		slow         bool
		s            *httptest.Server
		chacha       bool
		refuses      *httptest.Server
	}{
		{"fast CPU", "GET", false, any, false, nil},
		{"ChaCha20", "GET", true, any, true, nil},
		{"HEAD", "HEAD", true, any, true, nil},
		{"POST", "POST", true, any, false, nil},
		{"only TLS 1.3", "GET", true, only13, false, only13},
		{"hangs up", "GET", true, hangsUp, false, hangsUp},
		{"redirect to only AES", "GET", true, moved, false, onlyAES},
		{"only AES again", "GET", true, onlyAES, false, onlyAES},
	} {
		slowAES = c.slow
		var body io.Reader
		if c.method == "POST" {
			body = strings.NewReader("x")
		}
		req, _ := http.NewRequest(c.method, c.s.URL, body)
		resp, err := httpClient.Do(req)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		resp.Body.Close()
		suite := tls.CipherSuiteName(resp.TLS.CipherSuite)
		if got := resp.TLS.Version == tls.VersionTLS12 && strings.Contains(suite, "CHACHA20"); got != c.chacha {
			t.Errorf("%s: %s", c.name, suite)
		}
		for _, s := range []*httptest.Server{any, only13, onlyAES, hangsUp, moved} {
			if _, no := noChaCha.Load(s.Listener.Addr().String()); no && (s == any || s == moved) || !no && s == c.refuses {
				t.Errorf("%s: %s refuses: %v", c.name, s.URL, no)
			}
		}
	}
}
