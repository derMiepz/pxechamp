# Images

What your machine needs for each image:

| image | RAM | |
|---|---|---|
| Debian 12, 13, testing, sid | | internet. Is Forky or Sid broken? Try again tomorrow, they are new every day |
| Ubuntu Server, also 26.04, 24.04 and 22.04 LTS | 3 GB, 24.04: 4.5 GB | Secure Boot off for 22.04 |
| Ubuntu Desktop, also 26.04 LTS | 8 GB | |
| Linux Mint | 5 GB | |
| KDE neon | 6 GB | |
| Fedora, also Rawhide | 4 GB | internet |
| Bazzite | 5 GB | internet, Secure Boot off |
| AlmaLinux and Rocky Linux 8, 9, 10, Oracle Linux 10 | 4 GB | internet. Version 10: a CPU from about 2013, version 9 from about 2009 |
| openSUSE Leap | 4 GB | internet, a CPU from about 2009 |
| openSUSE Tumbleweed | 2 GB | internet |
| Arch Linux | 3 GB | internet, Secure Boot off, install with `archinstall` |
| Alpine Linux | 1 GB | internet, Secure Boot off, log in as `root`, install with `setup-alpine` |
| Home Assistant OS | 2 GB | only the disk is asked for, then open `http://homeassistant.local`. Only UEFI, Secure Boot off |
| NixOS | 2 GB | internet, Secure Boot off, install with `nixos-install` |
| Slackware | 2 GB | internet, Secure Boot off, log in as `root`, make partitions with `cgdisk`, install with `setup` from an FTP/HTTP server like `mirrors.slackware.com` |
| Void Linux | 6 GB | Secure Boot off, install with `sudo void-installer` |
| Gentoo | 4 GB | internet, Secure Boot off |
| CachyOS | | Secure Boot off |
| EndeavourOS | 6 GB | Secure Boot off |
| Artix Linux | 6 GB | only with UEFI, Secure Boot off |
| Manjaro | 8 GB | Secure Boot off |
| Nobara | 12 GB | Secure Boot off |
| Omarchy | 10 GB | Secure Boot off |
| Proxmox VE, Proxmox Backup Server, Proxmox Mail Gateway, Proxmox Datacenter Manager | 8 GB | |
| TrueNAS | 8 GB | Secure Boot off |
| FreeBSD | 2 GB | internet, Secure Boot off, do not pick the disk `md0` |
| OpenBSD | 2 GB | internet, Secure Boot off |
| OPNsense | 3 GB | Secure Boot off, see [below](#opnsense) |
| [Windows](windows.md) | 4 GB | |
| [Quick install](quick-install.md) | 2 GB | |
| Start a broken system | | see [below](#start-a-broken-system) |
| SystemRescue, also with ZFS | 4 GB | Secure Boot off |
| Rescuezilla | 2.5 GB | |
| Clonezilla | | |
| GParted Live, Grml | 2 GB | |
| ZFSBootMenu | | Secure Boot off |
| Kali Linux | 2 GB | internet, Secure Boot off |
| Parrot Security | 10 GB, better 12 | Secure Boot off, no password, press Enter to log in |
| Tails | 8 GB | see [below](#tails) |
| ShredOS | | Secure Boot off, see [below](#shredos) |
| Hardware scan | 1 GB | shows what is in the machine, see [Last boot](clients.md#last-boot) |
| Hardware test | 3.5 GB | Secure Boot off, see [below](#hardware-test) |
| FreeDOS | | only with BIOS, for [firmware updates](custom.md#firmware-updates). Its installer does not work here |
| Memtest86+ | | Secure Boot off, runs until you press Esc |
| netboot.xyz | | internet, Secure Boot off |
| UEFI Shell | | Secure Boot off, for [firmware updates](custom.md#firmware-updates) |

"Boot failed" or "The system did not load"? The machine probably has too little RAM.

## Start a broken system

Starts the system on your disk when its own boot loader is broken. If there are several, pick one on the page of the
machine, or press Esc at its monitor. If it finds none, search again or reboot the machine on that page. If the whole
disk is encrypted, press Esc and pick **Unlock an encrypted disk**. Then repair the boot loader, or it does not start by
itself next time.

## OPNsense

**This is a router.** As soon as it starts, it takes the address 192.168.1.1 and opens SSH with a password that
everybody knows. Once installed, it also hands out addresses.

Log in as `installer` to install it, or as `root` to try it. The password is `opnsense`.

## Tails

Over the network, others can see that you start Tails, and could send you a changed one. Persistent Storage does not work here.

## ShredOS

**This erases disks.** Pick them with Space and press Shift+S to start. It never starts by itself. At the end it writes a log to
the first FAT or Windows partition it finds.

## Hardware test

Tests CPU and RAM under full load and reads the health of the disks. Your disks stay as they are. At the end it says PASS or
FAIL. If the machine freezes or restarts, it has failed. The page of the machine shows the last 5 under **Hardware tests**.

Run it again with `hwtest 60`, for 60 minutes. Memtest86+ tests the RAM more thoroughly.

## Options

Images with a `>` in the boot menu ask you how to start them. Press `t` for more, like the rescue mode of Debian.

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

## Your own images

See [custom](custom.md#your-own-images).
