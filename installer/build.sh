#!/bin/sh
# Builds entries/quick-install/initrd.img, our part of the small Linux: the programs that install.sh
# needs. The kernel and its modules are not in it, resolve.js gets them from Debian. Needs Docker.
# Run it again only for another program or a change of init; install.sh needs no new build.
set -e
cd "$(dirname "$0")"
SNAPSHOT=${1:-20261220T000000Z}
docker build --platform linux/amd64 --build-arg SNAPSHOT="$SNAPSHOT" --output type=local,dest=out .
mv out/packages.txt .
mv out/initrd.img ../entries/quick-install/
rmdir out
ls -l ../entries/quick-install/initrd.img
