# Release notes

What each PXEChamp release brings, newest first: what you need to know,
then what you can try. Every change is in [CHANGELOG.md](CHANGELOG.md).

## Unreleased

- **Paste** or Ctrl+Shift+V on the **Screen** of a machine types your text
  there. On a desktop, pick the keyboard layout that is set there.
- **Start a broken system** now shows its menu on PCs without HTTP boot in the firmware, too.
- **Kali Linux** is a new image: pick the graphical or the text installer.
- **FreeDOS** is a new image for machines with BIOS: drop a flash tool for DOS on its page and run it, no USB stick needed.
- **Firmware updates:** drop the `.zip` or `.tar.gz` of the maker on the page of the **UEFI Shell** and click **Unpack**.
- **Your own Windows drivers:** open **Images**, **Windows drivers** and drop
  the `.cab` of the network card that Windows does not know.
- **Windows Unattended:** pick a Windows and **Unattended** in the boot menu, answer once in the web UI, and come back to the desktop.
  Your own `autounattend.xml` works, too: **Images**, **Windows Unattended**.
- The boot menu comes up faster on UEFI machines.
- Downloads on a Raspberry Pi 4 are up to three times faster.
- **Set up with one click:** open the link from `docker logs pxechamp` or
  `sudo journalctl -u pxechamp` and set your password. No code to type.
- **Run it in the background:** `sudo pxechamp serve --daemon` for the single
  program, `sudo pxechamp stop` ends it.
- **Upgrade in the browser:** a dot on the gear shows that a new version is
  out. Open the settings and click **Upgrade**, or copy the command for apt,
  dnf or Docker. You can turn the daily look at GitHub off there.
- **Hardware tests:** the page of a machine shows the last 5, and what got
  worse since the test before.
- **Logs of earlier starts:** click a start in the **History** of a machine to
  see what happened. The settings say how long logs are kept,
  and show the log of the server.
- **Your own Windows PE in the boot menu:** put its `boot.wim` into a folder with a short `entry.yaml`: [custom](https://github.com/wubbl0rz/pxechamp/blob/master/guide/custom.md#a-windows-pe).
- One script for all systems: [post-install scripts](https://github.com/wubbl0rz/pxechamp/blob/master/guide/quick-install.md#post-install-scripts)
  get variables such as `$DISTRO` and `$PKG_MANAGER`.
- **Home Assistant OS on a mini PC:** add it under **Images**, start it on the machine and pick the disk.
  Then open `http://homeassistant.local`. It needs UEFI with Secure Boot off.
- **What is in this PC?** Add **Hardware scan** under **Images** and start it on the machine: CPU, RAM, disks and more, on its
  screen and on its page.
- **Ctrl+S** saves a script while you edit it.
- **Theme Weeb:** candy pink or neon, with Pixie and her friends. **Settings**, **Theme**. The splash picture Weeb is for the boot menu.
- **Settings in order:** all about logs is under **Logs**, the version and new ones under **About**.
- **Did your scripts run?** After Quick install the page of the machine says
  which post-install scripts failed, and shows their output.
- **Quick install** has its own name in the web UI now, with a lightning bolt. The page was called Install before.

## 0.1.0-beta.1 - 2026-12-27

The first release. PXEChamp installs any PC over the network, right from
your browser, without a USB stick. Your router stays as it is.

```bash
docker run -d --name pxechamp --network host --restart unless-stopped \
  --cap-drop ALL --cap-add NET_BIND_SERVICE \
  -v pxechamp:/var/lib/pxechamp ghcr.io/wubbl0rz/pxechamp
docker logs pxechamp                           # has the setup code for http://SERVER:7930/
```

Or with apt or dnf: [install](https://github.com/wubbl0rz/pxechamp#-install).

### ⚠️ Before you start

- **It answers machines in your network right away.** Turn off any other
  PXE server.
- **The boot menu, the images and your files for them need no login.**
  Everybody in your network can load them.
- **Without HTTPS your passwords are sent unencrypted:** [https](https://github.com/wubbl0rz/pxechamp/blob/master/guide/https.md).

### 💿 Images that keep themselves current

**Images**, **Add image**, then turn on [network boot](https://github.com/wubbl0rz/pxechamp/blob/master/guide/machines.md) in the
BIOS setup of the machine and restart it.

- Debian, Ubuntu, Fedora, Proxmox, FreeBSD, SystemRescue and more: [images](https://github.com/wubbl0rz/pxechamp/blob/master/guide/entries.md).
- It looks for updates every day. If one fails, you keep the old version.
- The machines are x86-64, with BIOS or UEFI. The server can be arm64.

### ⚡ Quick install

**Install**, add a system, then pick **Quick install** in the boot menu.

- Debian, Ubuntu Server, AlmaLinux or Rocky Linux on the disk in about
  20 seconds, with your user, SSH keys and scripts.
- **It erases the disk.** If there is something on it, it asks first.

### 🖥️ The screen of each machine in your browser

**Clients**, click a machine, **Screen**.

- Use the installer with your keyboard and mouse, also from a phone. Drop
  a file on the screen to copy it there.
- **Next boot** and **Reboot** start another image, **Turn on** wakes a
  machine that is off. **Console** is a root shell.
- Everybody with the PXEChamp password can watch and type. You can turn
  the screen off in the settings.

### 🪟 Windows

- Windows 11 Pro, Windows 10 Pro and Windows Server 2025, in English. You
  need your own licence.
- Another language or edition? Drop its ISO on the page **Images**. More:
  [windows](https://github.com/wubbl0rz/pxechamp/blob/master/guide/windows.md).

### 🩹 Start a broken system

Pick **Start a broken system** as the next boot. It finds the systems on
your disk and starts one without its own boot loader. Then repair that.

### 📀 Your own ISOs and images

- Drop an ISO on the page **Images**, or paste its link under **Add
  image**. PXEChamp says whether it can start.
- Your own kernel is a folder with an `entry.yaml`, and an AI agent can
  write it for you: [custom](https://github.com/wubbl0rz/pxechamp/blob/master/guide/custom.md).

### 🔒 Secure Boot

- It can stay on. The boot menu shows which images need it off.
- To see the boot menu in the browser too, [enroll the key](https://github.com/wubbl0rz/pxechamp/blob/master/guide/network.md#enroll-the-secure-boot-key)
  once at the machine.

### 📦 Which file?

- **Most people need none:** use Docker, apt or dnf.
- **By hand:** `pxechamp-VERSION-linux-ARCH` is the program, one file; or
  take the `.deb` or `.rpm`.
- `SHA256SUMS` and `SHA256SUMS.asc` check a download. The rest is for
  licences and the website.
