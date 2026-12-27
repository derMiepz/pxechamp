# watcher

What the web UI needs to show the screen of a booting Linux (`linuxscreen.go`). Two static programs for
amd64, which are in git and in the binary of PXEChamp:

| File | What | Made by |
|---|---|---|
| `pxechamp-screen` | our program, `watcher.c`, `picture.c`, `jpeg.c`, `monitor.c`, and in it the helper `egl.c` | `build.sh` |
| `dropbear` | the SSH server dropbear, the Debian source package in `VERSION`, only public keys and no forwarding | `dropbear.sh` |

`pxechamp-screen.exe.gz` is the same for Windows Setup: `windows/`, made by `windows/build.sh`, which needs only Go.
It is written in Go because it has to be the SSH server itself there: dropbear does not run on Windows.

Both need `musl-tools` (they contain musl), `build.sh` also Docker, `dropbear.sh` also `dpkg-dev`. Run `dropbear.sh` again when Debian
fixes a security hole in dropbear.

How it works is at the top of `watcher.c`. What the machine gets at `/client/watcher` is one file: our
program, dropbear, the public key of PXEChamp, and
256 bytes with the address of PXEChamp and the token of this boot.

Test: `go test -tags e2e ./e2e -run 'TestLinuxScreen|TestLinuxShell|TestWindowsScreen'`.
