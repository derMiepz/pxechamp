#!/bin/sh
# Builds the demo of the web UI into ./build/demo: static files, no server. DEMO_BASE is the path below which they
# will be, /pxechamp/demo at first. Needs Go and Node (npm).

set -e
cd "$(dirname "$0")/.." # repo root

rm -rf build/demo
mkdir -p build/demo
export DEMO_STATE="$PWD/build/demo-state.json"
go test -count=1 -run '^TestDemoState$' ./internal/server >/dev/null
(cd web && npm ci --no-audit --no-fund && npx vite build --mode demo)
rm "$DEMO_STATE"
du -sh build/demo
