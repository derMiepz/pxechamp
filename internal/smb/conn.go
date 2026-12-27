// Taken from github.com/softwarity/smbserver 0.1.2 (Apache-2.0, see LICENSE) and changed for PXEChamp:
// a deadline for the whole login, a limit for the size of an answer, nothing shared between connections.

package smb

import (
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"runtime/debug"
	"sync"
	"time"
)

// conn is one TCP connection. One goroutine reads its requests and answers them in order, so what
// belongs to it needs no locks. Only plain reads run side by side: a Raspberry Pi 4 signs too slowly on
// one core. Everything else waits until they are through.
type conn struct {
	srv     *Server
	nc      net.Conn
	reads   sync.WaitGroup
	slots   chan struct{} // of the reads
	writing sync.Mutex

	smb1Seen   bool
	negotiated bool
	// What the client said in NEGOTIATE; it asks for it again, signed.
	clientGUID    [16]byte
	clientCaps    uint32
	clientSecMode uint16

	credits  int  // that the client has
	loggedIn bool // once
	lastID   uint64
	sessions map[uint64]*session
	opens    map[uint64]*open
}

// request is one command of a message.
type request struct {
	hdr   header
	msg   []byte // with the header: offsets of the protocol count from there
	body  []byte // after the header
	sess  *session
	tree  *tree
	chain *chain
	sign  bool                      // the response
	fatal bool                      // the connection ends after the response
	alone bool                      // the only command of its message
	later func() (ntStatus, []byte) // the response, when it need not be now
	note  string                    // for the trace
}

// chain is what the commands of one message share: a related one goes on with the session, the
// tree and the file of the one before.
type chain struct {
	sessionID uint64
	treeID    uint32
	file      *open
	status    ntStatus // why there is no file
	size      int      // of the responses so far
}

var errProtocol = errors.New("protocol violation")

// trace logs every command, to find out what a client does not like.
var trace = os.Getenv("PXECHAMP_SMB_TRACE") != ""

func (c *conn) serve() {
	defer c.close()
	defer c.recover()
	for {
		msg, err := c.readFrame()
		if err == nil {
			err = c.handle(msg)
		}
		if err != nil {
			if trace {
				slog.Info("smb", "client", c.nc.RemoteAddr(), "end", err)
			}
			return
		}
	}
}

// recover ends the connection after a panic, and nothing else.
func (c *conn) recover() {
	if p := recover(); p != nil {
		slog.Error("smb", "client", c.nc.RemoteAddr(), "panic", p, "stack", string(debug.Stack()))
		c.nc.Close()
	}
}

func (c *conn) close() {
	c.nc.Close()
	c.reads.Wait()
	for _, o := range c.opens {
		c.release(o)
	}
	c.srv.mu.Lock()
	delete(c.srv.conns, c)
	c.srv.mu.Unlock()
}

func (c *conn) newID() uint64 {
	c.lastID++
	return c.lastID
}

func (c *conn) readFrame() ([]byte, error) {
	var h [4]byte
	if _, err := io.ReadFull(c.nc, h[:]); err != nil {
		return nil, err
	}
	n, limit := int(h[1])<<16|int(h[2])<<8|int(h[3]), maxLoginRequest
	if c.loggedIn {
		limit = maxRequest
	}
	if h[0] != 0 || n < headerSize/2 || n > limit {
		return nil, fmt.Errorf("%w: message of type %d with %d bytes", errProtocol, h[0], n)
	}
	msg := make([]byte, n)
	_, err := io.ReadFull(c.nc, msg)
	return msg, err
}

func (c *conn) send(payload []byte) error {
	n := len(payload)
	c.writing.Lock()
	defer c.writing.Unlock()
	c.nc.SetWriteDeadline(time.Now().Add(writeTimeout))
	_, err := (&net.Buffers{{0, byte(n >> 16), byte(n >> 8), byte(n)}, payload}).WriteTo(c.nc)
	return err
}

// handle answers a message, one command or several, with one message.
func (c *conn) handle(msg []byte) error {
	if string(msg[:4]) == "\xffSMB" {
		return c.smb1Negotiate(msg)
	}
	var payload []byte
	var ch chain
	for n := 0; ; n++ {
		hdr, ok := parseHeader(msg)
		if !ok || n >= maxCompound || hdr.flags&flagResponse != 0 {
			return errProtocol
		}
		one := msg
		if hdr.next != 0 {
			if hdr.next < headerSize || hdr.next%8 != 0 || int64(hdr.next) > int64(len(msg)-headerSize) {
				return errProtocol
			}
			one = msg[:hdr.next]
		}
		alone := n == 0 && hdr.next == 0
		if !alone || hdr.command != cmdRead {
			c.reads.Wait()
		}
		if hdr.command != cmdCancel { // nothing is ever pending, and it has no response
			ch.size = len(payload)
			r := &request{hdr: hdr, msg: one, body: one[headerSize:], chain: &ch, alone: alone}
			out, err := c.process(r)
			if err != nil || out == nil {
				return err
			}
			if hdr.next != 0 {
				out = pad8(out)
				le.PutUint32(out[20:], uint32(len(out)))
			}
			if r.sign {
				sign(r.sess.key, out)
			}
			if payload == nil {
				payload = out
			} else {
				payload = append(payload, out...)
			}
			if r.fatal {
				c.send(payload)
				return errProtocol
			}
		}
		if hdr.next == 0 {
			break
		}
		msg = msg[hdr.next:]
	}
	if payload == nil {
		return nil
	}
	return c.send(payload)
}

