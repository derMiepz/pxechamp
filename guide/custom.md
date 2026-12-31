# Custom

Your own files are in `/var/lib/pxechamp/custom/`.

- **Your own ISO:** drop the file, and it is in the boot menu. It stays as it is.
- **Image plugin:** for a system that is not under **Add image**, like another Linux or your own Windows PE. A folder with its
  files and a small text file that says how to start it. It can also download new versions by itself.
- **Theme:** a CSS file with your colors for the web UI.

## Your own ISO

Drop an ISO on the page **Images**, or copy it into `custom/isos/`. **Add image** also takes the link of an ISO.

## Image plugins

This puts a small Linux into the boot menu:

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

Delete the folder, and the image and its download are gone.

Do you build the files yourself? Copy them there, PXEChamp needs no restart. Rename them last, so that no machine loads half a file:

```sh
cd /var/lib/pxechamp/custom/image-plugins/my-linux
cp ~/build/vmlinuz .new && mv .new vmlinuz
```

### Always the newest version

A `resolve.js` beside `entry.yaml` returns the newest version and its files. PXEChamp downloads them when the version is a new one.
The folders `tinycore` and `talos` are examples to copy.

The [skill](skill.md) lists all fields and functions, and an AI agent can write both files with it.

### Check your plugin

Write it in any folder and check it there:

```sh
pxechamp check --watch ./my-linux/
```

At each save it says `all fine`, or the file and the line with the fault. What `resolve.js` prints with `log()` is there, too.
Then copy the folder into `custom/image-plugins/`.

### Windows PE

It needs only your `boot.wim`, no wimboot and no BCD:

1. Install the [Windows ADK and its WinPE add-on](https://learn.microsoft.com/en-us/windows-hardware/get-started/adk-install) on any Windows.
2. Open **Deployment and Imaging Tools Environment** as administrator and type `copype amd64 C:\WinPE`.
3. Copy `C:\WinPE\media\sources\boot.wim` into `custom/image-plugins/winpe.example/` and rename that folder to `winpe`.
4. Add **My WinPE** on the page **Images**.

The drivers on the page **Windows** are only for Windows Setup. Add yours to `boot.wim` with `Dism /Add-Driver`.

Do you build it again and again? Put `boot.wim`, `version.txt` and `sha256sum.txt` on a web server, write its address into
[`resolve.js.example`](https://github.com/wubbl0rz/pxechamp/blob/master/plugins/winpe.example/resolve.js.example) in that folder and rename it
to `resolve.js`. PXEChamp then downloads each new version.

## Firmware updates

Open **UEFI Shell** at the end of the page **Images** and drop the flash tool and the firmware there. Pick **UEFI Shell** in the
boot menu and start the tool:

```text
Shell> fs0:
FS0:\> AfuEfix64.efi BIOS.F39 /P
```

- Added a file while the shell was open? Type `exit` and start the shell again.
- You cannot write to `fs0:`. If the tool has to, copy it to a USB stick first: `cp AfuEfix64.efi fs2:\`.
- A flash tool for DOS? Drop it under **FreeDOS**, below **UEFI Shell**, and start FreeDOS on a machine with BIOS. Your files are
  there, 100 MB at most. The disks of the machine are `D:`, `E:` and so on.

## Themes

Put a CSS file into `custom/themes/`. It is in **Settings**, **Theme**, with the name of the file. This one could be `Ocean.css`:

```css
:root {
  --background: #e8f1f5;
  --foreground: #10242e;
  --card: #ffffff;
  --card-foreground: #10242e;
  --popover: #ffffff;
  --popover-foreground: #10242e;
  --primary: #00607a;
  --primary-foreground: #ffffff;
  --muted: #dbe8ee;
  --muted-foreground: #4a626d;
  --border: #c3d5de;
  --input: #c3d5de;
  --ring: #00607a;
  --radius: 0.5rem;
}
.dark {
  --background: #0b1a21;
  --foreground: #e3eef3;
  /* and so on */
}
```

`.dark` is only for the dark mode. More colors: `--secondary`, `--accent`, `--link`, `--destructive`, `--warning`, `--success`.
All other CSS works, too, but nothing loads from other servers.

Is the page unusable with it? Open `http://SERVER:7930/?theme=default`.
