// Package ipxe holds the iPXE binaries: ours, built by build.sh, and in signed/ the one that the
// iPXE project signed for Secure Boot, with its shim (signed.sh).
package ipxe

import "embed"

//go:embed bin/undionly.kpxe bin/snponly.efi bin/VERSION signed/*.efi
var Files embed.FS
