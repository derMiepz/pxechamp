# Set up a machine

1. Open the BIOS setup, often with F2 or Del, and turn on network boot. It may be called PXE or Network Stack.
2. Put the network first in the boot order, then the disk. If you pick nothing, the machine starts from its disk.
3. Restart. You see the boot menu (if not: [Problems](problems.md)), and the machine shows up under [Machines](clients.md).

Optional: turn on Wake-on-LAN and turn off ErP. Then you can [wake the machine up](clients.md#wake-up) from the web UI.

Secure Boot can stay on. After an installation, check the boot order again: installers like to put themselves first.
