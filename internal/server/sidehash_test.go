package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSideHash(t *testing.T) {
	data := bytes.Repeat([]byte("PXEChamp"), 700_000) // more than all buffers
	s := newSideHash(sha256.New())
	defer s.close()
	s.Write([]byte("of a try before"))
	s.Reset()
	s.Write(data[:3])
	s.Write(data[3:])
	for range 2 {
		if got, want := s.Sum(nil), sha256.Sum256(data); !bytes.Equal(got, want[:]) {
			t.Errorf("got %x", got)
		}
	}
}

// However a download ends, synctest fails when a goroutine of it is left.
func TestDownloadLeavesNothing(t *testing.T) {
	data := bytes.Repeat([]byte("PXEChamp"), 700_000)
	right := fmt.Sprintf("%x", sha256.Sum256(data))
	for _, c := range []struct {
		name, sum, err string
		stop           bool // after the last byte
	}{
		{"good", right, "", false},
		{"wrong checksum", strings.Repeat("0", 64), "checksum mismatch", false},
		{"cancel", right, "context canceled", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dst := filepath.Join(t.TempDir(), "a")
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				withTransport(t, roundTrip(func(r *http.Request) (*http.Response, error) {
					body := io.Reader(bytes.NewReader(data))
					if c.stop {
						cancel()
						body = io.MultiReader(body, iotest.ErrReader(context.Canceled))
					}
					return &http.Response{StatusCode: 200, Header: http.Header{}, ContentLength: int64(len(data)), Body: io.NopCloser(body), Request: r}, nil
				}))
				err := download(ctx, File{URL: "https://test.invalid/a", Name: "a", SHA256: c.sum}, dst, &space{}, func(string, int64, int64) {})
				if c.err == "" && err != nil || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
					t.Errorf("got %v", err)
				}
			})
		})
	}
}
