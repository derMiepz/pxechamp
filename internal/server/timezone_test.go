package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// GeoJS is asked once an hour, without a word about us; any other answer than a time zone gives
// that of the server.
func TestTimezone(t *testing.T) {
	t.Setenv("TZ", "Asia/Tokyo")
	for body, want := range map[string]string{
		`{"country":"Germany","timezone":"Europe\/Berlin"}`: "Europe/Berlin\n",
		`{"timezone":"America/Argentina/Buenos_Aires"}`:     "America/Argentina/Buenos_Aires\n",
		`{"timezone":"Europe/Berlin\nruncmd: [x]"}`:         "Asia/Tokyo\n",
		`{"timezone":"../../etc/passwd"}`:                   "Asia/Tokyo\n",
		`{}`:                                                "Asia/Tokyo\n",
		`<html>`:                                            "Asia/Tokyo\n",
		"429 Too Many":                                      "Asia/Tokyo\n",
	} {
		ts, asked := newTestApp(t), 0
		withTransport(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
			asked++
			if r.URL.String() != geoURL || r.Header.Get("User-Agent") != "" || r.Header.Get("Referer") != "" {
				t.Errorf("asked %s with %v", r.URL, r.Header)
			}
			if d, ok := r.Context().Deadline(); !ok || time.Until(d) > 5*time.Second {
				t.Error("no short timeout")
			}
			rec := httptest.NewRecorder()
			if body == "429 Too Many" {
				rec.WriteHeader(http.StatusTooManyRequests)
			}
			rec.WriteString(body)
			return rec.Result(), nil
		}))
		for range 2 {
			ts.want(t, http.DefaultClient, "GET", "/client/timezone", "", 200, want)
		}
		if known := want != "Asia/Tokyo\n"; known != (asked == 1) {
			t.Errorf("%s: asked %d times", body, asked)
		}
	}
	t.Setenv("TZ", "nonsense")
	if z := serverZone(); !validZone.MatchString(z) {
		t.Errorf("time zone of the server: %q", z)
	}
}
