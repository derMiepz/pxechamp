#!/bin/sh
# Builds the iPXE binaries that pxechamp embeds (ipxe/bin/). Run it only to
# update iPXE, then commit the results.
set -e
cd "$(dirname "$0")"
VERSION=${1:-v2.0.0}
docker build --platform linux/amd64 --build-arg VERSION="$VERSION" --output type=local,dest=bin .
echo "$VERSION" > bin/VERSION
./signed.sh "$VERSION"
ls -l bin signed
