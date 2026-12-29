# Problems

## The machine is not under Machines

- Is it in the same network as PXEChamp, not in another VLAN?
- Is there another PXE server? Turn it off.
- Is it a virtual machine with UEFI? Add a random number device. In Proxmox: Hardware, Add, VirtIO RNG.
- Is the network first in the boot order? In Proxmox, for example: `qm set VMID --boot 'order=net0;scsi0'`.

## The machine is there, but the boot menu does not come

- With Secure Boot on: turn on "Allow Microsoft 3rd party UEFI CA" in the BIOS setup.
- With Secure Boot off: turn off **Secure Boot** in the settings of PXEChamp, too.

## "Boot failed" or "The system did not load"

The machine probably has too little RAM. See [what each image needs](entries.md). Your own ISO? Try more RAM, or take the system from
**Add image**.

## "needs Secure Boot off"

Turn it off in the BIOS setup. In Proxmox: untick "Pre-Enroll keys" when you add the EFI disk.

## A new machine refuses Ubuntu or Linux Mint

Some only know the Microsoft certificate of 2023. They also refuse Rescuezilla, AlmaLinux 8, Rocky Linux 8 and Oracle Linux 10.
Turn off Secure Boot there.

## Kernel panic in a virtual machine

Set the CPU type to `host`.

## Windows is not in the boot menu

Is Samba running on the server? It uses the same port, 445. Stop it, or change **Windows share port** in the settings. Another
port works only with Windows 11 24H2, Server 2025 and newer.

## "PXEChamp did not hand out the post-install scripts"

Restart the machine and try again.

## No network after Quick install

The card needs firmware. Install `firmware-linux` on Debian, `linux-firmware` on the others, and `kernel-modules` too on
Rocky Linux 10.

## A yellow triangle at an image

Something went wrong. Point at it to see what. After a failed update the old version stays.

## Forgot your password

Run `sudo pxechamp passwd`.
