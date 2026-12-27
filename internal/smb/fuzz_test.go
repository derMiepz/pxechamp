package smb

import (
	"bytes"
	"io/fs"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/wubbl0rz/pxechamp/internal/smb/smbtest"
)

// What a hostile client could send must not end in a panic, a large answer or a way out of the share.
// go test -fuzz FuzzLogin -fuzztime 5m ./internal/smb

// answers takes what the server writes and looks at its sizes.
type answers struct {
	net.Conn
	t   *testing.T
	max int
}

func (a *answers) Write(b []byte) (int, error) {
	if len(b) > a.max {
		a.t.Errorf("an answer of %d bytes", len(b))
	}
	return len(b), nil
}
func (*answers) Close() error                     { return nil }
func (*answers) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (*answers) SetReadDeadline(time.Time) error  { return nil }
func (*answers) SetWriteDeadline(time.Time) error { return nil }

func plain(command uint16, body []byte) []byte {
	return (&smbtest.Client{}).Message(command, 1, body)
}

func setupBody(token []byte) []byte {
	b := append(make([]byte, 24), token...)
	b[0], b[12] = 25, headerSize+24
	le.PutUint16(b[14:], uint16(len(token)))
	return b
}

// FuzzLogin sends two messages without a login, after a good NEGOTIATE when the first byte is odd.
func FuzzLogin(f *testing.F) {
	s := New(user, password)
	hello := append([]byte(ntlmSignature), 1, 0, 0, 0, 0, 0, 0, 0)
	auth := append(append([]byte(ntlmSignature), 3), make([]byte, 90)...)
	for _, m := range [][]byte{
		plain(cmdNegotiate, smbtest.Negotiate(0x0202, 0x0210)),
		append([]byte("\xffSMB\x72"), append(make([]byte, 30), "\x02SMB 2.???\x00"...)...),
		plain(cmdSessionSetup, setupBody(hello)),
		plain(cmdSessionSetup, setupBody(negTokenInit())),
		plain(cmdSessionSetup, setupBody(negTokenResp(1, true, auth, hello))),
		plain(cmdEcho, []byte{4, 0, 0, 0}),
		plain(cmdCreate, smbtest.CreateBody("a", 1, 1, 0)),
	} {
		f.Add(byte(0), m, m)
		f.Add(byte(1), plain(cmdSessionSetup, setupBody(hello)), m)
	}
	f.Fuzz(func(t *testing.T, good byte, first, second []byte) {
		c := s.newConn(&answers{t: t, max: 4096})
		defer c.close()
		if good&1 != 0 {
			c.handle(plain(cmdNegotiate, smbtest.Negotiate(dialect210)))
		}
		for _, m := range [][]byte{first, second} {
			if len(m) < headerSize/2 || len(m) > maxLoginRequest || c.handle(bytes.Clone(m)) != nil {
				break
			}
			for _, sess := range c.sessions { // so that the second one can be about the first
				if len(second) >= headerSize {
					le.PutUint64(second[40:], sess.id)
				}
			}
		}
		if c.loggedIn || len(c.opens) > 0 || len(c.sessions) > maxSessions {
			t.Error("got in")
		}
	})
}

