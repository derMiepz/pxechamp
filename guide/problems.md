# Problems

## The machine is not under Machines

- Is it in the same network as PXEChamp?
- Another PXE server? Turn it off.
- A virtual machine with UEFI? Add a random number device. In Proxmox: Hardware, Add, VirtIO RNG.
- Is the network first in the boot order? In Proxmox, for example: `qm set VMID --boot 'order=net0;scsi0'`.

## The machine is there, but the boot menu does not come

- With Secure Boot on: turn on "Allow Microsoft 3rd party UEFI CA" in the BIOS setup.
- With Secure Boot off: turn off **Secure Boot** in the settings of PXEChamp, too.

## "Boot failed" or "The system did not load"

Probably too little RAM: see [what each image needs](entries.md). Your own ISO? Try the system from **Add image**.

## "needs Secure Boot off"

Turn it off in the BIOS setup. In Proxmox: untick "Pre-Enroll keys" when you add the EFI disk.

## A new machine refuses Ubuntu or Linux Mint

Turn off Secure Boot there. The same goes for Rescuezilla, AlmaLinux 8, Rocky Linux 8 and Oracle Linux 10.

## Kernel panic in a virtual machine

Set the CPU type to `host`.

## A virtual machine restarts during Quick install

Turn it off and on again instead of **Reset**: the watchdog of the system before may still run.

## Windows is not in the boot menu

Is Samba running on the server? It uses the same port. Stop it, or change **Windows share port** in the settings: only for Windows
11 24H2, Server 2025 and newer.

## No network after Quick install

The card needs firmware. Install `firmware-linux` on Debian, `linux-firmware` on the others, and `kernel-modules` too on Rocky
Linux 10.

## A yellow triangle at an image

Point at it to see why. After a failed update the old version stays.

## Forgot your password

Run `sudo pxechamp passwd`.
