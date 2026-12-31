# Custom

Your own files go into `/var/lib/pxechamp/custom/`.

## Your own ISO

Drop an ISO on the page **Images**, or copy it into `custom/isos/`. **Add image** also takes its link. It gets no updates.

## Image plugins

For a system that is not under **Add image**, like another Linux or your own Windows PE. This puts a small Linux into the boot menu:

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

3. Click **Images**, **Add image** and pick it. Is something wrong, you see the line there.

Everybody in your network can load these files. Delete the folder, and the image and its download are gone.

### Always the newest version

A `resolve.js` beside `entry.yaml` returns the newest version and its files, and PXEChamp downloads them. Copy the folder
`tinycore` or `talos` to start. With the [skill](skill.md) an AI agent writes both files. It lists all fields and functions.

### Check your plugin

```sh
pxechamp check --watch ./my-linux/
```

At each save it says `all fine`, or the file and the line with the fault. Then copy the folder into `custom/image-plugins/`.

### Windows PE

It needs only your `boot.wim`:

1. Install the [Windows ADK and its WinPE add-on](https://learn.microsoft.com/en-us/windows-hardware/get-started/adk-install).
2. Open **Deployment and Imaging Tools Environment** as administrator and type `copype amd64 C:\WinPE`. Add your drivers to
   `boot.wim` with `Dism /Add-Driver`.
3. Copy `C:\WinPE\media\sources\boot.wim` into `custom/image-plugins/winpe.example/` and rename that folder to `winpe`.
4. Add **My WinPE** on the page **Images**.

To download each new version from your own web server, see
[`resolve.js.example`](https://github.com/wubbl0rz/pxechamp/blob/master/plugins/winpe.example/resolve.js.example).

## Firmware updates

Open **UEFI Shell** at the end of the page **Images** and drop the flash tool and the firmware there. Then start **UEFI Shell**
from the boot menu:

```text
Shell> fs0:
FS0:\> AfuEfix64.efi BIOS.F39 /P
```

- Added a file? Type `exit` and start the shell again.
- You cannot write to `fs0:`. If the tool has to, copy it to a USB stick first: `cp AfuEfix64.efi fs2:\`.
- A flash tool for DOS? Drop it under **FreeDOS**, 100 MB at most, and start FreeDOS on a machine with BIOS. The disks of the
  machine are `D:`, `E:` and so on.

## Themes

Put a CSS file into `custom/themes/`. Then pick it in **Settings**, **Theme**. This one could be `Ocean.css`:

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
