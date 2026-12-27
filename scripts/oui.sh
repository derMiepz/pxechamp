#!/bin/sh
# Makes internal/oui/oui.txt.gz, the makers of network cards, from the Debian package ieee-data.
# Needs curl, dpkg-deb and Go. For a newer list: set VERSION and SHA256, update the README there.

set -e
VERSION=20260625
SHA256=02aa2497d996577615f9cabe68678bf72976560709455abe7dbf5a8f6ae807a3

cd "$(dirname "$0")/../internal/oui"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl -fsS -o "$tmp/ieee-data.deb" "https://deb.debian.org/debian/pool/main/i/ieee-data/ieee-data_${VERSION}_all.deb"
echo "$SHA256  $tmp/ieee-data.deb" | sha256sum -c --quiet
dpkg-deb -x "$tmp/ieee-data.deb" "$tmp"
d=$tmp/usr/share/ieee-data
go run gen.go "$d/oui.csv" "$d/mam.csv" "$d/oui36.csv" "$d/iab.csv"
ls -l oui.txt.gz
