# Release notes

What each PXEChamp release brings, newest first: what you need to know,
then what you can try. Every change is in [CHANGELOG.md](CHANGELOG.md).

## Unreleased

## 0.1.0-beta.3 - 2026-12-31

**Windows in 38 languages, name your PCs before their first boot, and install a whole row of them without walking to any.**

### 📦 Install or update

| You have | New here | Update |
|---|---|---|
| **Docker** | [the command](https://github.com/wubbl0rz/pxechamp#-install) | `docker pull ghcr.io/wubbl0rz/pxechamp`, then start the container anew |
| **Debian, Ubuntu** | [add the apt repository](https://github.com/wubbl0rz/pxechamp#debian-ubuntu) | `sudo apt update && sudo apt upgrade pxechamp` |
| **Fedora, AlmaLinux, Rocky Linux** | [add the dnf repository](https://github.com/wubbl0rz/pxechamp#fedora-almalinux-rocky-linux) | `sudo dnf upgrade pxechamp` |
| **Any other Linux, PC** | [pxechamp-0.1.0-beta.3-linux-amd64](https://github.com/wubbl0rz/pxechamp/releases/download/v0.1.0-beta.3/pxechamp-0.1.0-beta.3-linux-amd64), [how to start it](https://github.com/wubbl0rz/pxechamp#only-the-program) | `sudo pxechamp self-upgrade` |
| **Raspberry Pi** | [pxechamp-0.1.0-beta.3-linux-arm64](https://github.com/wubbl0rz/pxechamp/releases/download/v0.1.0-beta.3/pxechamp-0.1.0-beta.3-linux-arm64), or the apt repository | the same |

- A dot on the gear in the web UI leads to **Upgrade**, or to the command for your installation.
- All other files are for checking downloads (`SHA256SUMS`), builds and licences.

Your images, machines and settings stay. What is different from beta.2:

- PXEChamp looks for machines in your network every 10 minutes. To turn that off: **Settings**, **Automatic scan**.
- **Turn on** is called **Wake up**.
- The random password of an installation is gone 5 minutes after the end. Copy it before.

### 🪟 Windows

- **38 languages** for Windows 10 and 11, 8 for Server. Pick one when you add the image. **Add language** on its page adds more,
  side by side.
- **Windows Server 2022 and 2019**, as a trial for 180 days.
- **Unattended for your own ISO**, too: drop a Windows 10, 11 or Server ISO on the page **Images**.
- **Proxmox and other virtual machines:** VirtIO disks and network cards work, nothing to add.
- A PC without TPM 2.0? There is a switch for it under **Images**, **Windows**. Microsoft does not support that.

### 🖥️ Machines

- **Add machine** shows what is in your network. Give a PC its name and its next boot before it has ever started from PXEChamp.
- **Select** ticks several machines: pick their next boot, wake them up or delete them, all at once.
- **Wake up** is there as soon as a machine has no connection to PXEChamp.
- **Keys** on the **Screen**: Ctrl+Alt+Del, Alt+Tab, Alt+F4, and Shift+F10 for Windows Setup.
- Click a column to sort the list.
- The installers of Debian and Kali no longer hang when IPv6 in your network leads nowhere.

### 🧪 Zero touch (experimental)

Install one PC or a whole row, with nobody in front of them: Quick install or Windows Unattended.

1. Turn on **Zero touch** in the settings.
2. Start **Hardware scan** once on each machine, also if you did that with beta.2. It tells PXEChamp the disks.
3. Click **Select** in the list of machines, tick them and click **Install**. Each gets its own name and disk.

**It erases the disks** that you pick. You see them all before you say yes. Then each machine counts down 30 seconds, and any key
there cancels.
[Guide](https://github.com/wubbl0rz/pxechamp/blob/master/guide/clients.md#install-without-questions)

### ⚡ Quick install

- The page of the machine says how your scripts went, and shows their output when one failed.
- Set the time zone under **Defaults**. It counts for Windows Unattended, too.

### 🎨 Look and feel

- **Ctrl+K**, or its button at the top right, finds everything: machines, images, settings, the guide. It also picks the next boot and wakes machines up.
- New themes: **Monokai**, **Windows 98** and **Cats**. The boot menu has a picture with cats, too.
- Your own theme is one CSS file: [how](https://github.com/wubbl0rz/pxechamp/blob/master/guide/custom.md#themes).

### 🛠️ For tinkerers

- `pxechamp completion --install` completes commands and images with Tab.
- `pxechamp check --watch ./my-linux/` checks your image plugin at each save.

### 😇 And

**TempleOS**, with Doom on it. Only with BIOS.

### 💛 Thank you

- [thakilla](https://github.com/thakilla) for **Add machine** ([#2](https://github.com/wubbl0rz/pxechamp/pull/2)).
- [derMiepz](https://github.com/derMiepz) for Unattended with your own ISO ([#5](https://github.com/wubbl0rz/pxechamp/pull/5))
  and for the page of a machine that no longer jumps ([#3](https://github.com/wubbl0rz/pxechamp/pull/3)).
- [quitesmol274](https://github.com/quitesmol274) for the report on IPv6 ([#4](https://github.com/wubbl0rz/pxechamp/issues/4)).

Every change, one by one: [Changelog](https://github.com/wubbl0rz/pxechamp/blob/v0.1.0-beta.3/CHANGELOG.md).

## 0.1.0-beta.2 - 2026-12-29

**Windows installs itself, FreeDOS needs no USB stick, and a Raspberry Pi 4 downloads up to three times faster.**

### ⬆️ Update

```bash
sudo apt update && sudo apt upgrade pxechamp   # Debian, Ubuntu
sudo dnf upgrade pxechamp                      # Fedora, AlmaLinux, Rocky Linux
docker pull ghcr.io/wubbl0rz/pxechamp          # then start the container anew
sudo pxechamp self-upgrade                     # the single program
```

Your images, machines and settings stay. From now on the web UI tells you about new versions: a dot on the gear, then
**Upgrade** or the command for your installation.

### 🪟 Windows Unattended

Pick Windows 11, 10 or Server 2025 in the boot menu, then **Unattended**.

- Answer once on the page of the machine: disk, name, user, password. Come back to the finished desktop.
- **It erases the disk** that you pick. It asks first.
- Your own `autounattend.xml` works, too: **Images**, **Windows**.
- Your network card is unknown to Windows? Add its `.cab` under **Images**, **Windows**.

### 💿 New images

- **Home Assistant OS** on a mini PC: pick the disk, a minute later open `http://homeassistant.local`. Only UEFI, Secure Boot off.
- **Kali Linux** with its graphical or its text installer.
- **FreeDOS** for flash tools: drop them on its page and they are there at the prompt. Only BIOS.
- **Hardware scan** takes inventory: CPU, RAM, disks and more, on the page of the machine. It is under **Images**, **Hardware**,
  beside the hardware test, whose **Info only** it replaces.
- **FreeBSD and OPNsense as your own ISO**, up to about 2 GB.

### 🖥️ Machines

The page **Clients** is called **Machines** now.

- **Paste** or Ctrl+Shift+V on the **Screen** types your text there.
- **History**: click a start to see its log. How long to keep them: **Settings**, **Logs**.
- **Reboot** also works while Windows Setup runs.
- **Hardware tests**: the last 5, and what got worse since.
- **Start a broken system** shows its menu on PCs without HTTP boot, too.
- With BIOS, **Boot from local disk** now works on virtual machines where it hung.

### ⚡ Quick install

- One script for all systems, with [variables](https://github.com/wubbl0rz/pxechamp/blob/master/guide/quick-install.md#post-install-scripts) such as `$DISTRO` and `$PKG_MANAGER`.
- The page of the machine says which script failed, and why.

### 🚀 Faster

- A Raspberry Pi 4 downloads images up to three times faster.
- An image is ready as soon as it is unpacked, also while others still download.
- Fedora, AlmaLinux, Rocky Linux and others are ready sooner, above all on a microSD card.
- The boot menu comes up faster with UEFI.
- With BIOS, the boot menu answers at once to keys from the browser.

### 🛠️ For tinkerers

- **Image plugins:** three examples that explain themselves: Tiny Core, Talos Linux and your own Windows PE.
  [Guide](https://github.com/wubbl0rz/pxechamp/blob/master/guide/custom.md#image-plugins)
- **UEFI Shell:** drop the `.zip` or `.tar.gz` of the maker and click **Unpack**.
- `sudo pxechamp serve --daemon` runs the single program in the background, `sudo pxechamp stop` ends it.
- **Set up with one click:** the log has a link, no code to type.

### 📖 Guide

Shorter, and with a page [Problems](https://github.com/wubbl0rz/pxechamp/blob/master/guide/problems.md): no boot menu, virtual machines, "Boot failed".

### 🌸 And

Theme **Weeb**: Pixie and her friends, in candy pink or neon. **Settings**, **Theme**.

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
