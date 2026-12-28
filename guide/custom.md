# Custom folder

Your own files are in `/var/lib/pxechamp/custom/`:

| folder | |
|---|---|
| `isos/` | [ISOs](#your-own-iso) |
| `image-plugins/` | [images of your own](#your-own-images) |
| `uefi-shell/` | files for [firmware updates](#firmware-updates) |

## Your own ISO

Drop an ISO on the page **Images**, or copy it into `custom/isos/`. **Add image** also takes the link of an ISO. PXEChamp says
whether it can start and how much RAM it needs, and puts it into the boot menu. An ISO without Linux, such as a BIOS update,
starts like a CD. It does not start? Try more RAM, or take the system from **Add image**. **Remove** deletes the file.

## Your own images

Your own kernel in the boot menu:

1. Make a folder like `custom/image-plugins/my-linux/` and put your kernel and initrd into it.
2. Write the file `entry.yaml` beside them:

```yaml
name: My Linux
category: tools
boot:
  kernel: vmlinuz
  initrd: [initrd.img]
  cmdline: ip=dhcp quiet
```

3. Add it on the page **Images**, **Add image**. Is something wrong with it, you see the line there.

Everybody in your network can load the files that `entry.yaml` names.

A `resolve.js` downloads the image and keeps it current. The folders `tinycore` and `talos` are examples to copy. An AI agent can write
both files for you, with the [skill](skill.md). `pxechamp check my-linux` finds faults.

Delete the folder, and the image and its download are gone.

Do you build the image with a script of your own? Then leave `resolve.js` out: it cannot start programs. Let cron or a systemd timer
copy the files there, PXEChamp needs no restart. Rename them last, so that no machine loads half a file:

```sh
cd /var/lib/pxechamp/custom/image-plugins/my-linux
cp ~/build/vmlinuz .new && mv .new vmlinuz
```

### What resolve() gives back

The newest version and its files. PXEChamp downloads them when the version is a new one.

| | |
|---|---|
| `version` | shown in the boot menu |
| `files` | the list of files, each with its `url` |
| `name` | of a file, when not the end of its `url` |
| `sha256` | the checksum of a file |
| `sumsUrl` | or the address of a list of checksums |
| `cmdline` | options for the kernel that change with the version |

These functions help to find them:

| | |
|---|---|
| `http.get(url)` | the text there |
| `http.json(url)` | the JSON there |
| `github.latest("owner/repo", "iso$")` | the newest release and its first file whose name fits: `version`, `url`, `name`, `sha256` |
| `html.select(text, "a")` | the links in a web page, each with `attr("href")` and `text()` |
| `log(text)` | writes a line into the log of the server |

The [skill](skill.md) has all the others.

Does the server want a login? Write it into the address: `https://user:password@example.org/file`. PXEChamp does not show it in
its log, and gives it to no other server.

### Not a Linux

For a Windows PE of your own, put its `boot.wim` beside this `entry.yaml`. You need no wimboot and no BCD.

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

An EFI program needs `arch: [efi]` and `script: chain {{.URL}}/tool.efi || goto failed`.

## Firmware updates

Open **UEFI Shell** at the end of the page **Images** and drop the flash tool and the firmware there. Or copy them into
`custom/uefi-shell/`, without folders and without spaces in the names. A `.zip`, `.tar`, `.tar.gz` or `.tgz` has a button **Unpack**. Pick **UEFI Shell** in the boot menu and start the tool:

```text
Shell> fs0:
FS0:\> AfuEfix64.efi BIOS.F39 /P
```

- Wrong drive? `map -r` lists them all, yours has `http://` in it.
- Added a file while the shell was open? Type `exit` and start the shell again.
- You cannot write to `fs0:`. If the tool has to, copy it to a USB stick first: `cp AfuEfix64.efi fs2:\`.
- A flash tool for DOS? Put it on a USB stick with FAT and start **FreeDOS** on a machine with BIOS. Plug the stick in before. Your
  disks and the stick are `C:`, `D:` and so on. The red error about the CD-ROM does not matter.
- A `startup.nsh` runs by itself on every machine that opens the shell.
