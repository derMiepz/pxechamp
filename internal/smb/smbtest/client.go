// Package smbtest is a small SMB 2.1 client for tests. It shares no code with the server, so that a mistake
// in one of them shows.
package smbtest

import (
	"bytes"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
	"unicode/utf16"

	"golang.org/x/crypto/md4"
)

var le = binary.LittleEndian

// Status is the NTSTATUS of an answer that is no success.
type Status uint32

func (s Status) Error() string { return fmt.Sprintf("NTSTATUS %#x", uint32(s)) }

type Client struct {
	net.Conn
	message, Session uint64
	Tree             uint32
	key              []byte
}

const (
	OpenFile = 1 // dispositions of Create
	NewFile  = 2

	Read  = 0x80000000 // access
	Write = 0x40000000
)

func text(s string) (b []byte) {
	for _, u := range utf16.Encode([]rune(s)) {
		b = le.AppendUint16(b, u)
	}
	return b
}

func mac(key []byte, parts ...[]byte) []byte {
	h := hmac.New(md5.New, key)
	h.Write(bytes.Join(parts, nil))
	return h.Sum(nil)
}

func signature(key, msg []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(msg[:48])
	h.Write(make([]byte, 16))
	h.Write(msg[64:])
	return h.Sum(nil)[:16]
}

// Message returns a command with its header, signed after the login. credits is what it pays.
func (c *Client) Message(command uint16, credits int, body []byte) []byte {
	m := make([]byte, 64)
	copy(m, "\xfeSMB\x40\x00")
	le.PutUint16(m[6:], uint16(credits))
	le.PutUint16(m[12:], command)
	le.PutUint16(m[14:], 128)
	le.PutUint64(m[24:], c.message)
	le.PutUint32(m[36:], c.Tree)
	le.PutUint64(m[40:], c.Session)
	c.message += uint64(max(credits, 1))
	m = append(m, body...)
	if c.key != nil {
		c.Sign(m)
	}
	return m
}

func (c *Client) Sign(m []byte) {
	m[16] |= 8
	copy(m[48:], signature(c.key, m))
}

// Send writes a message as it is.
func (c *Client) Send(m []byte) error {
	_, err := c.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(m))), m...))
	return err
}

// Receive returns the next message. After the login a success has to be signed.
func (c *Client) Receive() ([]byte, error) {
	var h [4]byte
	if _, err := io.ReadFull(c, h[:]); err != nil {
		return nil, err
	}
	m := make([]byte, binary.BigEndian.Uint32(h[:]))
	if _, err := io.ReadFull(c, m); err != nil {
		return nil, err
	}
	if len(m) < 68 || string(m[:4]) != "\xfeSMB" {
		return nil, fmt.Errorf("no answer: %x", m)
	}
	if c.key != nil && le.Uint32(m[8:]) == 0 && le.Uint32(m[20:]) == 0 && (m[16]&8 == 0 || !bytes.Equal(m[48:64], signature(c.key, m))) {
		return m, errors.New("a wrong signature")
	}
	return m, nil
}

// Do sends a command and returns the message with its answer, and its Status as the error.
func (c *Client) Do(command uint16, credits int, body []byte) ([]byte, error) {
	if err := c.Send(c.Message(command, credits, body)); err != nil {
		return nil, err
	}
	m, err := c.Receive()
	if s := Status(0); err == nil {
		if s = Status(le.Uint32(m[8:])); s != 0 {
			err = s
		}
	}
	return m, err
}

// Dial connects and says which dialects it knows.
func Dial(addr string, dialects ...uint16) (*Client, error) {
	nc, err := net.Dial("tcp", addr)
	if err != nil {
		return nil, err
	}
	nc.SetDeadline(time.Now().Add(20 * time.Second))
	c := &Client{Conn: nc}
	if _, err := c.Do(0, 0, Negotiate(dialects...)); err != nil {
		nc.Close()
		return nil, err
	}
	return c, nil
}

func Negotiate(dialects ...uint16) []byte {
	b := make([]byte, 36)
	b[0], b[2], b[4] = 36, byte(len(dialects)), 1
	for _, d := range dialects {
		b = le.AppendUint16(b, d)
	}
	return b
}

func setup(token []byte) []byte {
	b := make([]byte, 24)
	b[0], b[12] = 25, 64+24
	le.PutUint16(b[14:], uint16(len(token)))
	return append(b, token...)
}

