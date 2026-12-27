#!/bin/sh
# Fetches the iPXE and the shim that the iPXE project has signed for Secure Boot (ipxe/signed/).
# build.sh runs it. For a new version set the checksums below, from the pages of the releases.
set -e
cd "$(dirname "$0")/signed"
VERSION=${1:-v2.0.0}
IPXE_SHA256=01a526d4cc791fc30362259c609d6c506cc64a7bdff51b9a5eb788354e17eee1
SHIM=ipxe-16.1
SHIM_SHA256=5eecca2780bd49c900565e124516a1bd666ec5e012825f34991b6ba1ef2fa6cf
MM_SHA256=ccb0c430608f453398c8f97004a97aadbafeade952740822bee616fff2aa9b7f
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl -fsSL -o "$tmp/ipxe.tar.gz" "https://github.com/ipxe/ipxe/releases/download/$VERSION/ipxeboot.tar.gz"
# not the shim in ipxeboot.tar.gz: that one has only the signature of 2011
curl -fsSL -o "$tmp/shim.efi" "https://github.com/ipxe/shim/releases/download/$SHIM/ipxe-shimx64.efi"
curl -fsSL -o "$tmp/mmx64.efi" "https://github.com/ipxe/shim/releases/download/$SHIM/mmx64.efi"
sha256sum -c - <<EOF
$IPXE_SHA256  $tmp/ipxe.tar.gz
$SHIM_SHA256  $tmp/shim.efi
$MM_SHA256  $tmp/mmx64.efi
EOF
tar xzOf "$tmp/ipxe.tar.gz" ipxeboot/x86_64-sb/snponly.efi >snponly-signed.efi
cp "$tmp/shim.efi" snponly-signed-shim.efi
cp "$tmp/mmx64.efi" .
sha256sum *.efi
