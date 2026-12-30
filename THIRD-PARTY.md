# Third-party software in PXEChamp

PXEChamp's own code is licensed under the GNU General Public License, version 3
only (GPL-3.0-only, `LICENSE`). This file lists what else is in its binary: the Go
modules and the web UI are part of the program, the rest are separate programs and data.

PXEChamp only stores the separate programs and sends them to the machines that
boot. They are not linked with it, and each keeps its own licence: putting them
next to PXEChamp is mere aggregation (GPL version 2 section 2, version 3
section 5).

The images in the menu, with their kernels, are not part of PXEChamp: each
installation downloads them from their projects, under their licences.

## Programs for the machines that boot

| Program | Version | Licence | Source |
|---|---|---|---|
| iPXE, our build with patches (`ipxe/bin/`) | v2.0.0 | GPL-2.0-or-later | [tag v2.0.0](https://github.com/ipxe/ipxe/tree/v2.0.0), with the patches, `src/` and `config/` in `ipxe/` |
| iPXE, signed by its project (`ipxe/signed/snponly-signed.efi`) | v2.0.0 | GPL-2.0-or-later | [tag v2.0.0](https://github.com/ipxe/ipxe/tree/v2.0.0) |
| shim and MokManager, signed (`ipxe/signed/`) | ipxe-16.1 | BSD-2-Clause; in them OpenSSL 1.0.2k (OpenSSL and SSLeay licences) and gnu-efi (BSD) | [tag ipxe-16.1](https://github.com/ipxe/shim/tree/ipxe-16.1) |
| wimboot (`windows/`) | v2.9.0 | GPL-2.0-or-later | [tag v2.9.0](https://github.com/ipxe/wimboot/tree/v2.9.0) |
| UEFI Shell (`entries/uefi-shell/`) | 26H2, edk2-stable202608 | BSD-2-Clause-Patent | [pbatard/UEFI-Shell](https://github.com/pbatard/UEFI-Shell), [EDK II](https://github.com/tianocore/edk2) |
| GRUB (`entries/start-system/`): our own image of its modules, and the one signed by Debian | Debian 2.14-5 | GPL-3.0-or-later | [Debian source package](https://sources.debian.org/src/grub2/), with `scripts/start-system.patch` |
| shim, signed, for that GRUB (in `entries/start-system/secure.img`) | Debian 16.1-2 | BSD-2-Clause; in it OpenSSL and gnu-efi as above | [Debian source package](https://sources.debian.org/src/shim/) |
| dropbear, built by `watcher/dropbear.sh` (`watcher/dropbear`) | Debian 2025.89-1~deb13u2 | MIT (parts BSD, public domain), with musl 1.2.5 (MIT, Debian 1.2.5-3.1~deb13u1) | [Debian source package](https://sources.debian.org/src/dropbear/) |
| Our program for the screen of Linux (`watcher/pxechamp-screen`) | – | GPL-3.0-only, with musl 1.2.5 (MIT); in it the helper `egl.c`, which uses the glibc and Mesa of the machine and has the startup code of glibc and GCC from CentOS 7 (manylinux2014) in it | `watcher/*.c` |
| Our program for the screen of Windows Setup (`watcher/pxechamp-screen.exe.gz`) | – | GPL-3.0-only, with the Go runtime, golang.org/x/crypto and golang.org/x/sys (BSD-3-Clause, see [Go modules](#go-modules)) | `watcher/windows/`, `internal/pack/` |
| The small Linux of Quick install (`entries/quick-install/initrd.img`) | see below | see below | Debian |

Our patches of iPXE are under the licence of the files they change, our
`remotecon.c` is GPL-2.0-or-later. Checksums and how the files are made or
fetched: `ipxe/README.md`, `windows/README.md`, `entries/uefi-shell/README.md`,
`entries/start-system/README.md`.

`scripts/sources.sh DIR` collects the sources of all these programs, at exactly these versions, and their
licence texts: `THIRD-PARTY-PROGRAMS.txt`. Run it after every change of one of them, `go test ./...` fails until then. `scripts/sources-check.sh DIR` builds ours from them and compares.

This product includes software developed by the OpenSSL Project for use in the
OpenSSL Toolkit (http://www.openssl.org/), cryptographic software written by
Eric Young (eay@cryptsoft.com) and software written by Tim Hudson
(tjh@cryptsoft.com). It is in the shim and in MokManager.

## The small Linux of Quick install

`installer/build.sh` makes it from unchanged packages of Debian 13 (`firmware-realtek` from its backports) and the released program gum;
`installer/pack` says what goes in, `installer/packages.txt` has the exact
versions (with some packages that only the build needs). Their sources are on
https://snapshot.debian.org at the time stamp `SNAPSHOT` in `installer/build.sh`.
The kernel and its modules are not in it: PXEChamp downloads them from Debian.

When `installer/pack` takes another program, change these tables. In the
container of the build, `ldd` shows the libraries, `dpkg -S FILE` the package and
`/usr/share/doc/PACKAGE/copyright` the licence.

| Program | Debian source package | Licence |
|---|---|---|
| busybox | busybox | GPL-2.0-only |
| qemu-img | qemu | GPL-2.0-only (parts under compatible licences) |
| lsblk, lscpu, blkid, wipefs | util-linux | GPL-2.0-or-later (parts LGPL, BSD) |
| setfattr | attr | GPL-2.0-or-later |
| dmidecode | dmidecode | GPL-2.0-or-later |
| the names of the PCI devices (`pci.ids`, without the subsystems) | pci.ids | GPL-2.0-or-later or BSD-3-Clause |
| ipconfig, with klibc | klibc | GPL-2.0 and BSD |
| gum v2.0.2, not from Debian: the [release](https://github.com/charmbracelet/gum/releases/tag/v2.0.2) of its project, checksum in `installer/Dockerfile` | none | MIT; the Go modules in it (`go version -m gum`) MIT, seven BSD-3-Clause |

| Libraries of these programs (Debian source packages) | Licence |
|---|---|
| glibc, glib2.0, libaio, gnutls28, libtasn1-6, numactl, systemd (libudev), util-linux (libblkid, libmount, libsmartcols) | LGPL, version 2 or 2.1, most "or later" |
| gmp, nettle, libunistring, libidn2 | LGPL-3.0-or-later or GPL-2.0-or-later |
| gcc-14 (libatomic) | GPL-3.0-or-later with the GCC Runtime Library Exception |
| libcap2 | BSD-3-Clause or GPL-2.0-only |
| libzstd | BSD-3-Clause or GPL-2.0-only |
| liburing | MIT or LGPL-2.1-or-later |
| libffi, ncurses (libtinfo) | MIT |
| p11-kit, pcre2 | BSD-3-Clause |
| zlib | Zlib |
| libselinux | public domain |

| Data in it | Debian source package | Licence |
|---|---|---|
| Firmware of network cards: `bnx2`, `bnx2x`, `tigon` (Broadcom), `rtl_nic` (Realtek) | firmware-nonfree | not free software: may be passed on unchanged, with its notice |
| Keymaps, made from the XKB layouts, and their names | xkeyboard-config | MIT |
| Names of the time zones | tzdata | public domain |

## The web UI

The scripts and styles in `web/build` contain npm packages, all under the MIT
licence but Lucide (`@lucide/svelte`, ISC) and the fonts Geist, Geist Mono and Fredoka
(`@fontsource-variable/geist`, `geist-mono` and `fredoka`, SIL Open Font License 1.1). The components in
`web/src/lib/components/ui` are from shadcn-svelte (MIT), some of them changed.
`web/package-lock.json` has the versions. The editor of the post-install scripts is CodeMirror
(`@codemirror/*`, `@lezer/*`), `js-yaml` finds the line where their YAML breaks (both MIT). The boot menu, the text screen of
Linux and the console in it are shown by xterm.js (`@xterm/xterm`, `@xterm/addon-fit`, MIT).
The keyboard layouts of the button Paste (`web/src/lib/keyboards.js`) are read from xkeyboard-config 2.42 (MIT).
The API reference is Scalar (`@scalar/api-reference`, MIT), one finished script with its own packages in it: most
under the MIT licence, the others under Apache-2.0, BSD, 0BSD or ISC.

A running PXEChamp has all licence texts, with this file, at `http://SERVER:7930/THIRD-PARTY.txt`; Settings links to it.

The build writes the list of these packages with versions and licence texts to
`web/build/THIRD-PARTY-WEB.md`; a running PXEChamp has it at
`http://SERVER:7930/THIRD-PARTY-WEB.md`. Vite finds the packages in the scripts by
itself, the others are named in `web/licences.js`, which also follows the packages of Scalar:
add a package there that only brings styles or a font. `marked` (MIT) makes the pages of the guide at build time
and is not in the UI.

The font Mask Dots (`mask-dots.otf`, a dot for hidden passwords), the logo of
PXEChamp, the splash pictures, Pixie on the loading screen and the cats of the theme Cats are ours; the pictures show
text in Geist.

The sounds of these cats (`web/src/lib/cats/`), both CC0, cut and made quieter: `purr.mp3` from
[Cat purring](https://freesound.org/s/262955/) by pickleparade, `meow.mp3` from
[Cat Purr & Meow](https://opengameart.org/content/cat-purr-meow) by Kerzoven.

### Logos of the images

They belong to their projects, which have nothing to do with PXEChamp. The pictures are from
[Simple Icons](https://github.com/simple-icons/simple-icons/tree/16.41.0), in one colour. All other icons are from Lucide.

| Logo | Owner and terms |
|---|---|
| Debian | Copyright (c) 1999 Software in the Public Interest, Inc., [CC BY-SA 3.0](https://creativecommons.org/licenses/by-sa/3.0/) |
| openSUSE | the openSUSE project, [CC BY-SA 3.0](https://creativecommons.org/licenses/by-sa/3.0/), a trademark of SUSE LLC |
| EndeavourOS | the EndeavourOS project, GPL version 3 |
| Tails | the Tails project, GPL version 3 or later |
| Parrot Security | Parrot Security, GPL version 3 or later |
| Omarchy | the Omarchy project, MIT licence |
| CachyOS | the CachyOS project, GPL version 2 or later according to Wikimedia Commons |
| Linux Mint | the Linux Mint project, which allows to show it for Linux Mint |

`web/README.md` in the source has the links to the rules of each project.

## Data

| What | Where | Terms |
|---|---|---|
| Makers of network cards, from the public listing of the IEEE (Debian package ieee-data 20260625) | `internal/oui/oui.txt.gz` | the IEEE "does not assert any copyright" in it |
| Microsoft Root Certificate Authority 2011, as Microsoft publishes it | `windows/microsoft-root-2011.pem` | a public certificate; we know of no licence text for it |
| Time zones of Windows by their usual names, from windowsZones.xml of the Unicode CLDR 48 | `windows/zones` | Unicode-3.0 |

## Go modules

Their licences, MIT, BSD and Apache-2.0, may all go together with GPL version 3.
The licence texts are in `THIRD-PARTY-GO.txt`. Their sources are on the Go module
proxy at these versions.

`go run ./tools/licences` makes the table and `THIRD-PARTY-GO.txt`. Run it after every
change of `go.mod`; `go test ./...` fails until then. It stops at a licence that it
does not know.

<!-- go-modules: made by go run ./tools/licences, do not edit -->

| Module | Version | Licence |
|---|---|---|
| std | go1.27.5 | BSD-3-Clause |
| github.com/softwarity/smbserver | 0.1.2, changed: internal/smb | Apache-2.0 |
| github.com/GehirnInc/crypt | v0.0.0-20230320061759-8cc1b52080c5 | BSD-2-Clause |
| github.com/ProtonMail/go-crypto | v1.5.2 | BSD-3-Clause |
| github.com/PuerkitoBio/goquery | v1.14.0 | BSD-3-Clause |
| github.com/andybalholm/cascadia | v1.3.5 | BSD-2-Clause |
| github.com/cloudflare/circl | v1.6.3 | BSD-3-Clause |
| github.com/diskfs/go-diskfs | v1.9.6 | MIT |
| github.com/djherbis/times | v1.6.0 | MIT |
| github.com/dlclark/regexp2/v2 | v2.11.0 | MIT |
| github.com/dop251/goja | v0.0.0-20261220122146-9812e7653544 | MIT |
| github.com/dustin/go-humanize | v1.1.0 | MIT |
| github.com/foxboron/go-uefi | v0.0.0-20261004203234-c7f1f57bdc6e | MIT |
| github.com/go-sourcemap/sourcemap | v2.1.3+incompatible | BSD-2-Clause |
| github.com/google/pprof | v0.0.0-20261016150608-1facf8f91b50 | Apache-2.0 |
| github.com/google/uuid | v1.6.0 | BSD-3-Clause |
| github.com/insomniacslk/dhcp | v0.0.0-20261014062924-c6bb46ad3f3a | BSD-3-Clause |
| github.com/josharian/native | v1.1.0 | MIT |
| github.com/klauspost/compress | v1.20.3 | Apache-2.0 AND MIT AND BSD-3-Clause |
| github.com/pierrec/lz4/v4 | v4.1.26 | BSD-3-Clause |
| github.com/pin/tftp/v3 | v3.2.0 | MIT |
| github.com/pkg/errors | v0.9.1 | BSD-2-Clause |
| github.com/remyoudompheng/bigfft | v0.0.0-20230129092748-24d4a6f8daec | BSD-3-Clause |
| github.com/spf13/afero | v1.9.3 | Apache-2.0 |
| github.com/u-root/uio | v0.0.0-20230305220412-3e8cd9d6bf63 | BSD-3-Clause |
| github.com/ulikunitz/xz | v0.5.18 | BSD-3-Clause |
| go.yaml.in/yaml/v3 | v3.0.6 | Apache-2.0 AND MIT |
| golang.org/x/crypto | v0.62.0 | BSD-3-Clause |
| golang.org/x/mod | v0.44.0 | BSD-3-Clause |
| golang.org/x/net | v0.65.0 | BSD-3-Clause |
| golang.org/x/sys | v0.51.0 | BSD-3-Clause |
| golang.org/x/term | v0.49.0 | BSD-3-Clause |
| golang.org/x/text | v0.45.0 | BSD-3-Clause |
| modernc.org/libc | v1.80.1 | BSD-3-Clause |
| modernc.org/mathutil | v1.7.1 | BSD-3-Clause |
| modernc.org/memory | v1.12.1 | BSD-3-Clause |
| modernc.org/sqlite | v1.64.0 | BSD-3-Clause |
| rsc.io/qr | v0.2.0 | BSD-3-Clause |

<!-- end go-modules -->

SQLite, which `modernc.org/sqlite` contains translated to Go, is in the public domain.

## Open points

- **LZMS** (`internal/wim/lzms.go`): Microsoft does not document this format. The only
  public description we found is the source of [wimlib](https://wimlib.net), Copyright
  Eric Biggers, under GPL-3.0-or-later, its library also under LGPL-2.1-or-later. Our
  code was written without opening that source and no code was copied knowingly, but
  it was no clean-room work. Should a part of it count as derived from wimlib, the
  licence of PXEChamp allows that; the credit to wimlib is here and in the file.
- **Logo of openSUSE**: CC BY-SA 3.0. Only version 4.0 of that licence is declared
  compatible with GPL version 3. We see the logo as a picture next to the program, not
  a part of its code, but it is built into the same script. Decided: it stays.
- **Logo of Linux Mint**: the project allows to show it, without a free licence. Decided:
  it stays.
- **Logo of CachyOS**: only Wikimedia Commons names a licence, GPL-2.0-or-later; we
  found no word of the project itself.
- **Firmware** in the initrd of Quick install is not free software. It is data for the
  network card, not linked with anything, and its licences allow to pass it on.
- **Licence texts**: the initrd has none in it, and those of iPXE, wimboot, the shim and
  the UEFI Shell are not in these files. They are in `THIRD-PARTY-PROGRAMS.txt`.
