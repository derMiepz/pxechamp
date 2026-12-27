package server

import (
	"bytes"
	"io"
	"io/fs"
	"log/slog"
	"slices"
	"strings"

	"github.com/pin/tftp/v3"
	"github.com/wubbl0rz/pxechamp/ipxe"
)

// signedShim is what UEFI machines get with the setting Secure Boot. It loads the file named like
// itself without -shim.
const signedShim = "snponly-signed-shim.efi"

// tftpFiles are the embedded iPXE binaries.
var tftpFiles = map[string]string{
	"undionly.kpxe": "bin/", "snponly.efi": "bin/", signedShim: "signed/", "snponly-signed.efi": "signed/",
}

// optionalFiles are asked for at every boot, by iPXE and the shim: nothing is wrong without them.
var optionalFiles = []string{"autoexec.ipxe", "revocations_sku.efi", "revocations_sbat.efi", "shim_certificate_0.efi"}

// tftpServer serves the embedded iPXE binaries, nothing else. own returns our snponly.efi.
func tftpServer(own func() []byte, cs *clients) *tftp.Server {
	return tftp.NewServer(func(name string, rf io.ReaderFrom) error {
		name = strings.TrimPrefix(name, "/")
		peer := rf.(tftp.OutgoingTransfer).RemoteAddr()
		ip := peer.IP.String()
		dir, ok := tftpFiles[name]
		if !ok {
			slog.Warn("tftp", "file", name, "err", "not found")
			if !slices.Contains(optionalFiles, name) {
				cs.sending(ip, "TFTP", name, -1, false)
			}
			return fs.ErrNotExist
		}
		b, _ := ipxe.Files.ReadFile(dir + name)
		if name == "snponly.efi" {
			b = own()
		}
		rf.(tftp.OutgoingTransfer).SetSize(int64(len(b)))
		done := cs.sending(ip, "TFTP", name, int64(len(b)), false)
		n, err := rf.ReadFrom(bytes.NewReader(b))
		if err != nil {
			n = min(n, int64(len(b))-1) // read is not received
		}
		done(n)
		slog.Info("tftp", "file", name, "err", err)
		return err
	}, nil)
}
