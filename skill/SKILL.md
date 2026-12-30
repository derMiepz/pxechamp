---
name: pxechamp
description: Write, change and test images of your own for PXEChamp, the network boot server - a folder with entry.yaml and resolve.js in custom/image-plugins. Use it to add a Linux, a Windows PE, an installer or a tool to the boot menu, to boot an own kernel and initrd over the network, to keep such an image current, or when Add image or pxechamp check shows a fault in one. Trigger words - pxechamp, PXE, network boot, boot menu, image plugin, entry.yaml, resolve.js, own kernel, initrd, WinPE, wimboot, iPXE script.
---

# Images of your own for PXEChamp

An image is a folder in `DATA/custom/image-plugins/`. DATA is `/var/lib/pxechamp`, or what `--data` says. The name of the
folder is the ID: small letters, digits and `-`, and no ID of a built-in image.

| file | |
|---|---|
| `entry.yaml` | the name and how it starts |
| `resolve.js` | finds the newest version. Only for an image with a download |
| others | files of your own: a kernel, an initrd, an answer file |

PXEChamp sees a new or changed folder within seconds, without a restart. Writing there needs root. The files have to be readable
for the user `pxechamp`. No links out of the folder.

## Test it

1. `pxechamp check ID`, or `pxechamp check ./ID/` for a folder that is elsewhere, finds faults, with file and line, and shows the newest version and the lines for the boot menu. It changes
   nothing and downloads no image, so it can't see a wrong path in `extract` or `boot`: step 2 does.
2. `sudo pxechamp update ID` puts the image into the boot menu and downloads it. Again after each change of `extract` or `boot`: it
   takes the files anew, also when the version is the same.
3. `curl -s http://SERVER:7930/boot.ipxe` has a section `:ID`. Get each address in it once with `curl -fI`.
4. Boot a machine: the user picks the image in the boot menu, or sets it as **Next boot** on the page **Machines**. The log of
   the machine there shows which files it got. A test machine is best: an installer can erase disks. Ask the user before a
   machine starts or restarts.

"Boot failed" or a kernel panic is often too little RAM: the initrd is unpacked there, and a live system loads its squashfs there,
too. Test BIOS and UEFI, or name only
one in `arch`.

## Your own kernel, without a download

`entry.yaml`, with `vmlinuz` and `initrd.img` beside it:

```yaml
name: My Linux
category: tools
arch: [bios, efi]
boot:
  kernel: vmlinuz
  initrd: [initrd.img]
  cmdline: ip=dhcp quiet
```

Machines get only files that `entry.yaml` names, without a login: no secrets in them. `{{.URL}}/ks.cfg` in `cmdline` or
`script` names a file, `{{.URL}}/seed/` all files in that folder.

## Not a Linux

`script` starts everything that iPXE can start. A Windows PE needs only its `boot.wim`, beside this `entry.yaml`:

```yaml
name: My WinPE
category: tools
tags: [windows]
arch: [bios, efi]
secure_boot: true
script: |
  kernel ${server}/client/wimboot || goto failed
  initrd {{.URL}}/boot.wim boot.wim || goto failed
  boot || goto failed
```

wimboot is in PXEChamp and takes BCD, `boot.sdi` and the boot manager out of `boot.wim`. A BCD of your own is one more line before
`boot`: `initrd {{.URL}}/BCD BCD || goto failed`. Every other file loaded like that is in `X:\Windows\System32`. Files on the medium
outside of `boot.wim` are not there.

An EFI program: `arch: [efi]` and `script: chain {{.URL}}/tool.efi || goto failed`. When it ends, the boot menu is back.
`secure_boot: true` only when Microsoft has signed it.

## With a download that stays current

The example tinycore. `entry.yaml`:

```yaml
{{tinycore/entry.yaml}}```

`resolve.js`:

```js
{{tinycore/resolve.js}}```

## A live system from an ISO

See what is in the ISO with `bsdtar -tf` or `7z l`, and take the kernel arguments from its boot menu (`grub.cfg`, `isolinux.cfg`).
`{{.URL}}` has the downloaded files, too, each at its path in the ISO:

```yaml
name: My Live
category: rescue
extract: [live/vmlinuz, live/initrd.img, live/filesystem.squashfs]
boot:
  kernel: live/vmlinuz
  initrd: [live/initrd.img]
  cmdline: boot=live fetch={{.URL}}/live/filesystem.squashfs
```

How the initrd loads its system depends on the distribution: `fetch=` is live-boot (Debian), dracut (Fedora) takes
`root=live:{{.URL}}/FILE ip=dhcp`. PXEChamp adds no `ip=dhcp`: write it when the initrd needs the network and does not ask for an
address by itself.

## entry.yaml

