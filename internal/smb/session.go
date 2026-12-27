// Taken from github.com/softwarity/smbserver 0.1.2 (Apache-2.0, see LICENSE) and changed for PXEChamp:
// several shares, no second login in a session, no locks.

package smb

import (
	"strings"
	"time"
)

// session is a login. Until it is through, key is nil and auth is set.
type session struct {
	id       uint64
	key      []byte // signs
	auth     *login
	trees    map[uint32]*tree
	lastTree uint32
}

// tree is a connection of a session to a share, nil for IPC$.
type tree struct {
	id    uint32
	share *share
}

type login struct {
	ntlm      ntlmAuth
	rounds    int
	raw       bool
	mechTypes []byte
	wantMIC   bool
}

func (c *conn) sessionSetup(r *request) (ntStatus, []byte) {
	p := r.body
	if len(p) < 24 || le.Uint16(p) != 25 {
		return statusInvalidParameter, nil
	}
	token, ok := sub(r.msg, uint32(le.Uint16(p[12:])), uint32(le.Uint16(p[14:])))
	if !ok {
		return statusInvalidParameter, nil
	}
	sess := c.sessions[r.hdr.sessionID]
	switch {
	case p[2]&1 != 0 || sess != nil && sess.key != nil: // a second connection for a session, a second login in it
		return statusRequestNotAccepted, nil
	case sess == nil && r.hdr.sessionID != 0:
		return statusUserSessionDeleted, nil
	case sess == nil && len(c.sessions) >= maxSessions:
		return statusInsufficientResources, nil
	case sess == nil:
		sess = &session{id: c.newID(), auth: &login{}, trees: map[uint32]*tree{}}
		c.sessions[sess.id] = sess
	}

	st, blob := sess.auth.step(token, c.srv)
	switch st {
	case statusMoreProcessingRequired:
	case statusSuccess:
		sess.key, sess.auth = sess.auth.ntlm.sessionKey, nil
		c.loggedIn = true
		c.nc.SetReadDeadline(time.Time{})
		r.sign = true
	default:
		delete(c.sessions, sess.id)
		return st, nil
	}
	r.sess = sess
	out := newMsg(8)
	le.PutUint16(out[headerSize:], 9)
	le.PutUint16(out[headerSize+4:], headerSize+8)
	le.PutUint16(out[headerSize+6:], uint16(len(blob)))
	return st, append(out, blob...)
}

// step goes on with the login by one token of the client.
func (a *login) step(token []byte, srv *Server) (ntStatus, []byte) {
	tok, ok := parseSPNEGO(token)
	if a.rounds++; a.rounds > 4 || !ok { // two or three are normal
		return statusLogonFailure, nil
	}
	a.raw = a.raw || tok.raw
	if tok.init {
		a.mechTypes = tok.mechTypes
		// RFC 4178 wants the MIC when NTLM was not the first choice of the client.
		a.wantMIC = !tok.ntlmFirst
	}
	wrap := func(state byte, withMech bool, t, mic []byte) []byte {
		if a.raw {
			return t
		}
		return negTokenResp(state, withMech, t, mic)
	}
	switch {
	case isNTLM(tok.mechToken, 1):
		challenge, ok := a.ntlm.start(tok.mechToken, time.Now())
		if !ok {
			return statusLogonFailure, nil
		}
		return statusMoreProcessingRequired, wrap(negAcceptIncomplete, true, challenge, nil)
	case isNTLM(tok.mechToken, 3):
		if !a.ntlm.authenticate(tok.mechToken, srv.user, srv.hash) {
			return statusLogonFailure, nil
		}
		var mic []byte
		if a.mechTypes != nil && (tok.mic != nil || a.wantMIC) {
			mic = a.ntlm.mechListMIC(a.mechTypes)
		}
		return statusSuccess, wrap(negAcceptCompleted, false, nil, mic)
	case tok.init:
		// It began with Kerberos or another one that is not here: only NTLM.
		return statusMoreProcessingRequired, negTokenResp(negAcceptIncomplete, true, nil, nil)
	}
	return statusLogonFailure, nil
}

func (c *conn) treeConnect(r *request) (ntStatus, []byte) {
	p := r.body
	if len(p) < 8 || le.Uint16(p) != 9 {
		return statusInvalidParameter, nil
	}
	raw, ok := sub(r.msg, uint32(le.Uint16(p[4:])), uint32(le.Uint16(p[6:])))
	if !ok {
		return statusInvalidParameter, nil
	}
	path := decodeUTF16(raw) // \\server\share
	name := path[strings.LastIndexByte(path, '\\')+1:]
	if trace {
		r.note = name
	}
	s, kind := r.sess, byte(1) // a disk
	t := &tree{share: c.srv.share(name)}
	if strings.EqualFold(name, "IPC$") {
		kind, t.share = 2, nil // pipes
	} else if t.share == nil {
		return statusBadNetworkName, nil
	}
	if len(s.trees) >= maxTrees {
		return statusInsufficientResources, nil
	}
	s.lastTree++
	t.id = s.lastTree
	s.trees[t.id] = t
	r.tree = t

	out := newMsg(16)
	p = out[headerSize:]
	le.PutUint16(p, 16)
	p[2] = kind
	le.PutUint32(p[12:], accessRead)
	return statusSuccess, out
}
