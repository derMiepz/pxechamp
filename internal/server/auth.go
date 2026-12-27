package server

import (
	"bufio"
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"
	"golang.org/x/term"

	"github.com/wubbl0rz/pxechamp/internal/ui"
)

// One admin login for the web UI. Without a password a setup code is logged at start; the web
// UI sets the password with it. Sessions are random cookie tokens, only their SHA-256 is stored.

const (
	sessionCookie = "pxechamp_session"
	secureCookie  = "__Host-" + sessionCookie // over https. A name of its own: a page over http can not replace a Secure cookie
	sessionTTL    = 30 * 24 * time.Hour       // since the last use
	maxFails      = 10                        // wrong passwords and setup codes per minute, then 429
)

type auth struct {
	db        *sql.DB
	setupCode string // made at start when no password is set

	mu    sync.Mutex // one password or setup code at a time: limits the guesses and the memory of argon2
	fails fails

	tokenMu    sync.Mutex
	tokenFails fails // wrong API tokens (tokens.go)
}

// fails are the wrong passwords and codes of the last minute.
type fails []time.Time

func newAuth(db *sql.DB, password string) (*auth, error) {
	a := &auth{db: db}
	h, err := getSetting(db, "admin_hash")
	if err != nil {
		return nil, err
	}
	if h == "" && password != "" {
		_, err = setPassword(db, password, "")
	} else if h == "" {
		n, _ := rand.Int(rand.Reader, big.NewInt(1e8))
		a.setupCode = fmt.Sprintf("%04d-%04d", n.Int64()/1e4, n.Int64()%1e4)
	}
	if err == nil {
		_, err = db.Exec(`DELETE FROM sessions WHERE seen_at < ?`, time.Now().Add(-sessionTTL).Unix())
	}
	return a, err
}

func (a *auth) setupNeeded() bool {
	h, err := getSetting(a.db, "admin_hash")
	return err == nil && h == ""
}

func (f *fails) tooMany() bool {
	cut := time.Now().Add(-time.Minute)
	for len(*f) > 0 && (*f)[0].Before(cut) {
		*f = (*f)[1:]
	}
	return len(*f) >= maxFails
}

func (f *fails) add() { *f = append(*f, time.Now()) }

// session returns the hash of the request's valid session token, "" = none.
func (a *auth) session(r *http.Request) string {
	c, err := r.Cookie(secureCookie)
	if err != nil {
		c, err = r.Cookie(sessionCookie)
	}
	if err != nil || c.Value == "" {
		return ""
	}
	h, now := sha(c.Value), time.Now()
	var seen int64
	err = a.db.QueryRow(`SELECT seen_at FROM sessions WHERE token_hash = ?`, h).Scan(&seen)
	if err != nil || time.Unix(seen, 0).Before(now.Add(-sessionTTL)) {
		return ""
	}
	if now.Sub(time.Unix(seen, 0)) > time.Hour {
		a.db.Exec(`UPDATE sessions SET seen_at = ? WHERE token_hash = ?`, now.Unix(), h)
	}
	return h
}

func (a *auth) login(w http.ResponseWriter, r *http.Request) error {
	b := make([]byte, 32)
	rand.Read(b)
	token := base64.RawURLEncoding.EncodeToString(b)
	now := time.Now().Unix()
	if _, err := a.db.Exec(`INSERT INTO sessions VALUES (?, ?, ?)`, sha(token), now, now); err != nil {
		return err
	}
	c := &http.Cookie{Name: sessionCookie, Value: token, Path: "/", MaxAge: int(sessionTTL.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode}
	if strings.HasPrefix(r.Header.Get("Origin"), "https://") { // from the browser, so it needs no header of the proxy
		c.Name, c.Secure = secureCookie, true
	}
	http.SetCookie(w, c)
	return nil
}

// protect lets only requests with a session through, and those with a token that may do this. A
// request with a token never falls back to its session.
func (a *auth) protect(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if token := bearer(r); token != "" {
			if r = a.admit(w, r, token); r == nil {
				return
			}
		} else if a.session(r) == "" {
			problem(w, http.StatusUnauthorized, "log in first")
			return
		}
		h(w, r)
	}
}

func (a *auth) handleState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]bool{"setup": a.setupNeeded(), "authenticated": a.session(r) != ""})
}

