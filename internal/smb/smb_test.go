package smb

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"github.com/wubbl0rz/pxechamp/internal/smb/smbtest"
)

const user, password = "pxechamp", "secret"

var big = bytes.Repeat([]byte("0123456789abcde\n"), 200_000) // 3.2 MB

func testFiles() fstest.MapFS {
	files := fstest.MapFS{"setup.exe": {Data: []byte("MZ setup")}, "sources/install.wim": {Data: big}, "empty": {}}
	for i := range 500 {
		files[fmt.Sprintf("many/File %03d.dll", i)] = &fstest.MapFile{Data: make([]byte, i)}
	}
	return files
}

type brokenFS struct{ fs.FS }

func (brokenFS) Open(string) (fs.File, error) { panic("a mistake") }

func testServer(t testing.TB) (*Server, string) {
	s := New(user, password)
	s.Share("Win", testFiles())
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.Serve(l) }()
	t.Cleanup(func() {
		s.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return s, l.Addr().String()
}

func mount(t *testing.T, addr, share string) *smbtest.Client {
	t.Helper()
	c, err := smbtest.Mount(addr, user, password, share)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func wantStatus(t *testing.T, what string, err error, want ntStatus) {
	t.Helper()
	if want == 0 && err != nil || want != 0 && err != smbtest.Status(want) {
		t.Errorf("%s: %v, want %#x", what, err, uint32(want))
	}
}

func TestFiles(t *testing.T) {
	s, addr := testServer(t)
	c := mount(t, addr, "win")
	for name, want := range map[string][]byte{"setup.exe": []byte("MZ setup"), `SOURCES\Install.WIM`: big, "empty": nil} {
		if b, err := c.ReadFile(name); err != nil || !bytes.Equal(b, want) {
			t.Errorf("%s: %d bytes, %v", name, len(b), err)
		}
	}
	id, _, _ := c.Create(`sources\install.wim`, smbtest.Read, smbtest.OpenFile)
	b, err := c.ReadAt(id, maxIO, 1<<20)
	if err != nil || !bytes.Equal(b, big[1<<20:2<<20]) {
		t.Errorf("a large read: %d bytes, %v", len(b), err)
	}
	b, err = c.ReadAt(id, 65536, int64(len(big)-10))
	if err != nil || !bytes.Equal(b, big[len(big)-10:]) {
		t.Errorf("the end: %q %v", b, err)
	}
	_, err = c.ReadAt(id, 10, int64(len(big)))
	wantStatus(t, "after the end", err, statusEndOfFile)
	_, err = c.ReadAt(id, 10, -1)
	wantStatus(t, "a negative offset", err, statusEndOfFile)
	_, err = c.Do(cmdRead, 1, smbtest.ReadBody(id, 65537, 0))
	wantStatus(t, "more than paid", err, statusInvalidParameter)
	_, err = c.Do(cmdRead, 17, smbtest.ReadBody(id, maxIO+1, 0))
	wantStatus(t, "too much", err, statusInvalidParameter)

	for _, c2 := range []struct {
		name                         string
		access, disposition, options uint32
		want                         ntStatus
	}{
		{"nope", smbtest.Read, 1, 0, statusObjectNameNotFound},
		{`nope\setup.exe`, smbtest.Read, 1, 0, statusObjectPathNotFound},
		{`..\x`, smbtest.Read, 1, 0, statusObjectNameInvalid},
		{"a/b", smbtest.Read, 1, 0, statusObjectNameInvalid},
		{`\setup.exe`, smbtest.Read, 1, 0, statusObjectNameInvalid},
		{"setup.exe:Zone.Identifier", smbtest.Read, 1, 0, statusObjectNameInvalid},
		{"setup.exe", smbtest.Read, 1, optDirectory, statusNotADirectory},
		{"sources", smbtest.Read, 1, optNonDirectory, statusFileIsADirectory},
		{"setup.exe", smbtest.Write, 1, 0, statusAccessDenied},
		{"setup.exe", 0x10000000, 1, 0, statusAccessDenied},
		{"setup.exe", 0x02000000, 1, 0, 0}, // whatever is allowed
		{"setup.exe", smbtest.Read, 1, optDeleteOnClose, statusAccessDenied},
		{"setup.exe", smbtest.Read, 5, 0, statusAccessDenied},
		{"new", smbtest.Read, 2, 0, statusAccessDenied},
		{"", smbtest.Read, 1, optDirectory, 0},
	} {
		_, err := c.Do(cmdCreate, 1, smbtest.CreateBody(c2.name, c2.access, c2.disposition, c2.options))
		wantStatus(t, fmt.Sprintf("open %q", c2.name), err, c2.want)
	}
	for _, cmd := range []uint16{cmdWrite, cmdSetInfo} {
		_, err := c.Do(cmd, 1, make([]byte, 64))
		wantStatus(t, "write", err, statusAccessDenied)
	}

	s.Share("later", fstest.MapFS{"a": {Data: []byte("b")}})
	if b, err := mount(t, addr, "LATER").ReadFile("a"); err != nil || string(b) != "b" {
		t.Errorf("a share added while it runs: %q %v", b, err)
	}
	wantStatus(t, "no such share", c.Connect("nope"), statusBadNetworkName)
	if _, err := c.ReadFile("setup.exe"); err != nil {
		t.Error("the first client:", err)
	}
}

func TestList(t *testing.T) {
	_, addr := testServer(t)
	c := mount(t, addr, "win")
	for _, size := range []int{300, 4096, 65536} {
		names, err := c.List("many", "*", size)
		if err != nil || len(names) != 502 || names[0] != "." || names[2] != "File 000.dll" || names[501] != "File 499.dll" {
			t.Errorf("in answers of %d bytes: %d names, %v", size, len(names), err)
		}
	}
	names, err := c.List("many", "file 01?.<", 65536)
	if err != nil || len(names) != 10 {
		t.Errorf("with a pattern: %q %v", names, err)
	}
	_, err = c.List("many", "nope*", 65536)
	wantStatus(t, "nothing fits", err, statusNoSuchFile)
	_, err = c.List("many", "*", 100)
	wantStatus(t, "no room for one", err, statusInfoLengthMismatch)
	_, err = c.List("many", strings.Repeat("*a", 200), 65536)
	wantStatus(t, "a long pattern", err, statusInvalidParameter)
	for class, size := range sizes {
		id, _, _ := c.Create("", smbtest.Read, smbtest.OpenFile)
		m, err := c.Do(cmdQueryDirectory, 1, smbtest.ListBody(id, class, "setup.exe", 65536))
		if err != nil || len(m) != headerSize+8+size+18 || decodeUTF16(m[len(m)-18:]) != "setup.exe" {
			t.Errorf("class %d: %d bytes, %v", class, len(m), err)
		}
	}
	id, _, _ := c.Create("", smbtest.Read, smbtest.OpenFile)
	_, err = c.Do(cmdQueryDirectory, 1, smbtest.ListBody(id, 99, "*", 65536))
	wantStatus(t, "an unknown class", err, statusInvalidInfoClass)
}

func TestMatch(t *testing.T) {
	for _, c := range []struct {
		pattern, name string
		want          bool
	}{
		{"", "a", true}, {"*", "", true}, {"*.wim", "install.WIM", true}, {"*.wim", "install.wim.x", false}, {"a?c", "abc", true},
		{"a?c", "ac", false}, {`a"<`, "a.exe", true}, {"*a*b", "xaxbxb", true}, {"ab", "abc", false}, {"abc", "ab", false}, {"ü*", "Übung", true},
	} {
		if got := match(c.pattern, c.name); got != c.want {
			t.Errorf("%q %q: %v", c.pattern, c.name, got)
		}
	}
}

func TestInfo(t *testing.T) {
	_, addr := testServer(t)
	c := mount(t, addr, "win")
	id, _, _ := c.Create("setup.exe", smbtest.Read, smbtest.OpenFile)
	data := func(kind, class byte, size int, want ntStatus) []byte {
		t.Helper()
		m, err := c.Do(cmdQueryInfo, 1, smbtest.InfoBody(id, kind, class, size))
		wantStatus(t, fmt.Sprintf("type %d class %d", kind, class), err, want)
		if len(m) < 72 {
			return nil
		}
		return m[72:]
	}
	for class, size := range map[byte]int{fileBasic: 40, fileStandard: 24, fileInternal: 8, fileEA: 4, fileAccess: 4, filePosition: 8, fileMode: 4,
		fileAlignment: 4, fileAll: 100 + 20, fileStream: 24 + 14, fileNetworkOpen: 56, fileAttributeTag: 8} {
		if b := data(1, class, 4096, 0); len(b) != size {
			t.Errorf("file class %d: %d bytes, want %d", class, len(b), size)
		}
	}
	if b := data(1, fileAll, 4096, 0); len(b) != 120 || le.Uint64(b[48:]) != 8 || decodeUTF16(b[100:]) != `\setup.exe` {
		t.Errorf("all: %x", b)
	}
	if b := data(1, fileAll, 50, statusBufferOverflow); len(b) != 50 {
		t.Errorf("cut: %d bytes", len(b))
	}
	for class, size := range map[byte]int{fsVolume: 18 + 6, fsSize: 24, fsFullSize: 32, fsDevice: 8, fsAttribute: 12 + 8, fsSectorSize: 28} {
		if b := data(2, class, 4096, 0); len(b) != size {
			t.Errorf("volume class %d: %d bytes, want %d", class, len(b), size)
		}
	}
	if b := data(3, 0, 4096, 0); len(b) != 20+16+16+28 {
		t.Errorf("security: %d bytes", len(b))
	}
	data(3, 0, 10, statusBufferTooSmall)
	data(1, 99, 4096, statusInvalidInfoClass)
	data(2, 99, 4096, statusInvalidInfoClass)
	data(9, 0, 4096, statusNotSupported)
}

// Windows before 11 24H2 goes on only with this answer to its question for DFS.
func TestIoctl(t *testing.T) {
	_, addr := testServer(t)
	c := mount(t, addr, "IPC$")
	ask := func(code uint32, input []byte) ([]byte, error) {
		b := make([]byte, 56)
		b[0] = 57
		le.PutUint32(b[4:], code)
		le.PutUint32(b[24:], headerSize+56)
		le.PutUint32(b[28:], uint32(len(input)))
		le.PutUint32(b[44:], 4096)
		return c.Do(cmdIoctl, 1, append(b, input...))
	}
	_, err := ask(fsctlDFSReferrals, []byte{4, 0, 0, 0})
	wantStatus(t, "DFS", err, statusFSDriverRequired)
	_, err = ask(1, nil)
	wantStatus(t, "another", err, statusNotSupported)
	_, _, err = c.Create("srvsvc", smbtest.Read, smbtest.OpenFile)
	wantStatus(t, "a pipe", err, statusObjectNameNotFound)

	said := func(dialects ...uint16) []byte { // as in Dial
		b := make([]byte, 24)
		b[20], b[22] = 1, byte(len(dialects))
		for _, d := range dialects {
			b = le.AppendUint16(b, d)
		}
		return b
	}
	m, err := ask(fsctlValidateNegotiate, said(0x0202, 0x0210, 0x0300, 0x0302))
	if err != nil || len(m) != headerSize+48+24 || le.Uint16(m[headerSize+48+22:]) != dialect210 {
		t.Errorf("validate: %x %v", m, err)
	}
	_, err = ask(fsctlValidateNegotiate, said(0x0202))
	wantStatus(t, "changed on the way", err, statusAccessDenied)
	if _, err := c.Do(cmdEcho, 1, []byte{4, 0, 0, 0}); err == nil {
		t.Error("the connection goes on")
	}
}

func TestLogin(t *testing.T) {
	_, addr := testServer(t)
	for _, who := range [][2]string{{user, "wrong"}, {"admin", password}, {"", ""}, {user, ""}} {
		_, err := smbtest.Mount(addr, who[0], who[1], "win")
		wantStatus(t, "login as "+who[0], err, statusLogonFailure)
	}
	if _, err := smbtest.Mount(addr, "PXEChamp", password, "win"); err != nil {
		t.Error("the case of the user:", err)
	}
	_, err := smbtest.Dial(addr, 0x0202, 0x0311)
	wantStatus(t, "no 2.1", err, statusNotSupported)

	c, err := smbtest.Dial(addr, dialect210)
	if err != nil {
		t.Fatal(err)
	}
	c.Session = 1
	for cmd := cmdLogoff; cmd < 25; cmd++ {
		if cmd != cmdCancel {
			_, err := c.Do(cmd, 1, make([]byte, 100))
			wantStatus(t, fmt.Sprintf("command %d without a login", cmd), err, statusUserSessionDeleted)
		}
	}

	c = mount(t, addr, "win")
	m := c.Message(cmdCreate, 1, smbtest.CreateBody("setup.exe", smbtest.Read, 1, 0))
	for what, change := range map[string]func(){
		"changed":  func() { m[headerSize+50] ^= 1 },
		"unsigned": func() { m[16] &^= 8 },
	} {
		change()
		c.Send(m)
		answer, _ := c.Receive()
		if got := ntStatus(le.Uint32(answer[8:])); got != statusAccessDenied {
			t.Errorf("%s: %#x", what, uint32(got))
		}
	}
	if _, err := c.Do(cmdLogoff, 1, []byte{4, 0, 0, 0}); err != nil {
		t.Error(err)
	}
	_, _, err = c.Create("setup.exe", smbtest.Read, 1)
	wantStatus(t, "after the end of the session", err, statusUserSessionDeleted)
}

// Several commands in one message, the later ones with the file of the first.
func TestCompound(t *testing.T) {
	_, addr := testServer(t)
	c := mount(t, addr, "win")
	same := bytes.Repeat([]byte{0xff}, 16)
	run := func(bodies ...[]byte) (statuses []ntStatus, size int) {
		t.Helper()
		var all []byte
		for i, b := range bodies {
			m := pad8(c.Message(map[byte]uint16{57: cmdCreate, 49: cmdRead, 24: cmdClose}[b[0]], 16, b))
			if i < len(bodies)-1 {
				le.PutUint32(m[20:], uint32(len(m)))
			}
			if i > 0 {
				m[16] |= byte(flagRelated)
			}
			c.Sign(m)
			all = append(all, m...)
		}
		c.Send(all)
		m, _ := c.Receive()
		size = len(m)
		for len(m) >= headerSize {
			statuses = append(statuses, ntStatus(le.Uint32(m[8:])))
			if le.Uint32(m[20:]) == 0 {
				break
			}
			m = m[le.Uint32(m[20:]):]
		}
		return statuses, size
	}
	file := func(name string) []byte { return smbtest.CreateBody(name, smbtest.Read, 1, 0) }
	if got, _ := run(file("setup.exe"), smbtest.ReadBody(same, 100, 0), smbtest.CloseBody(same)); !slices.Equal(got, []ntStatus{0, 0, 0}) {
		t.Errorf("open, read, close: %x", got)
	}
	if got, _ := run(file("nope"), smbtest.ReadBody(same, 100, 0), smbtest.CloseBody(same)); !slices.Equal(got, []ntStatus{statusObjectNameNotFound, statusObjectNameNotFound, statusObjectNameNotFound}) {
		t.Errorf("a missing file: %x", got)
	}
	// more than fits into one answer
	bodies := [][]byte{file(`sources\install.wim`)}
	for range 5 {
		bodies = append(bodies, smbtest.ReadBody(same, maxIO, 0))
	}
	if got, size := run(bodies...); len(got) != 6 || got[1] != 0 || got[2] != statusInvalidParameter || size > maxIO+maxRequest {
		t.Errorf("five large reads: %x, %d bytes", got, size)
	}
}

// Reads run side by side, and the end of the file or the session waits for them.
func TestParallelReads(t *testing.T) {
	s, addr := testServer(t)
	c := mount(t, addr, "win")
	for range 20 {
		id, _, err := c.Create(`sources\install.wim`, smbtest.Read, smbtest.OpenFile)
		if err != nil {
			t.Fatal(err)
		}
		want := map[uint64]int{}
		for i := range 8 {
			m := c.Message(cmdRead, 4, smbtest.ReadBody(id, 200_000, int64(i*200_001)))
			want[le.Uint64(m[24:])] = i * 200_001
			c.Send(m)
		}
		c.Send(c.Message(cmdClose, 1, smbtest.CloseBody(id)))
		for i := range 9 {
			m, err := c.Receive()
			if err != nil {
				t.Fatal(err)
			}
			at, ok := want[le.Uint64(m[24:])]
			if i == 8 && (ok || m[12] != byte(cmdClose)) || i < 8 && (!ok || !bytes.Equal(m[80:], big[at:at+200_000])) {
				t.Fatalf("answer %d: command %d, %d bytes", i, m[12], len(m))
			}
			delete(want, le.Uint64(m[24:]))
		}
	}
	if n := s.opens.Load(); n != 0 {
		t.Errorf("%d open files", n)
	}
}

type brokenFile struct{ fs.File }

func (brokenFile) ReadAt([]byte, int64) (int, error) { panic("a mistake while reading") }

type brokenReads struct{ fs.FS }

func (b brokenReads) Open(name string) (fs.File, error) {
	f, err := b.FS.Open(name)
	return brokenFile{f}, err
}

// What a stranger can do: a few connections, small messages, for a short time.
func TestStranger(t *testing.T) {
	s, addr := testServer(t)
	within := func(d time.Duration) {
		s.mu.Lock()
		s.login = d
		s.mu.Unlock()
	}
	within(300 * time.Millisecond)
	s.Share("broken", brokenFS{})
	ended := func(what string, c net.Conn) {
		t.Helper()
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		for b := make([]byte, 1000); ; {
			if _, err := c.Read(b); err != nil {
				if errors.Is(err, os.ErrDeadlineExceeded) {
					t.Errorf("%s: still connected", what)
				}
				return
			}
		}
	}
	for what, b := range map[string][]byte{
		"HTTP":                []byte("GET / HTTP/1.1\r\nHost: x\r\n\r\n"),
		"16 MB":               {0, 0xff, 0xff, 0xff},
		"nothing":             {0, 0, 0, 0},
		"SMB 1":               append([]byte{0, 0, 0, 40}, append([]byte("\xffSMB\x72"), make([]byte, 35)...)...),
		"a message in pieces": {0, 0, 4, 0, 1, 2, 3},
	} {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.Write(b)
		ended(what, c)
	}

	// keeping busy does not help
	c, err := smbtest.Dial(addr, dialect210)
	if err != nil {
		t.Fatal(err)
	}
	for start := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		if _, err := c.Do(cmdEcho, 1, []byte{4, 0, 0, 0}); err != nil {
			break
		}
		if time.Since(start) > 5*time.Second {
			t.Fatal("echoes keep a stranger connected")
		}
	}

	// one address does not get more, and gets them again
	in := mount(t, addr, "win")
	within(5 * time.Second)
	var conns []net.Conn
	for range maxConnsPerAddr {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, c)
	}
	ended("one more connection", conns[len(conns)-1])
	for _, c := range conns {
		c.Close()
	}
	time.Sleep(100 * time.Millisecond)

	// a panic ends one connection
	c = mount(t, addr, "broken")
	if _, _, err := c.Create("a", smbtest.Read, 1); err == nil || err == smbtest.Status(statusAccessDenied) {
		t.Errorf("panic: %v", err)
	}
	s.Share("broken", brokenReads{testFiles()})
	if _, err := mount(t, addr, "broken").ReadFile("setup.exe"); err != io.EOF && !errors.Is(err, syscall.ECONNRESET) {
		t.Errorf("panic while reading: %v", err)
	}
	if _, err := in.ReadFile("setup.exe"); err != nil {
		t.Error("the others:", err)
	}
}