// process runs one command and returns its response, nil when that comes later.
func (c *conn) process(r *request) ([]byte, error) {
	h := &r.hdr
	charge := max(int(h.creditCharge), 1)
	if charge > c.credits {
		return nil, fmt.Errorf("%w: %d credits of %d", errProtocol, charge, c.credits)
	}
	c.credits -= charge
	st, out := c.route(r)
	if trace {
		slog.Info("smb", "client", c.nc.RemoteAddr(), "command", h.command, "note", r.note, "status", fmt.Sprintf("%#x", uint32(st)))
	}
	rh := header{creditCharge: h.creditCharge, status: st, command: h.command, flags: flagResponse | h.flags&flagRelated,
		messageID: h.messageID, sessionID: h.sessionID, treeID: h.treeID}
	if r.sess != nil {
		rh.sessionID = r.sess.id
	}
	if r.tree != nil {
		rh.treeID = r.tree.id
	}
	grant := min(max(int(h.credits), 1), maxCredits-c.credits)
	c.credits += grant
	rh.credits = uint16(grant)
	r.chain.sessionID, r.chain.treeID = rh.sessionID, rh.treeID
	if r.later != nil {
		c.slots <- struct{}{}
		c.reads.Go(func() {
			defer func() { <-c.slots }()
			defer c.recover()
			rh.status, out = r.later()
			out = rh.on(out)
			sign(r.sess.key, out)
			if c.send(out) != nil {
				c.nc.Close()
			}
		})
		return nil, nil
	}
	return rh.on(out), nil
}

// on puts the header on a response, which is that of an error when there is none.
func (h *header) on(out []byte) []byte {
	if out == nil {
		out = errorBody(nil)
	}
	h.put(out)
	return out
}

// route checks who asks and runs the command. Without a login there is nothing below the first switch.
func (c *conn) route(r *request) (ntStatus, []byte) {
	h := &r.hdr
	switch {
	case c.negotiated == (h.command == cmdNegotiate): // it has to be the first, and once
		r.fatal = true
		return statusInvalidParameter, nil
	case h.command == cmdNegotiate:
		return c.negotiate(r)
	case h.command == cmdSessionSetup:
		return c.sessionSetup(r)
	case h.command == cmdEcho && h.sessionID == 0:
		return statusSuccess, emptyBody()
	}

	sid, tid := h.sessionID, h.treeID
	if h.flags&flagRelated != 0 {
		sid, tid = r.chain.sessionID, r.chain.treeID
	}
	sess := c.sessions[sid]
	if sess == nil || sess.key == nil {
		return statusUserSessionDeleted, nil
	}
	if h.flags&flagSigned == 0 || !verify(sess.key, r.msg) {
		return statusAccessDenied, nil
	}
	r.sess, r.sign = sess, true

	switch h.command {
	case cmdLogoff:
		c.closeOpens(func(o *open) bool { return o.sess == sess })
		delete(c.sessions, sess.id)
		return statusSuccess, emptyBody()
	case cmdTreeConnect:
		return c.treeConnect(r)
	case cmdEcho:
		return statusSuccess, emptyBody()
	}
	if r.tree = sess.trees[tid]; r.tree == nil {
		return statusNetworkNameDeleted, nil
	}
	switch h.command {
	case cmdTreeDisconnect:
		c.closeOpens(func(o *open) bool { return o.tree == r.tree })
		delete(sess.trees, tid)
		return statusSuccess, emptyBody()
	case cmdCreate:
		st, out := c.create(r)
		if r.chain.status = st; st != statusSuccess {
			r.chain.file = nil
		}
		return st, out
	case cmdClose:
		return c.closeFile(r)
	case cmdFlush:
		return statusSuccess, emptyBody()
	case cmdRead:
		return c.read(r)
	case cmdIoctl:
		return c.ioctl(r)
	case cmdQueryDirectory:
		return c.queryDirectory(r)
	case cmdQueryInfo:
		return c.queryInfo(r)
	case cmdWrite, cmdSetInfo:
		return statusAccessDenied, nil
	}
	return statusNotSupported, nil
}

func errorBody(data []byte) []byte {
	out := newMsg(8 + max(len(data), 1))
	le.PutUint16(out[headerSize:], 9)
	le.PutUint32(out[headerSize+4:], uint32(len(data)))
	copy(out[headerSize+8:], data)
	return out
}

// emptyBody is the body of the responses that say nothing more.
func emptyBody() []byte {
	out := newMsg(4)
	le.PutUint16(out[headerSize:], 4)
	return out
}

// mac is the signature of a message whose field for it is zero.
func mac(key, msg []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(msg)
	return h.Sum(nil)[:16]
}

func sign(key, msg []byte) {
	le.PutUint32(msg[16:], le.Uint32(msg[16:])|flagSigned)
	clear(msg[48:64])
	copy(msg[48:], mac(key, msg))
}

// verify leaves msg without its signature.
func verify(key, msg []byte) bool {
	got := [16]byte(msg[48:64])
	clear(msg[48:64])
	return hmac.Equal(got[:], mac(key, msg))
}
