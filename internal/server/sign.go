package server

import (
	"bytes"
	"crypto"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/clearsign"
	pgperrors "github.com/ProtonMail/go-crypto/openpgp/errors"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"golang.org/x/crypto/blake2b"
)

// The makers sign (OpenPGP) their list of checksums or the image itself. Their keys are in entries/ and
// never fetched, entries/KEYS.md tells where each is from. What the image shows when it fails:
var (
	errSignature   = errors.New("the signature is wrong")
	errNewKey      = errors.New("signed with a new key, update PXEChamp")
	errNoSignature = errors.New("no signature yet, next try tomorrow")
)

// signed returns the text at u when one of the keys has signed it. The signature is at sig, or around the
// text itself when sig is u or empty: what is outside of it is left out then. With keys it has to be one of signify or
// minisign by them, else one of OpenPGP by those of the entry: never whatever happens to be there.
func (h hostAPI) signed(u, sig string, keys []string) (text string, err error) {
	if sig == u {
		sig = ""
	}
	if keys != nil {
		return h.signify(u, sig, keys)
	}
	defer func() {
		if err == nil && h.trusted != nil {
			h.trusted.WriteString(text)
		}
	}()
	b, err := h.raw(u)
	if err != nil {
		return "", err
	}
	if sig != "" {
		s, err := h.signature(sig)
		if err != nil {
			return "", err
		}
		if err := checkSignature(h.keys, u, bytes.NewReader(b), s); err != nil {
			return "", err
		}
		return string(b), nil
	}
	block, _ := clearsign.Decode(b)
	if block == nil {
		slog.Warn("no signature", "url", u)
		return "", errNoSignature
	}
	s, err := io.ReadAll(block.ArmoredSignature.Body)
	if err != nil {
		slog.Warn("signature", "of", u, "err", err)
		return "", errSignature
	}
	if err := knownKey(h.keys, u, s); err != nil {
		return "", err
	}
	if err := checkSignature(h.keys, u, bytes.NewReader(block.Bytes), s); err != nil {
		return "", err
	}
	return string(block.Plaintext) + "\n", nil
}

func (h hostAPI) rawSignature(u string) ([]byte, error) {
	resp, b, err := h.fetch(u, nil, nil)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusNotFound {
		slog.Warn("no signature", "url", u)
		return nil, errNoSignature
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", u, resp.Status)
	}
	return b, nil
}

// signify returns the text at u when one of the keys (the base64 of a .pub file) has signed it with signify
// or minisign. The signature is at sig, or in front of the text when sig is empty.
func (h hostAPI) signify(u, sig string, keys []string) (string, error) {
	text, err := h.raw(u)
	if err != nil {
		return "", err
	}
	head := text
	if sig != "" {
		if head, err = h.rawSignature(sig); err != nil {
			return "", err
		}
	}
	lines := bytes.SplitN(head, []byte("\n"), 3) // a comment, the signature, the rest
	if len(lines) < 3 || !bytes.HasPrefix(lines[0], []byte("untrusted comment:")) {
		slog.Warn("no signature", "of", u)
		return "", errNoSignature
	}
	if sig == "" {
		text = lines[2]
	}
	s, _ := base64.StdEncoding.DecodeString(string(lines[1])) // 2 bytes for the kind, 8 for the key, then the signature
	if len(s) != 10+ed25519.SignatureSize {
		slog.Warn("signature cannot be read", "of", u)
		return "", errSignature
	}
	signed := text
	if string(s[:2]) == "ED" { // minisign signs the hash
		sum := blake2b.Sum512(text)
		signed = sum[:]
	}
	for _, key := range keys {
		k, _ := base64.StdEncoding.DecodeString(key)
		if len(k) != 10+ed25519.PublicKeySize || !bytes.Equal(k[2:10], s[2:10]) {
			continue
		}
		if !ed25519.Verify(k[10:], signed, s[10:]) {
			slog.Warn("wrong signature", "of", u)
			return "", errSignature
		}
		if h.trusted != nil {
			h.trusted.Write(text)
		}
		return string(text), nil
	}
	slog.Warn("signed with a new key", "of", u, "says", string(lines[0]))
	return "", errNewKey
}

// signature fetches a detached signature by one of the keys.
func (h hostAPI) signature(u string) ([]byte, error) {
	b, err := h.rawSignature(u)
	if err != nil {
		return nil, err
	}
	if block, err := armor.Decode(bytes.NewReader(b)); err == nil {
		if b, err = io.ReadAll(block.Body); err != nil {
			slog.Warn("signature", "url", u, "err", err)
			return nil, errSignature
		}
	}
	return b, knownKey(h.keys, u, b)
}

// knownKey tells before a download of gigabytes whether one of the keys has made a signature in sig.
func knownKey(keys openpgp.EntityList, of string, sig []byte) error {
	var by []string
	for r := packet.NewReader(bytes.NewReader(sig)); ; {
		p, err := r.Next()
		if err == io.EOF && by != nil {
			slog.Warn("signed with a new key", "of", of, "key", by)
			return errNewKey
		}
		s, ok := p.(*packet.Signature)
		if err != nil || !ok || s.IssuerKeyId == nil {
			slog.Warn("signature cannot be read", "of", of, "err", err)
			return errSignature
		}
		if len(keys.KeysByIdUsage(*s.IssuerKeyId, packet.KeyFlagSign)) > 0 {
			return nil
		}
		by = append(by, fmt.Sprintf("%016X", *s.IssuerKeyId))
	}
}

// checkSignature checks sig over signed. A key that has expired still counts: makers prolong theirs and go on,
// and our copy does not know. A revoked one does not, and neither does a hash like SHA-1.
func checkSignature(keys openpgp.EntityList, of string, signed io.Reader, sig []byte) error {
	s, _, err := openpgp.VerifyDetachedSignature(keys, signed, bytes.NewReader(sig), nil)
	if errors.Is(err, pgperrors.ErrKeyExpired) {
		err = nil
		if s.SigExpired(time.Now()) {
			err = pgperrors.ErrSignatureExpired
		}
	}
	if err == nil && !slices.Contains([]crypto.Hash{crypto.SHA256, crypto.SHA384, crypto.SHA512}, s.Hash) {
		err = fmt.Errorf("the hash %v is too weak", s.Hash)
	}
	if err != nil {
		slog.Warn("wrong signature", "of", of, "err", err)
		return errSignature
	}
	return nil
}
