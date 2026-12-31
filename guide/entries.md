# Images

How much RAM an image needs. Many installers need the internet, too.

| RAM | images |
|---|---|
| 1 GB | Alpine Linux, Hardware scan |
| 2 GB | openSUSE Tumbleweed, OpenBSD, FreeBSD, Kali Linux, NixOS, Slackware, GParted Live, Grml, TempleOS, Home Assistant OS, [Quick install](quick-install.md) |
| 2.5 GB | Rescuezilla |
| 3 GB | Ubuntu Server (24.04: 4.5 GB), Arch Linux, OPNsense |
| 3.5 GB | Hardware test |
| 4 GB | Fedora, AlmaLinux, Rocky Linux, Oracle Linux, openSUSE Leap, Gentoo, SystemRescue, [Windows](windows.md) |
| 5 GB | Linux Mint, Bazzite |
| 6 GB | KDE neon, EndeavourOS, Void Linux, Artix Linux (better 8) |
| 8 GB | Ubuntu Desktop, Manjaro, Proxmox, TrueNAS, Tails |
| 10 GB | Omarchy, Parrot Security (better 12) |
| 12 GB | Nobara |

- **Only UEFI:** Artix Linux, Home Assistant OS. **Only BIOS:** FreeDOS, TempleOS.
- **Secure Boot can stay on** for Debian, Ubuntu (not Server 22.04), Linux Mint, KDE neon, Fedora, AlmaLinux, Rocky Linux,
  Oracle Linux, openSUSE, Proxmox, Windows, Quick install, Rescuezilla, Clonezilla, GParted Live, Grml, Tails, Hardware scan and
  Start a broken system.
- **Debian** Forky or Sid broken? Try again tomorrow, they are new every day.
- **openSUSE Leap** needs a CPU from about 2009.
- **FreeBSD:** do not pick the disk `md0`.
- Install **Arch Linux** with `archinstall`, **Alpine Linux** with `setup-alpine`, **NixOS** with `nixos-install`, **Void Linux**
  with `sudo void-installer`, **Slackware** with `cgdisk` and then `setup`, from a server like `mirrors.slackware.com`.
- **Home Assistant OS** asks only for the disk. Then open `http://homeassistant.local`.
- The installer of **FreeDOS** does not work here. **TempleOS** has an American keyboard.

## Start a broken system

Starts the system on your disk when its own boot loader is broken. Several systems? Pick one on the page of the machine, or press
Esc at its monitor. There is also **Unlock an encrypted disk**. Then repair the boot loader.

## OPNsense

**This is a router.** As soon as it starts, it takes the address 192.168.1.1 and opens SSH with a password that everybody knows.
Once installed, it hands out addresses.

## Tails

Others in the network can see that you start Tails, and could send you a changed one. Persistent Storage does not work here.

## ShredOS

**This erases disks.** Pick them with Space and press Shift+S. It writes a log to the first FAT or Windows partition it finds.

## Hardware test

Tests CPU and RAM under full load and checks the disks. Nothing on them is changed. If the machine freezes or restarts, it has
failed.

## Options

`t` in the boot menu shows more ways to start an image, like the rescue mode of Debian.

## Kernel arguments

Add them on the page of an image. For a German keyboard:

- Debian: `keyboard-configuration/xkb-keymap=de`
- Fedora, AlmaLinux, Rocky Linux, Oracle Linux: `inst.keymap=de`
- Ubuntu, Linux Mint: `keyboard-configuration/layoutcode=de`
- openSUSE Tumbleweed: `language=de_DE`
- Clonezilla: `keyboard-layouts=de`
- Arch Linux, NixOS: `vconsole.keymap=de-latin1`
- Grml: `lang=de`
- SystemRescue: `setkmap=de`
- ShredOS: `loadkeys=de`
