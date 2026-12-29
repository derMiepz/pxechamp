# Set up a machine

1. Open the BIOS setup, often with F2 or Del, and turn on network boot. It may be called PXE or Network Stack.
2. Put the network first in the boot order, then the disk. If you pick nothing, the machine starts from its disk.
3. Restart. You see the boot menu, and the machine shows up under [Machines](clients.md).

Optional: turn on Wake-on-LAN, and turn off ErP, which cuts the power of the network card. Then you can
[turn the machine on](clients.md#turn-on) from the web UI.

Leave Secure Boot on if you like. Some [images](entries.md) need it off.

Did you install a system? Check the boot order again, installers like to put themselves first.

## Virtual machines

- UEFI: add a random number device, or it will not boot from the network. In Proxmox: Hardware, Add, VirtIO RNG.
- Put the network first in the boot order. In Proxmox, for example: `qm set VMID --boot 'order=net0;scsi0'`.
- Some images need Secure Boot off. In Proxmox: untick "Pre-Enroll keys" when you add the EFI disk.
- Kernel panic at the start? Set the CPU type to `host`.

## No menu

If the machine is not under Machines:

- Is it in the same network as PXEChamp, not in another VLAN?
- Is there another PXE server? Turn it off.

If it is there but the menu does not come:

- With Secure Boot on: turn on "Allow Microsoft 3rd party UEFI CA" in the BIOS setup.
- With Secure Boot off: turn off **Secure Boot** in the settings of PXEChamp, too.
