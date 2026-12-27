#!/bin/sh
# Builds watcher/pxechamp-screen.exe.gz, which is in git, from this directory. Needs only Go.
set -e
cd "$(dirname "$0")"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -buildvcs=false -ldflags '-s -w -H windowsgui -buildid=' -o ../pxechamp-screen.exe .
gzip -9nf ../pxechamp-screen.exe
ls -l ../pxechamp-screen.exe.gz