// FuzzCommands sends a message in a session, each command in it signed.
func FuzzCommands(f *testing.F) {
	s := New(user, password)
	files := testFiles()
	s.Share("win", files)
	key := bytes.Repeat([]byte{7}, 16)
	same := bytes.Repeat([]byte{0xff}, 16)
	file, dir := smbtest.CreateBody("setup.exe", 1, 1, 0), smbtest.CreateBody("many", 1, 1, 0)
	ioctl := append(make([]byte, 56), make([]byte, 40)...)
	ioctl[0], ioctl[24], ioctl[28] = 57, headerSize+56, 40
	le.PutUint32(ioctl[4:], fsctlValidateNegotiate)
	le.PutUint32(ioctl[44:], 4096)
	share := encodeUTF16(`\\s\win`)
	for _, seed := range []struct {
		cmds   []uint16
		bodies [][]byte
	}{
		{[]uint16{cmdCreate, cmdRead, cmdClose}, [][]byte{file, smbtest.ReadBody(same, 100, 2), smbtest.CloseBody(same)}},
		{[]uint16{cmdCreate, cmdQueryDirectory}, [][]byte{dir, smbtest.ListBody(same, classIDBoth, "*", 65536)}},
		{[]uint16{cmdCreate, cmdQueryDirectory}, [][]byte{dir, smbtest.ListBody(same, classNames, "f*1?.<", 200)}},
		{[]uint16{cmdCreate, cmdQueryInfo}, [][]byte{file, smbtest.InfoBody(same, 1, fileAll, 4096)}},
		{[]uint16{cmdCreate, cmdQueryInfo}, [][]byte{file, smbtest.InfoBody(same, 2, fsVolume, 4096)}},
		{[]uint16{cmdCreate, cmdQueryInfo}, [][]byte{file, smbtest.InfoBody(same, 3, 0, 4096)}},
		{[]uint16{cmdIoctl}, [][]byte{ioctl}},
		{[]uint16{cmdTreeConnect}, [][]byte{append([]byte{9, 0, 0, 0, 72, 0, byte(len(share)), 0}, share...)}},
		{[]uint16{cmdEcho, cmdTreeDisconnect, cmdLogoff}, [][]byte{{4, 0, 0, 0}, {4, 0, 0, 0}, {4, 0, 0, 0}}},
	} {
		var all []byte
		for i, b := range seed.bodies {
			m := pad8(plain(seed.cmds[i], b))
			if i < len(seed.bodies)-1 {
				le.PutUint32(m[20:], uint32(len(m)))
			}
			if i > 0 {
				m[16] = byte(flagRelated)
			}
			all = append(all, m...)
		}
		f.Add(all)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		c := s.newConn(&answers{t: t, max: maxIO + 2*maxRequest})
		c.negotiated, c.loggedIn, c.credits = true, true, maxCredits
		c.sessions[1] = &session{id: 1, key: key, trees: map[uint32]*tree{0: {share: s.share("win")}, 1: {id: 1}}}
		msg := bytes.Clone(data[:min(len(data), maxRequest)])
		for rest := msg; len(rest) >= headerSize; {
			next := int64(le.Uint32(rest[20:]))
			if next < headerSize || next > int64(len(rest)-headerSize) {
				next = int64(len(rest))
			}
			le.PutUint64(rest[40:], 1)
			sign(key, rest[:next])
			rest = rest[next:]
		}
		if len(msg) >= headerSize/2 {
			c.handle(msg)
		}
		c.close()
		if n := s.opens.Load(); n != 0 {
			t.Fatalf("%d files stay open", n)
		}
	})
}

func FuzzNTLM(f *testing.F) {
	hash := ntHash(password)
	auth := append(append([]byte(ntlmSignature), 3), make([]byte, 90)...)
	f.Add(append([]byte(ntlmSignature), 1, 0, 0, 0, 1, 2, 3, 4), auth)
	f.Fuzz(func(t *testing.T, negotiate, authenticate []byte) {
		var a ntlmAuth
		a.start(negotiate, time.Unix(0, 0))
		if a.authenticate(authenticate, user, hash) {
			t.Fatal("got in")
		}
		avFlags(authenticate)
		if tok, ok := parseSPNEGO(authenticate); ok {
			a.start(tok.mechToken, time.Unix(0, 0))
		}
	})
}

func FuzzFind(f *testing.F) {
	files := testFiles()
	for _, s := range []string{"", "setup.exe", `SOURCES\Install.wim`, `..\x`, `a\..\..\b`, "x:y", `\\s\share`, "many\\file 001.dll"} {
		f.Add(s, "*")
	}
	f.Fuzz(func(t *testing.T, name, pattern string) {
		p, _, st := find(files, name)
		if st == statusSuccess && p != "." && (!fs.ValidPath(p) || !strings.EqualFold(strings.ReplaceAll(name, "\\", "/"), p)) {
			t.Errorf("%q finds %q", name, p)
		}
		if len(pattern) <= maxPattern && len(name) <= maxPattern {
			match(pattern, name)
		}
	})
}