| field | |
|---|---|
| `name` | in the boot menu. The version comes behind it by itself |
| `sort` | its place in the category, when not by name |
| `category` | `install`, `rescue`, `security` or `tools` |
| `tags` | `linux`, `bsd`, `windows`, `desktop`, `server`, `live` |
| `arch` | `bios`, `efi` or both |
| `note` | what to know before it is added, like `needs 4 GB of RAM`. Not Secure Boot: the web UI says that by itself |
| `login` | user and password of the system that starts |
| `size` | bytes of a big download, about. Shown before it is added |
| `boot` | `kernel`, `initrd`, `cmdline`. An initrd is a file, or `{file: a.iso, as: /a.iso, mode: 644}`: put at that path in the initramfs |
| `script` | iPXE commands instead of `boot`. `{{.URL}}` is the address of the files, `${server}` that of PXEChamp. End each line that can fail with `\|\| goto failed` |
| `extract` | the files to take out of a downloaded ISO, zip or tar: `[boot/vmlinuz, live/**]`. They keep their paths |
| `rename` | `{pattern: name}`, before `extract` picks |
| `keep_download` | keep the download, too, under this name |
| `cut` | the folder at the end of the kept ISO that machines do not need |
| `uses` | the ID of a built-in image: boot its files, without a `resolve.js` |
| `options` | more ways to start it: a list of `name`, `args` (kernel arguments), `default`. With `file` and `size` it is a system to pick in the web UI |
| `variants` | each download is a way to start it, like `Linux` for "Linux 6.18". `resolve.js` returns `variant` for each file |
| `keys` | the armored OpenPGP keys of the maker, files beside `entry.yaml`: `[maker.asc]`. For `sigUrl` and `http.signed` |
| `shim` | the signed shim of the distribution, for Secure Boot |
| `secure_boot` | `true`: it starts with Secure Boot on without a shim |
| `screen` | `yes`, `graphical` or `no`: the web UI can show the screen of this Linux. Leave it out until you have seen that it works |
| `screen_args` | kernel arguments that it needs for that |
| `screen_net` | `true`: this Linux has no network by itself |
| `forbidden_args` | kernel arguments that nobody may add |
| `modules` | the name of an archive made of the `*.udeb` files in the download |
| `windows` | `true`: the download is a Windows ISO |
| `freebsd` | `true`: the download is a FreeBSD ISO that loads itself |
| `tinkeros` | `true`: `tinkeros.iso` is TinkerOS for memdisk and gets the Doom in `doom.tar.gz` |

## resolve.js

JavaScript without modules, 30 seconds at most. `resolve()` returns `{version, url}`, or `{version, files: [{url}, ...]}` for
several files. PXEChamp downloads only when `version` is new.

| field | |
|---|---|
| `version` | letters, digits and `._+~-` |
| `cmdline` | kernel arguments that change with the version |
| `files` | the list of files |
| `url` | http or https, with a login as `https://user:password@host/file`. `http.get` and the others take one, too |
| `name` | of the file, when not the end of `url` |
| `sha256`, `sha512` | the checksum |
| `sumsUrl` | a list of SHA-256 or SHA-512 checksums with a line for `name` |
| `sigUrl` | the OpenPGP signature of `sumsUrl`, or of the file when there is no `sumsUrl`. Needs `keys` |
| `narSha256` | of an archive of Nix |
| `member` | the file is a Debian package: keep only what this pattern finds in it |
| `variant` | the name of this variant |

Take a signature when the maker has one, else a checksum, else https alone. Get a key from two places that do not depend on
each other. Do not download from a site whose robots.txt or terms forbid it.

| function | |
|---|---|
| `http.get(url, sha256)` | the text there. `sha256` is optional |
| `http.json(url, body)` | the JSON there. With `body` it is a POST |
| `http.location(url)` | where the redirects lead |
| `http.signed(url, sigUrl)` | the text, when one of the `keys` of `entry.yaml` has signed it with OpenPGP. With `""` for `sigUrl` the signature is in the text |
| `http.signed(url, sigUrl, keys)` | the same for signify and minisign, `keys` is a list of base64 |
| `page.match(url, re)` | the first match of a regular expression of Go in the page: `m[0]` is all of it, `m[1]` the first group, `m.name` is `(?P<name>...)` |
| `html.select(text, css)` | the elements, each with `attr(name)` and `text()` |
| `github.latest(repo, re)` | the newest release and its first file that matches: `version`, `url`, `name`, `sha256` |
| `semver.max(list)` | the newest version |
| `semver.sort(list)` | the oldest first |
| `cab.first(url, sha256)` | the text of the first file in a cabinet, `sha256` in base64 |
| `nix.narinfo(url, key)` | what a cache of Nix says about an archive, signed with `key`: `url`, `sha256`, `narSha256` |
| `log(text)` | a line for the log of the server |

An error thrown in `resolve()` keeps the installed version, and the page **Images** shows it.

A second address, for when the first one answers with an error (the 30 seconds are for both together):

```js
let page;
try {
  page = http.get("https://example.org/latest");
} catch (e) {
  log("example.org:", e);
  page = http.get("https://mirror.example.net/latest");
}
```