// Login does so with NTLMv2, without SPNEGO.
func (c *Client) Login(user, password string) error {
	const flags = 0x20080211 // Unicode, sign, NTLM, extended session, 128 bits
	hello := le.AppendUint32([]byte("NTLMSSP\x00\x01\x00\x00\x00"), flags)
	m, err := c.Do(1, 1, setup(append(hello, make([]byte, 16)...)))
	if err != Status(0xC0000016) {
		return fmt.Errorf("no challenge: %w", err)
	}
	c.Session = le.Uint64(m[40:])
	ch := m[le.Uint16(m[68:]):]
	info := ch[le.Uint32(ch[44:]):][:le.Uint16(ch[40:])]
	hash := md4.New()
	hash.Write(text(password))
	owner := mac(hash.Sum(nil), text(strings.ToUpper(user)+"TEST"))
	blob := append([]byte{1, 1, 0, 0, 0, 0, 0, 0}, make([]byte, 20)...)
	blob = append(append(blob, info...), 0, 0, 0, 0)
	proof := mac(owner, ch[24:32], blob)

	a := append([]byte("NTLMSSP\x00\x03\x00\x00\x00"), make([]byte, 52)...)
	le.PutUint32(a[60:], flags)
	for at, field := range map[int][]byte{20: append(bytes.Clone(proof), blob...), 28: text("TEST"), 36: text(user)} {
		le.PutUint16(a[at:], uint16(len(field)))
		le.PutUint16(a[at+2:], uint16(len(field)))
		le.PutUint32(a[at+4:], uint32(len(a)))
		a = append(a, field...)
	}
	if err := c.Send(c.Message(1, 1, setup(a))); err != nil {
		return err
	}
	c.key = mac(owner, proof)
	m, err = c.Receive()
	if m != nil && le.Uint32(m[8:]) != 0 {
		c.key, err = nil, Status(le.Uint32(m[8:]))
	}
	return err
}

// Mount logs in and connects to a share.
func Mount(addr, user, password, share string) (*Client, error) {
	c, err := Dial(addr, 0x0202, 0x0210, 0x0300, 0x0302)
	if err != nil {
		return nil, err
	}
	if err = c.Login(user, password); err == nil {
		err = c.Connect(share)
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func (c *Client) Connect(share string) error {
	path := text(`\\server\` + share)
	m, err := c.Do(3, 1, append([]byte{9, 0, 0, 0, 72, 0, byte(len(path)), byte(len(path) >> 8)}, path...))
	if err == nil {
		c.Tree = le.Uint32(m[36:])
	}
	return err
}

func CreateBody(name string, access, disposition, options uint32) []byte {
	b := make([]byte, 56)
	b[0] = 57
	le.PutUint32(b[24:], access)
	le.PutUint32(b[32:], 7)
	le.PutUint32(b[36:], disposition)
	le.PutUint32(b[40:], options)
	b[44] = 64 + 56
	le.PutUint16(b[46:], uint16(2*len(utf16.Encode([]rune(name)))))
	return append(append(b, text(name)...), 0, 0)
}

// Create opens a file and returns its ID and size.
func (c *Client) Create(name string, access, disposition uint32) ([]byte, int64, error) {
	m, err := c.Do(5, 1, CreateBody(name, access, disposition, 0))
	if err != nil {
		return nil, 0, err
	}
	return m[128:144], int64(le.Uint64(m[112:])), nil
}

func ReadBody(id []byte, size int, off int64) []byte {
	b := make([]byte, 49)
	b[0] = 49
	le.PutUint32(b[4:], uint32(size))
	le.PutUint64(b[8:], uint64(off))
	copy(b[16:], id)
	return b
}

func (c *Client) ReadAt(id []byte, size int, off int64) ([]byte, error) {
	m, err := c.Do(8, (size+65535)/65536, ReadBody(id, size, off))
	if err != nil {
		return nil, err
	}
	return m[m[66]:][:le.Uint32(m[68:])], nil
}

// ReadFile returns the contents of a file.
func (c *Client) ReadFile(name string) (all []byte, err error) {
	id, size, err := c.Create(name, Read, OpenFile)
	for err == nil && int64(len(all)) < size {
		var b []byte
		b, err = c.ReadAt(id, 65536, int64(len(all)))
		all = append(all, b...)
	}
	if err == nil {
		_, err = c.Do(6, 1, CloseBody(id))
	}
	return all, err
}

func CloseBody(id []byte) []byte { return append([]byte{24, 0, 0, 0, 0, 0, 0, 0}, id...) }

func ListBody(id []byte, class byte, pattern string, size int) []byte {
	b := make([]byte, 32)
	b[0], b[2], b[24] = 33, class, 96
	copy(b[8:], id)
	le.PutUint16(b[26:], uint16(len(text(pattern))))
	le.PutUint32(b[28:], uint32(size))
	return append(append(b, text(pattern)...), 0)
}

func InfoBody(id []byte, kind, class byte, size int) []byte {
	b := make([]byte, 41)
	b[0], b[2], b[3] = 41, kind, class
	le.PutUint32(b[4:], uint32(size))
	b[16] = 7 // for the security
	copy(b[24:], id)
	return b
}

// List returns the names in a folder that match pattern, in answers of at most size bytes.
func (c *Client) List(dir, pattern string, size int) (names []string, err error) {
	id, _, err := c.Create(dir, Read, OpenFile)
	if err != nil {
		return nil, err
	}
	for {
		m, err := c.Do(14, 1, ListBody(id, 37, pattern, size))
		if err == Status(0x80000006) {
			_, err := c.Do(6, 1, CloseBody(id))
			return names, err
		}
		if err != nil {
			return names, err
		}
		for b := m[le.Uint16(m[66:]):]; ; b = b[le.Uint32(b):] {
			name := make([]uint16, le.Uint32(b[60:])/2)
			for i := range name {
				name[i] = le.Uint16(b[104+2*i:])
			}
			names = append(names, string(utf16.Decode(name)))
			if le.Uint32(b) == 0 {
				break
			}
		}
	}
}
