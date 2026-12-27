# Start a broken system

Starts a system from the disk whose own boot loader is broken. `grub.cfg` looks for the systems on all disks,
`kernels.cfg` lists the kernels of Fedora, its relatives and systemd-boot.

| File | What | For |
|---|---|---|
| `start.0` | GRUB with the two files inside, as a program for PXE | BIOS |
| `start.efi` | the same | UEFI |
| `secure.img` | a small disk with the shim and GRUB as Debian signed them, and the two files | Secure Boot |

All from Debian forky: GRUB 2.14-5 (GPL-3.0-or-later), shim 16.1-2 (BSD-2-Clause). `scripts/start-system.sh` makes
them; one module of `start.efi` has our patch (`scripts/start-system.patch`). Run it after every change of `grub.cfg` or `kernels.cfg`.