func TestLimits(t *testing.T) {
	s, addr := testServer(t)
	c := mount(t, addr, "win")
	var err error
	for i := 0; i <= maxOpens && err == nil; i++ {
		_, _, err = c.Create("setup.exe", smbtest.Read, 1)
	}
	wantStatus(t, "open files", err, statusTooManyOpenedFiles)
	if n := s.opens.Load(); n != maxOpens {
		t.Errorf("%d open files", n)
	}
	if _, err := c.Do(cmdLogoff, 1, []byte{4, 0, 0, 0}); err != nil || s.opens.Load() != 0 {
		t.Errorf("after the end of the session: %d open files, %v", s.opens.Load(), err)
	}

	c.Close()
	c = mount(t, addr, "win")
	for err = nil; err == nil && s.opens.Load() < 200; {
		id, _, _ := c.Create("many", smbtest.Read, 1)
		_, err = c.Do(cmdQueryDirectory, 1, smbtest.ListBody(id, classIDBoth, "*", 200)) // only begins
	}
	if n := s.opens.Load(); err != smbtest.Status(statusInsufficientResources) || n != maxNames/501+1 {
		t.Errorf("listings: %d, %v", n, err)
	}
	if _, err := c.Do(cmdTreeDisconnect, 1, []byte{4, 0, 0, 0}); err != nil || s.opens.Load() != 0 {
		t.Errorf("after leaving the share: %d open files, %v", s.opens.Load(), err)
	}
	err = nil
	for i := 0; i <= maxTrees && err == nil; i++ {
		err = c.Connect("win")
	}
	wantStatus(t, "shares", err, statusInsufficientResources)
	c.Create("setup.exe", smbtest.Read, 1)
	c.Close()
	for range 100 {
		if s.opens.Load() == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.opens.Load() != 0 || len(s.conns) != 0 {
		t.Errorf("left: %d open files, %d connections", s.opens.Load(), len(s.conns))
	}
	_, err = c.Do(cmdEcho, 1000, []byte{4, 0, 0, 0})
	if err == nil {
		t.Error("more credits than it has")
	}
}

// Old clients begin with SMB 1 and are told to go on with SMB 2.
func TestSMB1(t *testing.T) {
	_, addr := testServer(t)
	nc, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	c := &smbtest.Client{Conn: nc}
	c.SetDeadline(time.Now().Add(10 * time.Second))
	c.Send(append(append([]byte("\xffSMB\x72"), make([]byte, 30)...), "\x02NT LM 0.12\x00\x02SMB 2.002\x00\x02SMB 2.???\x00"...))
	if m, err := c.Receive(); err != nil || le.Uint16(m[headerSize+4:]) != dialectAny {
		t.Fatalf("%x %v", m, err)
	}
	if _, err := c.Do(cmdNegotiate, 0, smbtest.Negotiate(dialect210)); err != nil {
		t.Fatal(err)
	}
	if err := c.Login(user, password); err != nil {
		t.Error(err)
	}
}

// BenchmarkRead has eight reads on the way, like Windows, and does not check the signatures.
func BenchmarkRead(b *testing.B) {
	_, addr := testServer(b)
	c, err := smbtest.Mount(addr, user, password, "win")
	if err != nil {
		b.Fatal(err)
	}
	c.SetDeadline(time.Time{})
	id, _, _ := c.Create(`sources\install.wim`, smbtest.Read, 1)
	b.SetBytes(maxIO)
	answer := make([]byte, 4+headerSize+16+maxIO)
	for i := range b.N + 8 {
		if i >= 8 {
			if _, err := io.ReadFull(c, answer); err != nil {
				b.Fatal(err)
			}
		}
		if i < b.N {
			c.Send(c.Message(cmdRead, 16, smbtest.ReadBody(id, maxIO, 0)))
		}
	}
	c.Close()
}
