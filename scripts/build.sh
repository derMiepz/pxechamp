#!/bin/sh
# Builds the web UI and the binary into ./build/pxechamp. TAGS=dev for a dev build.
# all: for amd64 and arm64 instead, into ./build/pxechamp-linux-ARCH. Needs Go and Node (npm), no Docker.
# For packaging/Dockerfile: VERSION=1.4.2 (a release), COMMIT, SOURCE_DATE_EPOCH, SKIP_WEB=1 (web/build is there).

set -e
case "$*" in '' | all) ;; *) echo "Usage: scripts/build.sh [all]" >&2; exit 2 ;; esac
cd "$(dirname "$0")/.." # repo root

# commit of this dir, "-dirty" if tracked files changed; "dev" outside of git
if [ -z "${COMMIT:-}" ]; then
	COMMIT=$(git rev-parse --short HEAD 2>/dev/null || echo dev)
	git diff --quiet HEAD -- . 2>/dev/null || COMMIT="$COMMIT-dirty"
fi
BUILD_TIME=$(date -u -d "@${SOURCE_DATE_EPOCH:-$(date +%s)}" +%Y-%m-%dT%H:%M:%SZ)

[ "${SKIP_WEB:-}" ] || (cd web && npm ci --no-audit --no-fund && npm run build)
mkdir -p build
at=github.com/wubbl0rz/pxechamp/internal/server
FLAGS="-X $at.commit=$COMMIT -X $at.buildTime=$BUILD_TIME -X $at.release=${VERSION:-}"
[ "${TAGS:-}" ] || FLAGS="$FLAGS -s -w" # without what only a debugger needs: 12 MB less
build() { # OUTPUT
	go build -trimpath -tags "${TAGS:-}" -ldflags "$FLAGS" -o "$1" .
	ls -lh "$1"
}
[ "$*" ] || { build build/pxechamp; exit; }
export GOOS=linux CGO_ENABLED=0
for GOARCH in amd64 arm64; do
	export GOARCH
	build "build/pxechamp-linux-$GOARCH"
done
