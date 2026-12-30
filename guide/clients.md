# Machines

Every machine that has booted from the network. Click one to open its page.

## Next boot

Pick an image beside **Screen**, **Console** and **Quick install**, and click **Reboot**. The machine starts it once.
Is there no **Reboot**? Turn the machine on, or restart it there.
The machine must boot from the [network first](machines.md).

**Reboot** works in the middle of Windows Setup, too. Unsaved work is lost.

Did it fail? **Last boot** tells you why.

## Install without questions

**Install** installs a system without anybody at the machine. Pick the system and the disk, click **Next**, then
**Erase and install**. This erases the disk. The machine starts at once or at its next boot, within 24 hours, and only once.
**Take back** stops it. Is it about to begin? Click **Stop**, or press any key at the machine.

Several machines: click **Select** in the list. **Names** counts for you: `pc-{n}` becomes `pc-1`, `pc-2` and so on, without names that other machines have.

PXEChamp must know the disks: start **Hardware scan** there once. If the disk or its partitions have changed since, the machine asks as usual.

## Turn on

**Turn on** starts a machine that is off, with the image you picked. Picked nothing? The boot menu
waits 10 minutes for you.

Nothing happens? In its BIOS setup turn on Wake-on-LAN and turn off ErP.

## Screen

- **Upload files** copies files to the machine, or drop them on its screen: they land on the desktop, or in `/root`. A restart
  deletes them.
- **Paste** types your text on the machine, Ctrl+Shift+V does it too.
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
