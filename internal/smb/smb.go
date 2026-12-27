// Taken from github.com/softwarity/smbserver 0.1.2 (Apache-2.0, see LICENSE) and changed for PXEChamp:
// reads only, from any fs.FS, several shares that can be added while it runs.

// Package smb is a small SMB 2.1 server for Windows Setup: one user, signed, read-only.
package smb

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// What a client may ask for. Before the login a stranger gets a few small messages and a short time.
const (
	maxConns        = 256
	maxConnsPerAddr = 16
	maxSessions     = 4 // per connection
	maxTrees        = 64
	maxOpens        = 1024 // per connection
	maxAllOpens     = 8192
	maxNames        = 50_000 // of begun listings, per connection
	maxCompound     = 16
	maxCredits      = 512
	maxIO           = 1 << 20 // the largest read
	maxReads        = 4       // of a connection at the same time
	maxRequest      = 128 << 10
	maxLoginRequest = 16 << 10
	loginTimeout    = 30 * time.Second // for the whole login
	maxPattern      = 255              // characters
	writeTimeout    = time.Minute
)

// Server serves shares to one user.
type Server struct {
	user  string
	hash  [16]byte // of the password
	guid  [16]byte
	start time.Time
	opens atomic.Int64

	mu     sync.Mutex
	login  time.Duration // may take so long
	closed bool
	l      net.Listener
	conns  map[*conn]string // with the address of the client
	shares map[string]*share
}

type share struct {
	name string
	fs   fs.FS
}

func New(user, password string) *Server {
	s := &Server{user: user, hash: ntHash(password), start: time.Now(), login: loginTimeout, conns: map[*conn]string{}, shares: map[string]*share{}}
	rand.Read(s.guid[:])
	return s
}

// Share adds a share. Its files have to be io.ReaderAt.
func (s *Server) Share(name string, fsys fs.FS) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.shares[strings.ToLower(name)] = &share{name, fsys}
}

func (s *Server) share(name string) *share {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shares[strings.ToLower(name)]
}

// Serve answers the clients of l until Close.
func (s *Server) Serve(l net.Listener) error {
	s.mu.Lock()
	s.l = l
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return l.Close()
	}
	for {
		nc, err := l.Accept()
		if errors.Is(err, net.ErrClosed) {
			return nil
		}
		if err != nil { // out of file descriptors, for example
			slog.Warn("smb", "err", err)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if c := s.newConn(nc); c != nil {
			go c.serve()
		} else {
			nc.Close()
		}
	}
}

// newConn returns nil when there are too many connections, or too many of this client.
func (s *Server) newConn(nc net.Conn) *conn {
	addr, _, _ := net.SplitHostPort(nc.RemoteAddr().String())
	s.mu.Lock()
	defer s.mu.Unlock()
	same := 0
	for _, a := range s.conns {
		if a == addr {
			same++
		}
	}
	if s.closed || len(s.conns) >= maxConns || same >= maxConnsPerAddr {
		return nil
	}
	if tc, ok := nc.(*net.TCPConn); ok { // a machine that was turned off
		tc.SetKeepAliveConfig(net.KeepAliveConfig{Enable: true, Idle: 30 * time.Second, Interval: 10 * time.Second, Count: 3})
	}
	c := &conn{srv: s, nc: nc, slots: make(chan struct{}, maxReads), credits: 1, sessions: map[uint64]*session{}, opens: map[uint64]*open{}}
	nc.SetReadDeadline(time.Now().Add(s.login))
	s.conns[c] = addr
	return c
}

// Close ends the listener and all connections.
func (s *Server) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.l != nil {
		s.l.Close()
	}
	for c := range s.conns {
		c.nc.Close()
	}
}
