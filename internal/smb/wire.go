// Taken from github.com/softwarity/smbserver 0.1.2 (Apache-2.0, see LICENSE) and changed for PXEChamp:
// only what SMB 2.1 without writing needs.

package smb

import (
	"encoding/binary"
	"errors"
	"io/fs"
	"time"
	"unicode/utf16"
)

var le = binary.LittleEndian

// Commands ([MS-SMB2] 2.2.1).
const (
	cmdNegotiate uint16 = iota
	cmdSessionSetup
	cmdLogoff
	cmdTreeConnect
	cmdTreeDisconnect
	cmdCreate
	cmdClose
	cmdFlush
	cmdRead
	cmdWrite
	cmdLock
	cmdIoctl
	cmdCancel
	cmdEcho
	cmdQueryDirectory
	cmdChangeNotify
	cmdQueryInfo
	cmdSetInfo
)

const (
	headerSize = 64

	flagResponse uint32 = 1
	flagRelated  uint32 = 4
	flagSigned   uint32 = 8
)

// ntStatus is an NTSTATUS value ([MS-ERREF]).
type ntStatus uint32

const (
	statusSuccess                ntStatus = 0
	statusBufferOverflow         ntStatus = 0x80000005
	statusNoMoreFiles            ntStatus = 0x80000006
	statusInvalidInfoClass       ntStatus = 0xC0000003
	statusInfoLengthMismatch     ntStatus = 0xC0000004
	statusInvalidParameter       ntStatus = 0xC000000D
	statusNoSuchFile             ntStatus = 0xC000000F
	statusInvalidDeviceRequest   ntStatus = 0xC0000010
	statusEndOfFile              ntStatus = 0xC0000011
	statusMoreProcessingRequired ntStatus = 0xC0000016
	statusAccessDenied           ntStatus = 0xC0000022
	statusBufferTooSmall         ntStatus = 0xC0000023
	statusObjectNameInvalid      ntStatus = 0xC0000033
	statusObjectNameNotFound     ntStatus = 0xC0000034
	statusObjectPathNotFound     ntStatus = 0xC000003A
	statusNoEasOnFile            ntStatus = 0xC0000052
	statusLogonFailure           ntStatus = 0xC000006D
	statusInsufficientResources  ntStatus = 0xC000009A
	statusFileIsADirectory       ntStatus = 0xC00000BA
	statusNotSupported           ntStatus = 0xC00000BB
	statusNetworkNameDeleted     ntStatus = 0xC00000C9
	statusBadNetworkName         ntStatus = 0xC00000CC
	statusRequestNotAccepted     ntStatus = 0xC00000D0
	statusNotADirectory          ntStatus = 0xC0000103
	statusTooManyOpenedFiles     ntStatus = 0xC000011F
	statusFileClosed             ntStatus = 0xC0000128
	statusUnexpectedIOError      ntStatus = 0xC00000E9
	statusFSDriverRequired       ntStatus = 0xC000019C
	statusUserSessionDeleted     ntStatus = 0xC0000203
)

func errStatus(err error) ntStatus {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return statusObjectNameNotFound
	case errors.Is(err, fs.ErrInvalid):
		return statusObjectNameInvalid
	}
	return statusAccessDenied
}

type header struct {
	creditCharge uint16
	status       ntStatus
	command      uint16
	credits      uint16
	flags        uint32
	next         uint32
	messageID    uint64
	treeID       uint32
	sessionID    uint64
}

func parseHeader(b []byte) (h header, ok bool) {
	if len(b) < headerSize || string(b[:4]) != "\xfeSMB" || le.Uint16(b[4:]) != headerSize {
		return h, false
	}
	return header{
		creditCharge: le.Uint16(b[6:]),
		status:       ntStatus(le.Uint32(b[8:])),
		command:      le.Uint16(b[12:]),
		credits:      le.Uint16(b[14:]),
		flags:        le.Uint32(b[16:]),
		next:         le.Uint32(b[20:]),
		messageID:    le.Uint64(b[24:]),
		treeID:       le.Uint32(b[36:]),
		sessionID:    le.Uint64(b[40:]),
	}, true
}

// put writes the header, without a signature.
func (h *header) put(b []byte) {
	clear(b[:headerSize])
	copy(b, "\xfeSMB")
	le.PutUint16(b[4:], headerSize)
	le.PutUint16(b[6:], h.creditCharge)
	le.PutUint32(b[8:], uint32(h.status))
	le.PutUint16(b[12:], h.command)
	le.PutUint16(b[14:], h.credits)
	le.PutUint32(b[16:], h.flags)
	le.PutUint32(b[20:], h.next)
	le.PutUint64(b[24:], h.messageID)
	le.PutUint32(b[36:], h.treeID)
	le.PutUint64(b[40:], h.sessionID)
}

// sub returns n bytes of b at off. Every offset and length of a client goes through it.
func sub(b []byte, off, n uint32) ([]byte, bool) {
	if uint64(off)+uint64(n) > uint64(len(b)) {
		return nil, false
	}
	return b[off : off+n], true
}

// newMsg returns a response with n bytes after its header.
func newMsg(n int) []byte { return make([]byte, headerSize+n) }

func encodeUTF16(s string) (b []byte) {
	for _, v := range utf16.Encode([]rune(s)) {
		b = le.AppendUint16(b, v)
	}
	return b
}

func decodeUTF16(b []byte) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = le.Uint16(b[2*i:])
	}
	return string(utf16.Decode(u))
}

// filetime is t in steps of 100 ns since 1601.
func filetime(t time.Time) uint64 {
	if t.Year() < 1601 {
		return 0
	}
	return uint64(t.Unix()*1e7 + int64(t.Nanosecond()/100) + 116444736000000000)
}

func pad8(b []byte) []byte {
	for len(b)%8 != 0 {
		b = append(b, 0)
	}
	return b
}
