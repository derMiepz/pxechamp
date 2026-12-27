#!/bin/sh
# Dev loop with live reload: the Go server (dev build, rebuilt and restarted by air when a
# source or an embedded file changes, :8181, data in ./build/data, login "dev") + the vite dev
# server (HMR, proxies /api, /boot.ipxe, /files, /splash.png and /healthz to :8181). Open the
# vite URL. Ctrl-C stops both.
# No --interface: a dev server never answers PXE clients. SERVE=CMD runs CMD serve instead of the binary.

set -e
cd "$(dirname "$0")/.." # repo root

# new or changed npm packages (npm writes .package-lock.json when it installs)
[ web/node_modules/.package-lock.json -nt web/package-lock.json ] || (cd web && npm ci)
# go:embed needs web/build, build it once if missing
[ -f web/build/index.html ] || (cd web && npm run build)
mkdir -p build

# every line gets a colored prefix, both end up on this stdout. air only colors on a terminal, so
# it gets a pseudo terminal (script); vite takes FORCE_COLOR (no pty for vite: script would pass
# the EOF of stdin on as Ctrl-D and vite quits)
prefix() { # name color
	sed -u "s/\r\$//; s/^/$(printf '\033[%sm[%s]\033[0m ' "$2" "$1")/"
}

# "*": files without an extension are embedded, too. Left out: tests, hidden files and editor
# backups, and what no build takes (*.md matches in the root only, not in guide)
script -qfec 'go tool air \
	--tmp_dir build \
	--build.cmd "go build -tags dev -o build/pxechamp-dev ." \
	--build.entrypoint "${SERVE:-build/pxechamp-dev}" \
	--build.args_bin serve \
	--build.include_ext "*" \
	--build.exclude_regex "_test\.go$,/[._][^/]*$,~$" \
	--build.exclude_file "*.md,splash/*.svg" \
	--build.exclude_dir web,build,scripts,e2e,docs \
	--build.send_interrupt true' /dev/null </dev/null | prefix go 36 &
(cd web && FORCE_COLOR=1 npm run dev -- --clearScreen false </dev/null) 2>&1 | prefix web 35 &

# Ctrl-C/exit: stop everything started here (whole process group)
trap 'trap - INT TERM EXIT; kill 0' INT TERM EXIT
wait
