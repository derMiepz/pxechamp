package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode"
)

// API tokens, for scripts: pc_ and 32 random bytes, sent as "Authorization: Bearer". Only their
// SHA-256 is stored.

// tokenRoutes are the routes open to tokens, with the kind they need: read, or control, which may
// read too. Every other route is closed to them. web/static/openapi.yaml describes the open ones.
var tokenRoutes = map[string]string{
	"GET /api/v1/images":                    "read",
	"GET /api/v1/events":                    "read",
	"GET /api/v1/machines":                  "read",
	"GET /api/v1/machines/{mac}":            "read",
	"GET /api/v1/machines/{mac}/log":        "read",
	"GET /api/v1/machines/{mac}/logs/{log}": "read",
	"PUT /api/v1/machines/{mac}":            "control",
	"POST /api/v1/machines/{mac}/now":       "control",
	"POST /api/v1/machines/{mac}/restart":   "control",
	"POST /api/v1/machines/{mac}/wake":      "control",
	"POST /api/v1/images/{id}/update":       "control",
	"POST /api/v1/images/update":            "control",
}

type apiToken struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	Kind      string     `json:"kind"` // read or control
	CreatedAt *time.Time `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at"`      // null = never
	LastUsed  *time.Time `json:"last_used"`       // to the minute
	Token     string     `json:"token,omitempty"` // only when it is made
}

// bearer returns the token of a request, "" = none.
func bearer(r *http.Request) string {
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

// findToken returns the token if it is valid, else sql.ErrNoRows.
func (a *auth) findToken(token string) (t apiToken, err error) {
	var used int64
	now := time.Now().Unix()
	err = a.db.QueryRow(`SELECT id, name, kind, used_at FROM tokens WHERE token_hash = ? AND (expires_at = 0 OR expires_at > ?)`,
		sha(token), now).Scan(&t.ID, &t.Name, &t.Kind, &used)
	if err == nil && now-used >= 60 {
		_, err = a.db.Exec(`UPDATE tokens SET used_at = ? WHERE id = ?`, now, t.ID)
	}
	return t, err
}

type tokenKey struct{}

// tokenName is the name of the token that sent the request, "" = it came from the web UI.
func tokenName(r *http.Request) string {
	name, _ := r.Context().Value(tokenKey{}).(string)
	return name
}

// admit returns the request with the name of its token, or answers and returns nil. Wrong tokens
// have a limit of their own, and a valid one always works: so they lock out neither the admin nor
// other scripts.
func (a *auth) admit(w http.ResponseWriter, r *http.Request, token string) *http.Request {
	t, err := a.findToken(token)
	need := tokenRoutes[r.Pattern]
	switch {
	case errors.Is(err, sql.ErrNoRows):
		a.tokenMu.Lock()
		defer a.tokenMu.Unlock()
		if a.tokenFails.tooMany() {
			problem(w, http.StatusTooManyRequests, "too many wrong tokens, try again in a minute")
			return nil
		}
		a.tokenFails.add()
		w.Header().Set("WWW-Authenticate", "Bearer")
		problem(w, http.StatusUnauthorized, "the token is wrong, deleted or expired")
	case err != nil:
		internal(w, err)
	case need == "":
		problem(w, http.StatusForbidden, "no such API endpoint, or it is closed to tokens")
	case need != "read" && t.Kind != need:
		problem(w, http.StatusForbidden, "this token may only read, use one that may control")
	default:
		if need != "read" {
			slog.Info("api token", "name", t.Name, "request", r.Method+" "+r.URL.Path)
		}
		return r.WithContext(context.WithValue(r.Context(), tokenKey{}, t.Name))
	}
	return nil
}

func (a *auth) handleTokens(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(`SELECT id, name, kind, created_at, expires_at, used_at FROM tokens ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		internal(w, err)
		return
	}
	defer rows.Close()
	list := []apiToken{}
	for rows.Next() {
		var t apiToken
		var created, expires, used int64
		if err = rows.Scan(&t.ID, &t.Name, &t.Kind, &created, &expires, &used); err != nil {
			break
		}
		t.CreatedAt, t.ExpiresAt, t.LastUsed = unixTime(created), unixTime(expires), unixTime(used)
		list = append(list, t)
	}
	if err = errors.Join(err, rows.Err()); err != nil {
		internal(w, err)
		return
	}
	writeJSON(w, list)
}

func (a *auth) handleNewToken(w http.ResponseWriter, r *http.Request) {
	var t apiToken
	if !readJSON(w, r, &t) {
		return
	}
	now := time.Now()
	t.Name = strings.TrimSpace(t.Name)
	var bad fieldErrors
	switch {
	case t.Name == "":
		bad.add("name", errors.New("enter a name"))
	case len(t.Name) > 100 || strings.ContainsFunc(t.Name, unicode.IsControl):
		bad.add("name", errors.New("the name is longer than 100 bytes or has a line break in it"))
	}
	if t.Kind != "read" && t.Kind != "control" {
		bad.add("kind", errors.New("the kind is read or control"))
	}
	var expires int64
	if t.ExpiresAt != nil {
		if expires = t.ExpiresAt.Unix(); expires <= now.Unix() {
			bad.add("expires_at", errors.New("this time is over already"))
		}
	}
	if bad.refused(w) {
		return
	}
	b := make([]byte, 32)
	rand.Read(b)
	t.Token = "pc_" + base64.RawURLEncoding.EncodeToString(b)
	res, err := a.db.Exec(`INSERT INTO tokens (token_hash, name, kind, created_at, expires_at, used_at) VALUES (?, ?, ?, ?, ?, 0)`,
		sha(t.Token), t.Name, t.Kind, now.Unix(), expires)
	if err != nil {
		internal(w, err)
		return
	}
	t.ID, _ = res.LastInsertId()
	t.CreatedAt, t.ExpiresAt, t.LastUsed = unixTime(now.Unix()), unixTime(expires), nil
	slog.Info("api token made", "name", t.Name, "kind", t.Kind)
	writeJSON(w, t)
}

func (a *auth) handleDeleteToken(w http.ResponseWriter, r *http.Request) {
	res, err := a.db.Exec(`DELETE FROM tokens WHERE id = ?`, r.PathValue("id"))
	if err != nil {
		internal(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		problem(w, http.StatusNotFound, "no such token")
		return
	}
	slog.Info("api token deleted", "id", r.PathValue("id"))
	w.WriteHeader(http.StatusNoContent)
}
