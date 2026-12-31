# Machines

Every machine that has booted from the network. Click one to open its page.
**Select** is for several at once: pick their next boot, wake them up or delete them. Hold Shift to tick all in between.

## Add a machine

A machine that boots from the network comes into the list by itself. **Add machine** is for one that has not yet: pick it or
type its MAC, then open it to give it a name and its next boot.

- Plug in the cable of a laptop first: over Wi-Fi it has another MAC.
- PXEChamp looks for machines every 10 minutes and remembers them until it restarts, also those that are off now.
  Change that in the settings: **Automatic scan**. Off means: only a click on **Search** looks for them.
- In a large network only the 512 addresses around PXEChamp are searched.
- The machine still needs [network boot](machines.md).

## Next boot

Pick an image beside **Screen**, **Console** and **Quick install**, and click **Reboot**. The machine starts it once.
In the boot menu the button is **Start**. Is it **Wake up**? Then the machine is off, or runs a system of its own: wake it, or restart it there.
The machine must boot from the [network first](machines.md).

**Reboot** works in the middle of Windows Setup, too. Unsaved work is lost.

Did it fail? **Last boot** tells you why.

## Install without questions

**Zero touch** is experimental. Turn it on in the settings first. Then click **Select** in the list of machines, tick one or more and click **Install**.
Nobody has to be there. Pick the system and the disk of each, click **Next**, then
**Erase and install**. This erases the disk. A machine starts at once or at its next boot, and only once.
After 24 hours it no longer does. You can change that in the settings: **Plans end after**.
**Cancel** on its page stops it. Before it begins, it counts down 30 seconds on its screen: any key there stops it, too.

With several, **Names** counts for you: `pc-{n}` becomes `pc-1`, `pc-2` and so on, without names that other machines have.

PXEChamp must know the disks: start **Hardware scan** on each once. If the disk or its partitions have changed since, the machine asks as usual.

## Wake up

**Wake up** starts a machine that is off, with the image you picked. Picked nothing? The boot menu
waits 10 minutes for you. A machine that is on stays as it is.

Nothing happens? In its BIOS setup turn on Wake-on-LAN and turn off ErP.

## Screen

- **Upload files** copies files to the machine, or drop them on its screen: they land on the desktop, or in `/root`. A restart
  deletes them.
- **Paste** types your text on the machine, Ctrl+Shift+V does it too.
- **Keys** has what your browser keeps for itself, like Alt+Tab and Ctrl+Alt+Del.
- On a phone: tap the screen to type. Not possible on a desktop yet.
- Everybody with the PXEChamp password can watch and type here. You can turn it off in the settings: **Screen of Linux and
  Windows Setup**.
- For this, a small program runs as root on the machine. It is gone after a restart.

## Console

**Console** gives you a root shell on the machine. Or copy the `ssh` line below it and use your own terminal.

The password changes with every boot. Your SSH keys from the page **Quick install** work too.

## Last boot

**Hardware** shows what is in the machine. Add **Hardware scan** under **Images**, **Hardware** and start it once to see it.

**Log** helps when something fails. Logs of installers can contain passwords.
