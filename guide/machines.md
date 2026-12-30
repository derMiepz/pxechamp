# Set up a machine

1. Open the BIOS setup, often with F2 or Del, and turn on network boot. It may be called PXE or Network Stack.
2. Put the network first in the boot order, then the disk. If you pick nothing, the machine starts from its disk.
3. Restart. You see the boot menu, and the machine shows up under [Machines](clients.md).

Optional: turn on Wake-on-LAN, and turn off ErP, which cuts the power of the network card. Then you can
[wake the machine up](clients.md#wake-up) from the web UI.

Leave Secure Boot on if you like. Some [images](entries.md) need it off.

Did you install a system? Check the boot order again, installers like to put themselves first.

No boot menu, or a virtual machine that does not start? See [Problems](problems.md).
