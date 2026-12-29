# Images

"Boot failed" or "The system did not load"? The machine probably has too little RAM. What each image needs:

| image | RAM | |
|---|---|---|
| Debian | | Is Forky or Sid broken? Try again tomorrow, they are new every day |
| Ubuntu Server | 3 GB | 24.04: 4.5 GB |
| Ubuntu Desktop, Manjaro, Proxmox, TrueNAS, Tails | 8 GB | |
| Linux Mint, Bazzite | 5 GB | |
| KDE neon, EndeavourOS | 6 GB | |
| Void Linux | 6 GB | install with `sudo void-installer` |
| Artix Linux | 6 GB | only with UEFI |
| Fedora, AlmaLinux, Rocky Linux, Oracle Linux | 4 GB | |
| openSUSE Leap | 4 GB | a CPU from about 2009 |
| Gentoo, SystemRescue, [Windows](windows.md) | 4 GB | |
| openSUSE Tumbleweed, OpenBSD, Kali Linux, GParted Live, Grml, [Quick install](quick-install.md) | 2 GB | |
| NixOS | 2 GB | install with `nixos-install` |
| FreeBSD | 2 GB | do not pick the disk `md0` |
| Slackware | 2 GB | make partitions with `cgdisk`, install with `setup` from an FTP/HTTP server like `mirrors.slackware.com` |
| Home Assistant OS | 2 GB | only UEFI, Secure Boot off. Asks only for the disk, then open `http://homeassistant.local` |
| Arch Linux | 3 GB | install with `archinstall` |
| OPNsense | 3 GB | |
| Rescuezilla | 2.5 GB | |
| Alpine Linux | 1 GB | install with `setup-alpine` |
| Nobara | 12 GB | |
| Omarchy | 10 GB | |
| Parrot Security | 10 GB, better 12 | |
| Hardware scan | 1 GB | shows what is in the machine, see [Last boot](clients.md#last-boot) |
| Hardware test | 3.5 GB | Secure Boot off, see [below](#hardware-test) |
| FreeDOS | | only with BIOS. Its installer does not work here |

Many installers need the internet.

Secure Boot can stay on for Debian, Ubuntu (not Server 22.04), Linux Mint, KDE neon, Fedora, AlmaLinux, Rocky Linux, Oracle Linux, openSUSE,
Proxmox, Windows, Quick install, Rescuezilla, Clonezilla, GParted Live, Grml, Tails, Hardware scan and Start a broken system.

## Start a broken system

Starts the system on your disk when its own boot loader is broken. If there are several, pick one on the page of the
machine, or press Esc at its monitor. If the whole disk is encrypted, press Esc and pick **Unlock an encrypted disk**. Then
repair the boot loader, or it does not start by itself next time.

## OPNsense

**This is a router.** As soon as it starts, it takes the address 192.168.1.1 and opens SSH with a password that
everybody knows. Once installed, it also hands out addresses.

## Tails

Over the network, others can see that you start Tails, and could send you a changed one. Persistent Storage does not work here.

## ShredOS

**This erases disks.** Pick them with Space and press Shift+S to start. At the end it writes a log to
the first FAT or Windows partition it finds.

## Hardware test

Tests CPU and RAM under full load and reads the health of the disks. Your disks stay as they are. At the end it says PASS or
FAIL. If the machine freezes or restarts, it has failed. The page of the machine shows the last 5 under **Hardware tests**.

Run it again with `hwtest 60`, for 60 minutes. Memtest86+ tests the RAM more thoroughly.

## Options

Press `t` in the boot menu for more ways to start an image, like the rescue mode of Debian.

## Kernel arguments

You can add them on the page of an image. This gives you a German keyboard:

| image | argument |
|---|---|
| Debian | `keyboard-configuration/xkb-keymap=de` |
| Fedora, AlmaLinux, Rocky Linux, Oracle Linux | `inst.keymap=de` |
| Ubuntu, Linux Mint | `keyboard-configuration/layoutcode=de` |
| openSUSE Tumbleweed | `language=de_DE` |
| Clonezilla | `keyboard-layouts=de` |
| Arch Linux, NixOS | `vconsole.keymap=de-latin1` |
| Grml | `lang=de` |
| SystemRescue | `setkmap=de` |
| ShredOS | `loadkeys=de` |