func (a *auth) handleSetup(w http.ResponseWriter, r *http.Request) {
	var in struct{ Code, Password string }
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	code := strings.NewReplacer("-", "", " ", "").Replace(in.Code)
	switch {
	case !a.setupNeeded():
		problem(w, http.StatusConflict, "the admin password is set already, log in")
	case a.fails.tooMany():
		problem(w, http.StatusTooManyRequests, "too many wrong setup codes, try again in a minute")
	case a.setupCode == "" || subtle.ConstantTimeCompare([]byte(code), []byte(strings.ReplaceAll(a.setupCode, "-", ""))) != 1:
		a.fails.add()
		problem(w, http.StatusForbidden, "wrong setup code, it is in the server log")
	case badPassword(in.Password) != "":
		problem(w, http.StatusUnprocessableEntity, badPassword(in.Password))
	default:
		if _, err := setPassword(a.db, in.Password, ""); err != nil {
			internal(w, err)
			return
		}
		slog.Info("setup: admin password set")
		if err := a.login(w, r); err != nil {
			internal(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *auth) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in struct{ Password string }
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case a.setupNeeded():
		problem(w, http.StatusConflict, "set the admin password first, with the setup code from the server log")
	case a.fails.tooMany():
		problem(w, http.StatusTooManyRequests, "too many wrong passwords, try again in a minute")
	case !a.check(in.Password):
		a.fails.add()
		problem(w, http.StatusUnauthorized, "wrong password")
	default:
		if err := a.login(w, r); err != nil {
			internal(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *auth) handleLogout(w http.ResponseWriter, r *http.Request) {
	for _, name := range []string{secureCookie, sessionCookie} {
		if c, err := r.Cookie(name); err == nil {
			a.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, sha(c.Value))
			http.SetCookie(w, &http.Cookie{Name: name, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: name == secureCookie})
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// handlePassword changes the password and logs out every other session.
func (a *auth) handlePassword(w http.ResponseWriter, r *http.Request) {
	var in struct{ Current, Password string }
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case a.fails.tooMany():
		problem(w, http.StatusTooManyRequests, "too many wrong passwords, try again in a minute")
	case !a.check(in.Current):
		a.fails.add()
		problem(w, http.StatusForbidden, "wrong current password")
	case badPassword(in.Password) != "":
		problem(w, http.StatusUnprocessableEntity, badPassword(in.Password))
	default:
		n, err := setPassword(a.db, in.Password, a.session(r))
		if err != nil {
			internal(w, err)
			return
		}
		slog.Info("admin password changed", "logged_out", n)
		writeJSON(w, map[string]int64{"logged_out": n})
	}
}

func (a *auth) check(password string) bool {
	h, err := getSetting(a.db, "admin_hash")
	return err == nil && h != "" && checkPassword(h, password)
}

func badPassword(p string) string {
	if p == "" {
		return "the password is empty"
	}
	return ""
}

// setPassword stores the hash of password and deletes all sessions but keep (a token hash).
func setPassword(db *sql.DB, password, keep string) (int64, error) {
	if err := setSetting(db, "admin_hash", hashPassword(password)); err != nil {
		return 0, err
	}
	res, err := db.Exec(`DELETE FROM sessions WHERE token_hash != ?`, keep)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// argon2id with the RFC 9106 second recommended parameters, as a PHC string
const argonTime, argonThreads = 3, 4

var argonMemory uint32 = 64 * 1024 // KiB; the tests take less

var b64 = base64.RawStdEncoding

func hashPassword(password string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, 32)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads,
		b64.EncodeToString(salt), b64.EncodeToString(key))
}

func checkPassword(hash, password string) bool {
	var m, t uint32
	var p uint8
	f := strings.Split(hash, "$")
	if len(f) != 6 || f[1] != "argon2id" {
		return false
	}
	if _, err := fmt.Sscanf(f[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false
	}
	salt, err1 := b64.DecodeString(f[4])
	key, err2 := b64.DecodeString(f[5])
	if err1 != nil || err2 != nil {
		return false
	}
	return subtle.ConstantTimeCompare(argon2.IDKey([]byte(password), salt, t, m, p, uint32(len(key))), key) == 1
}

func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

const passwdUsage = `Usage: pxechamp passwd [options]

Set the admin password of the web UI and log out every session.
Asks for it twice on the terminal.

Options:
  --data DIR    keep data in DIR (default /var/lib/pxechamp)
  --stdin       read the password from the first line of stdin
  -h, --help    show this help

Examples:
  sudo pxechamp passwd
  echo "$PASSWORD" | sudo pxechamp passwd --stdin
`

func passwd(args []string, stdin io.Reader, stdout io.Writer) error {
	var data *string
	var fromStdin *bool
	rest, err := parseFlags(stdout, "passwd", passwdUsage, args, func(fs *flag.FlagSet) {
		data = fs.String("data", defaultData, "")
		fromStdin = fs.Bool("stdin", false, "")
	})
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return usageError{"passwd", "passwd takes no arguments, not " + rest[0]}
	}
	var password string
	if *fromStdin {
		line, err := bufio.NewReader(stdin).ReadString('\n')
		if err != nil && line == "" {
			return fmt.Errorf("no password on stdin: %w", err)
		}
		password = strings.TrimRight(line, "\r\n")
	} else {
		f, ok := stdin.(*os.File)
		if !ok || !term.IsTerminal(int(f.Fd())) {
			return errors.New("no terminal to ask for the password\n  pxechamp passwd --stdin")
		}
		var typed [2]string
		for i, prompt := range []string{"New password: ", "Again: "} {
			fmt.Fprint(stdout, prompt)
			b, err := term.ReadPassword(int(f.Fd()))
			fmt.Fprintln(stdout)
			if err != nil {
				return err
			}
			typed[i] = string(b)
		}
		if password = typed[0]; password != typed[1] {
			return errors.New("the passwords differ, nothing changed")
		}
	}
	if msg := badPassword(password); msg != "" {
		return errors.New(msg)
	}
	if err := cmp.Or(becomeOwner(*data), os.MkdirAll(*data, 0o755)); err != nil {
		return err
	}
	db, err := openDB(filepath.Join(*data, "pxechamp.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	n, err := setPassword(db, password, "")
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "set the admin password%s\n", ui.Aside(fmt.Sprintf("logged out %d session%s", n, map[bool]string{true: "s"}[n != 1])))
	return nil
}
