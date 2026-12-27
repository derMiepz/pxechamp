# Development

## Build

Needs Go and Node (npm).

```text
scripts/build.sh
```

builds the web UI and the binary into `build/pxechamp`.
`scripts/build.sh all` builds `build/pxechamp-linux-amd64` and `build/pxechamp-linux-arm64` instead.

## Run

```text
sudo build/pxechamp serve
```

serves on the interface of the default route and on port 7930, and keeps its data in `/var/lib/pxechamp`.
The log has a link to set the password of the web UI.

## Where things are

The program is in `internal/server`, the parts that stand for themselves beside it in `internal`. `embed.go` lists the files that
are inside the program: `entries` with the images, `web` with the web UI, and so on. `guide` is the guide.

## Test and more

- `go test ./...` runs the unit tests.
- `go test -tags e2e ./e2e` boots BIOS and UEFI clients in QEMU on an
  isolated test network (needs sudo, KVM, qemu, ovmf, dnsmasq and zbar-tools).
- `TAGS=dev scripts/build.sh` builds a dev binary: admin password `dev`,
  no PXE unless `--interface` is given, and a dev page in the web UI.
- `ipxe/build.sh` rebuilds the iPXE binaries (Docker).
- `scripts/demo.sh` builds a demo of the web UI as static files, see [web/demo](web/demo/README.md).
- `scripts/keyboards.py` makes the table of what each key types in the
  keyboard layouts anew, for the button **Paste** (needs libxkbcommon0 and xkb-data).
- `scripts/oui.sh` makes the list of the makers of network cards anew, from a
  Debian package (see `internal/oui/README.md`).
- `go run ./tools/licences` lists the Go modules and their licences anew, after a change of `go.mod`.
