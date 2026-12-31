# Machines

A machine that boots from the network comes into the list by itself. Click it to open its page.

**Select** is for several at once: pick their next boot, wake them up or delete them. Hold Shift to tick all in between.

## Add a machine

**Add machine** is for one that has not booted from the network yet: pick it or type its MAC. It still needs
[network boot](machines.md).

- Plug in the cable of a laptop first: over Wi-Fi it has another MAC.
- PXEChamp looks for machines every 10 minutes. You can turn that off in the settings: **Automatic scan**.
- In a large network only the 512 addresses around PXEChamp are searched.

## Next boot

Pick an image and click **Reboot**. The machine starts it once. Unsaved work is lost. In the boot menu the button is **Start**.

Is it **Wake up**? Then the machine is off, or runs a system of its own: wake it, or restart it there. It must boot from the
[network first](machines.md).

Did it fail? **Last boot** tells you why.

## Install without questions

**Zero touch** is experimental. Turn it on in the settings first.

1. Start **Hardware scan** once on each machine, so that PXEChamp knows its disks.
2. Click **Select** in the list, tick one or more machines and click **Install**.
3. Pick the system and the disk of each, click **Next**, then **Erase and install**. This erases the disk.

A machine starts at once or at its next boot, and only once. After 24 hours it no longer does: **Plans end after** in the
settings. Before it erases, it counts down 30 seconds: any key at the machine cancels. **Cancel** on its page does, too.

In **Names**, `pc-{n}` becomes `pc-1`, `pc-2` and so on.

If the disk or its partitions have changed since the scan, the machine asks as usual.

## Wake up

**Wake up** starts a machine that is off, with the image you picked. Picked nothing? The boot menu waits 10 minutes for you.

Nothing happens? In its BIOS setup turn on Wake-on-LAN and turn off ErP.

## Screen

- **Upload files**, or drop them on the screen: they land on the desktop, or in `/root`. A restart deletes them.
- **Paste** types your text on the machine, Ctrl+Shift+V does it too.
- **Keys** has what your browser keeps for itself, like Alt+Tab and Ctrl+Alt+Del.
- On a phone: tap the screen to type. Not possible on a desktop yet.
- Everybody with the PXEChamp password can watch and type. You can turn it off in the settings:
  **Screen of Linux and Windows Setup**. A small program runs as root on the machine for it, until the next restart.

## Console

A root shell on the machine. Or copy the `ssh` line below it and use your own terminal. The password changes with every boot.
Your SSH keys from the page **Quick install** work too.

## Last boot

**Hardware** shows what is in the machine. Add **Hardware scan** under **Images**, **Hardware** and start it once to see it.

**Log** helps when something fails. Logs of installers can contain passwords.
