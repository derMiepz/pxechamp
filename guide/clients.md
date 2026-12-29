# Machines

Every machine that has booted from the network. Click one to open its page. Click its name there to change
it, or **Add a note**. The bin deletes it. With more than 1000 machines the oldest ones go, but never one with a name.

## Next boot

Pick an image beside **Screen**, **Console** and **Quick install**, and click **Reboot**. The machine starts it once, and nobody has to be there.
Is there no **Reboot**? Turn the machine on, or restart it there.
The machine must boot from the [network first](machines.md).

- Did it fail? **Last boot** tells you why. PXEChamp does not try again by itself.
- **Advanced**, at the end of the list, has things like the rescue mode of Debian.

## Turn on

**Turn on** starts a machine that is off, with the image you picked. Picked nothing? The boot menu
waits 10 minutes for you.

Nothing happens? In its BIOS setup turn on Wake-on-LAN and turn off ErP.

## Screen

Here you see what the machine shows. Click it and use your keyboard and mouse. Shift+Tab gets you out again. The button at the top right fills the window.

- **1** to **6** switch the console, like Alt+F1 to Alt+F6.
- **Upload files** copies files to the machine, or drop them on its screen: they land on the desktop, or in `/root`. A restart
  deletes them.
- **Paste** types your text on the machine, Ctrl+Shift+V does it too. On a desktop, pick the keyboard layout that is set there.
- To copy from a text console, mark the text and press Ctrl+C.
- On a phone: tap the screen to type. Not possible on a desktop yet.
- Everybody with the PXEChamp password can watch and type here. You can turn it off in the settings: **Screen of Linux and
  Windows Setup**.
- For this, a small program runs as root on the machine. It is gone after a restart.

No screen? Give the machine a minute, it needs a network first. Tails, FreeBSD, OPNsense and Memtest86+ never show one. With
Secure Boot on, [enroll the Secure Boot key](network.md#enroll-the-secure-boot-key) to see the boot menu too.

You can also scan the QR code in the boot menu to open this page on your phone.

## Console

**Console** gives you a root shell on the machine. Or copy the `ssh` line below it and use your own terminal:

```text
ssh -p 2222 NAME:PASSWORD@PXECHAMP
```

The password changes with every boot. Your SSH keys from the page **Quick install** work too.

## Reboot

**Reboot** restarts the machine, also in the middle of Windows Setup. Did you pick nothing? Then the boot menu waits 10 minutes for you. Unsaved work is lost.

## Last boot

What the machine started last, and what went wrong. **Loaded** means that it got all files. PXEChamp cannot see whether
the system really came up.

**Hardware** shows what is in the machine. Add **Hardware scan** under **Images**, **Hardware** and start it once to see it.

**Log** helps when something fails. Logs of installers can contain passwords.

**History** lists the starts before. Click one to see its log.
