#!/bin/sh
# Fetches entries/uefi-shell/shellx64.efi, the UEFI Shell that pxechamp embeds. Needs curl.
# For a newer one: set VERSION and SHA256, update the README there.

set -e
VERSION=26H2
SHA256=4922d9885ac92d8ab58e5da4eb8ad6cbfbe651ea9cdc03a1ba67355e5ede83b1

cd "$(dirname "$0")/../entries/uefi-shell"
tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT
curl -fsSL -o "$tmp" "https://github.com/pbatard/UEFI-Shell/releases/download/$VERSION/shellx64.efi"
echo "$SHA256  $tmp" | sha256sum -c --quiet
install -m 644 "$tmp" shellx64.efi
ls -l shellx64.efi
