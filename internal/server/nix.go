package server

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// narinfo returns what the binary cache of Nix says at u (HASH.narinfo) about an archive: its url, the
// sha256 of the download, and narSha256, that of the archive in it. Only that one is signed, by key (NAME:BASE64).
func (h hostAPI) narinfo(u, key string) (map[string]string, error) {
	b, err := h.raw(u)
	if err != nil {
		return nil, err
	}
	info, sigs := map[string]string{}, map[string]string{}
	for l := range strings.Lines(string(b)) {
		k, v, _ := strings.Cut(strings.TrimSpace(l), ":")
		if v = strings.TrimSpace(v); k == "Sig" {
			name, sig, _ := strings.Cut(v, ":")
			sigs[name] = sig
			continue
		}
		info[k] = v
	}
	name, pub, _ := strings.Cut(key, ":")
	p, err := base64.StdEncoding.DecodeString(pub)
	if err != nil || len(p) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("%q is no key of Nix", key)
	}
	if len(sigs) == 0 {
		slog.Warn("no signature", "url", u)
		return nil, errNoSignature
	}
	if sigs[name] == "" {
		slog.Warn("signed with a new key", "of", u, "sig", sigs)
		return nil, errNewKey
	}
	refs := strings.Fields(info["References"])
	for i := range refs {
		refs[i] = "/nix/store/" + refs[i]
	}
	text := strings.Join([]string{"1", info["StorePath"], info["NarHash"], info["NarSize"], strings.Join(refs, ",")}, ";")
	sig, _ := base64.StdEncoding.DecodeString(sigs[name])
	asked := strings.TrimSuffix(path.Base(u), ".narinfo")
	if !ed25519.Verify(p, []byte(text), sig) || !strings.HasPrefix(info["StorePath"], "/nix/store/"+asked+"-") {
		slog.Warn("wrong signature", "of", u)
		return nil, errSignature
	}
	file, err := nixHash(info["FileHash"])
	if err != nil {
		return nil, err
	}
	nar, err := nixHash(info["NarHash"])
	if err != nil {
		return nil, err
	}
	return map[string]string{"url": info["URL"], "sha256": file, "narSha256": nar}, nil
}

// nixHash turns "sha256:" and the base 32 of Nix (other digits, the last byte first) into hex.
func nixHash(s string) (string, error) {
	n := new(big.Int)
	digits, ok := strings.CutPrefix(s, "sha256:")
	for _, c := range digits {
		i := strings.IndexRune("0123456789abcdfghijklmnpqrsvwxyz", c)
		ok = ok && i >= 0
		n.Add(n.Lsh(n, 5), big.NewInt(int64(i)))
	}
	if !ok || len(digits) != 52 || n.BitLen() > 256 {
		return "", fmt.Errorf("%q is no SHA-256 of Nix", s)
	}
	b := n.FillBytes(make([]byte, 32))
	slices.Reverse(b)
	return hex.EncodeToString(b), nil
}

// checkNAR checks the archive in name, which is packed with zstd.
func checkNAR(name, want string) error {
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := zstd.NewReader(f)
	if err != nil {
		return err
	}
	defer z.Close()
	h := sha256.New()
	if _, err := io.Copy(h, z); err != nil {
		return err
	}
	if sum, _ := hex.DecodeString(want); !bytes.Equal(h.Sum(nil), sum) {
		slog.Warn("not the archive that is signed", "file", path.Base(name))
		return errSignature
	}
	return nil
}
