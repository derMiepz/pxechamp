# Machines

Every machine that has booted from the network. Click one to open its page.

## Add a machine

A machine comes into the list by itself when it boots from the network. Want to name it, pick its image or
[turn it on](#turn-on) before that? **Add machine** shows what is in the network now. Or type the MAC of a machine that is off.

- It shows everything, also phones, TVs and the router. PXEChamp cannot tell which of them is a PC.
- Take the MAC of the network card that the machine boots from. A laptop on Wi-Fi shows the wrong one: plug in its cable first.
- Only the network of PXEChamp is searched, and of a large one the 512 addresses around its own.
- The machine still needs [network boot](machines.md).

## Next boot

Pick an image beside **Screen**, **Console** and **Quick install**, and click **Reboot**. The machine starts it once.
Is there no **Reboot**? Turn the machine on, or restart it there.
The machine must boot from the [network first](machines.md).

**Reboot** works in the middle of Windows Setup, too. Unsaved work is lost.

Did it fail? **Last boot** tells you why.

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
