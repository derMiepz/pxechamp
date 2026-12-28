# Custom folder

Your own files are in `/var/lib/pxechamp/custom/`:

| folder | |
|---|---|
| `isos/` | [ISOs](#your-own-iso) |
| `image-plugins/` | [images of your own](#your-own-images) |
| `uefi-shell/`, `freedos/` | files for [firmware updates](#firmware-updates) |

## Your own ISO

Drop an ISO on the page **Images**, or copy it into `custom/isos/`. **Add image** also takes the link of an ISO. PXEChamp says
whether it can start and how much RAM it needs, and puts it into the boot menu. An ISO without Linux, such as a BIOS update,
starts like a CD. It does not start? Try more RAM, or take the system from **Add image**. **Delete** deletes the file.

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

A `resolve.js` downloads the image and keeps it current. The folders `tinycore`, `talos` and `winpe` are examples to copy. An AI agent can write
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

### A Windows PE

The folder `winpe` is an example. It needs only your `boot.wim`, no wimboot and no BCD:

1. Install the [Windows ADK and its WinPE add-on](https://learn.microsoft.com/en-us/windows-hardware/get-started/adk-install) on any Windows.
2. Open **Deployment and Imaging Tools Environment** as administrator and type `copype amd64 C:\WinPE`.
3. Copy `C:\WinPE\media\sources\boot.wim` into `custom/image-plugins/winpe/`. PXEChamp needs no restart.
4. Add **My WinPE** on the page **Images**.

To start a tool of your own in it, do this before step 3, and write `mytool.exe` below `wpeinit` in `startnet.cmd`:

```bat
Dism /Mount-Image /ImageFile:"C:\WinPE\media\sources\boot.wim" /index:1 /MountDir:"C:\WinPE\mount"
copy mytool.exe C:\WinPE\mount\Windows\System32
notepad C:\WinPE\mount\Windows\System32\startnet.cmd
Dism /Unmount-Image /MountDir:"C:\WinPE\mount" /commit
```

The drivers on the page **Windows** are only for Windows Setup. A driver for your Windows PE goes in there, too:
`Dism /Add-Driver /Image:"C:\WinPE\mount" /Driver:"C:\driver\driver.inf"`

It starts with BIOS and UEFI, and Secure Boot can stay on. 4 GB of RAM are enough.

Do you build it anew again and again? Put `boot.wim`, `version.txt` and `sha256sum.txt` on a web server, and this `resolve.js` beside
`entry.yaml` in place of `boot.wim`:

```js
function resolve() {
  const base = "https://files.example.org/winpe/";
  return {
    version: http.get(base + "version.txt").trim(),
    files: [{ url: base + "boot.wim", sumsUrl: base + "sha256sum.txt" }],
  };
}
```

PXEChamp loads `boot.wim` when there is another version in `version.txt`. A machine that is loading the old one still gets all of it.

### Not a Linux

An EFI program needs `arch: [efi]` and `script: chain {{.URL}}/tool.efi || goto failed` in place of `boot`.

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
- A flash tool for DOS? Open **FreeDOS** below **UEFI Shell**, click **Add FreeDOS** and drop the tool there. Start FreeDOS on a machine
  with BIOS: you are in the drive with your files, 100 MB at most. A restart deletes what you write there. The disks of the machine are `D:`, `E:` and so on.
- A `startup.nsh` runs by itself on every machine that opens the shell.
