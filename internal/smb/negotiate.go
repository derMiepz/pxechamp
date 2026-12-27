// Taken from github.com/softwarity/smbserver 0.1.2 (Apache-2.0, see LICENSE) and changed for PXEChamp:
// SMB 2.1 only, and its answers to what Windows asks about the connection.

package smb

import (
	"bytes"
	"fmt"
	"slices"
	"time"
)

// SMB 2.1 is all that is spoken. Every Windows since 7 has it. What SMB 3 adds, encryption and more
// connections, nobody needs here.
const (
	dialect210 = 0x0210
	dialectAny = 0x02FF // go on with SMB 2

	signingRequired = 1 | 2 // enabled, required
	capLargeMTU     = 4

	fsctlDFSReferrals      = 0x00060194
	fsctlDFSReferralsEx    = 0x000601B0
	fsctlValidateNegotiate = 0x00140204
)

// smb1Negotiate answers the first message of older clients, which is one of SMB 1 and offers SMB 2.
func (c *conn) smb1Negotiate(msg []byte) error {
	if c.negotiated || c.smb1Seen || len(msg) < 35 || msg[4] != 0x72 || !bytes.Contains(msg[35:], []byte("\x02SMB 2.???\x00")) {
		return fmt.Errorf("%w: SMB 1", errProtocol)
	}
	c.smb1Seen = true
	out := c.negotiateResponse(dialectAny)
	(&header{command: cmdNegotiate, flags: flagResponse, credits: 1}).put(out)
	return c.send(out)
}

func dialects(b []byte, n int) (offered []uint16) {
	for i := range min(n, len(b)/2) {
		offered = append(offered, le.Uint16(b[2*i:]))
	}
	return offered
}

func (c *conn) negotiate(r *request) (ntStatus, []byte) {
	p := r.body
	if len(p) < 36 || le.Uint16(p) != 36 {
		return statusInvalidParameter, nil
	}
	if !slices.Contains(dialects(p[36:], int(le.Uint16(p[2:]))), dialect210) {
		return statusNotSupported, nil
	}
	c.clientSecMode, c.clientCaps = le.Uint16(p[4:]), le.Uint32(p[8:])
	copy(c.clientGUID[:], p[12:28])
	c.negotiated = true
	return statusSuccess, c.negotiateResponse(dialect210)
}

func (c *conn) negotiateResponse(dialect uint16) []byte {
	token := negTokenInit()
	out := newMsg(64)
	p := out[headerSize:]
	le.PutUint16(p, 65)
	le.PutUint16(p[2:], signingRequired)
	le.PutUint16(p[4:], dialect)
	copy(p[8:], c.srv.guid[:])
	le.PutUint32(p[24:], capLargeMTU)
	le.PutUint32(p[28:], maxIO)  // transact
	le.PutUint32(p[32:], maxIO)  // read
	le.PutUint32(p[36:], 64<<10) // write
	le.PutUint64(p[40:], filetime(time.Now()))
	le.PutUint64(p[48:], filetime(c.srv.start))
	le.PutUint16(p[56:], headerSize+64)
	le.PutUint16(p[58:], uint16(len(token)))
	return append(out, token...)
}

func (c *conn) ioctl(r *request) (ntStatus, []byte) {
	p := r.body
	if len(p) < 56 || le.Uint16(p) != 57 {
		return statusInvalidParameter, nil
	}
	code := le.Uint32(p[4:])
	if trace {
		r.note = fmt.Sprintf("code %#x", code)
	}
	switch code {
	case fsctlDFSReferrals, fsctlDFSReferralsEx:
		// As in [MS-SMB2] 3.3.5.15.2. With any other error Windows before 11 24H2 gives up.
		return statusFSDriverRequired, nil
	case fsctlValidateNegotiate:
		in, ok := sub(r.msg, le.Uint32(p[24:]), le.Uint32(p[28:]))
		if !ok || len(in) < 24 || le.Uint32(p[44:]) < 24 {
			return statusInvalidParameter, nil
		}
		// Somebody changed what the client had said unsigned.
		if le.Uint32(in) != c.clientCaps || !bytes.Equal(in[4:20], c.clientGUID[:]) || le.Uint16(in[20:]) != c.clientSecMode ||
			!slices.Contains(dialects(in[24:], int(le.Uint16(in[22:]))), dialect210) {
			r.fatal = true
			return statusAccessDenied, nil
		}
		out := newMsg(48 + 24)
		q := out[headerSize:]
		le.PutUint16(q, 49)
		le.PutUint32(q[4:], code)
		copy(q[8:24], p[8:24])
		le.PutUint32(q[24:], headerSize+48)
		le.PutUint32(q[32:], headerSize+48)
		le.PutUint32(q[36:], 24)
		le.PutUint32(q[48:], capLargeMTU)
		copy(q[52:], c.srv.guid[:])
		le.PutUint16(q[68:], signingRequired)
		le.PutUint16(q[70:], dialect210)
		return statusSuccess, out
	}
	return statusNotSupported, nil
}
