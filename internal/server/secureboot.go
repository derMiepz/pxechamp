package server

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/foxboron/go-uefi/authenticode"
	"github.com/wubbl0rz/pxechamp/ipxe"
)

// ownKey is the key of this installation for Secure Boot. A machine that has its certificate
// enrolled starts our own iPXE with Secure Boot on. The private key stays in keyFile.
type ownKey struct {
	cert *x509.Certificate
	ipxe []byte // our snponly.efi, signed
}

const keyFile = "secureboot.pem"

// fingerprint is written as MokManager shows it.
func (k *ownKey) fingerprint() string { return fmt.Sprintf("% X", sha1.Sum(k.cert.Raw)) }

// loadKey reads the key in the data directory, or makes one, and signs our iPXE with it.
func loadKey(data string) (*ownKey, error) {
	file := filepath.Join(data, keyFile)
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		if b, err = newKey(); err == nil {
			err = writeSynced(file, b) // only its owner can read it
		}
	}
	if err != nil {
		return nil, err
	}
	keyPEM, rest := pem.Decode(b)
	certPEM, _ := pem.Decode(rest)
	if keyPEM == nil || certPEM == nil {
		return nil, fmt.Errorf("%s holds no key and certificate", file)
	}
	key, err := x509.ParsePKCS1PrivateKey(keyPEM.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	cert, err := x509.ParseCertificate(certPEM.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	own, _ := ipxe.Files.ReadFile("bin/snponly.efi")
	signed, err := sign(own, key, cert)
	return &ownKey{cert, signed}, err
}

func newKey() ([]byte, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048) // the size every firmware knows
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return nil, err
	}
	now := time.Now()
	cert := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "PXEChamp Secure Boot"},
		NotBefore: now.AddDate(0, 0, -1), NotAfter: now.AddDate(30, 0, 0), // the firmware checks no dates
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning},
		BasicConstraintsValid: true, // not a CA: it signs files, no other certificates
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	return append(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...), nil
}

// sign returns an EFI program with a signature for Secure Boot.
func sign(efi []byte, key *rsa.PrivateKey, cert *x509.Certificate) ([]byte, error) {
	p, err := authenticode.Parse(bytes.NewReader(efi))
	if err != nil {
		return nil, err
	}
	if _, err := p.Sign(key, cert); err != nil {
		return nil, err
	}
	return p.Bytes(), nil
}

// secureKey returns the key while the setting Secure Boot is on, else nil. The first call makes it.
func (app *webApp) secureKey() *ownKey {
	if !secureBoot(app.db) {
		return nil
	}
	return app.key()
}

// ownIPXE is our snponly.efi, signed when the setting Secure Boot is on.
func (app *webApp) ownIPXE() []byte {
	if k := app.secureKey(); k != nil {
		return k.ipxe
	}
	b, _ := ipxe.Files.ReadFile("bin/snponly.efi")
	return b
}

// handleHasKey tells the menu whether the machine has our key enrolled: it sends its list of keys
// (MokListRT), which holds the certificates as they are.
func (app *webApp) handleHasKey(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	list, _ := hex.DecodeString(r.PostFormValue("keys"))
	io.WriteString(w, "#!ipxe\n")
	if k := app.secureKey(); k != nil && bytes.Contains(list, k.cert.Raw) {
		io.WriteString(w, "set enrolled 1\n")
	}
}

// handleCert and handleMokManager are what the menu loads to enroll the key.
func (app *webApp) handleCert(w http.ResponseWriter, r *http.Request) {
	k := app.secureKey()
	if k == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/pkix-cert")
	w.Write(k.cert.Raw)
}

func (app *webApp) handleMokManager(w http.ResponseWriter, r *http.Request) {
	http.ServeFileFS(w, r, ipxe.Files, "signed/mmx64.efi")
}
