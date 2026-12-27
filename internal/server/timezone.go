package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// geoURL is GeoJS, a free and open service for other programs. It answers with the place of the
// internet connection that asks, and its time zone.
const geoURL = "https://get.geojs.io/v1/ip/geo.json"

var validZone = regexp.MustCompile(`^[A-Z][A-Za-z]+(/[A-Za-z0-9_+-]+){1,2}$`)

// timezone is the answer of GeoJS, kept for an hour.
type timezone struct {
	mu   sync.Mutex
	name string
	at   time.Time
}

// handleTimezone tells Quick install the time zone for a new system: that of the internet
// connection, else that of the server. Only its last question asks, and only then GeoJS is asked.
func (app *webApp) handleTimezone(w http.ResponseWriter, r *http.Request) {
	z := &app.zone
	z.mu.Lock()
	defer z.mu.Unlock()
	if time.Since(z.at) > time.Hour {
		name, err := geoZone(r.Context())
		if err != nil {
			slog.Warn("time zone: taking that of the server", "err", err)
			fmt.Fprintln(w, serverZone())
			return
		}
		z.name, z.at = name, time.Now()
	}
	fmt.Fprintln(w, z.name)
}

func geoZone(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", geoURL, nil) // with the User-Agent of Go: it says nothing about us
	if err != nil {
		return "", err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var geo struct {
		Timezone string `json:"timezone"`
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET %s: %s", geoURL, resp.Status)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&geo); err != nil {
		return "", fmt.Errorf("GET %s: %w", geoURL, err)
	}
	if !validZone.MatchString(geo.Timezone) {
		return "", fmt.Errorf("GET %s: %q is no time zone", geoURL, geo.Timezone)
	}
	return geo.Timezone, nil
}

// serverZone is the time zone of this machine, or UTC.
func serverZone() string {
	link, _ := os.Readlink("/etc/localtime")
	_, link, _ = strings.Cut(link, "/zoneinfo/")
	file, _ := os.ReadFile("/etc/timezone")
	for _, z := range []string{os.Getenv("TZ"), link, strings.TrimSpace(string(file))} {
		if validZone.MatchString(z) {
			return z
		}
	}
	return "Etc/UTC"
}
