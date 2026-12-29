# Quick install

Installs Debian, Ubuntu Server, AlmaLinux or Rocky Linux in about 20 seconds.

1. Open **Quick install** in the web UI and add a system.
2. Restart the machine and pick **Quick install** in the boot menu, or set it as the [next boot](clients.md#next-boot).
3. Press Enter at the machine. Or scan the QR code and click **Install**.

**This erases the disk.** If there is something on it, you see what, and it asks first.

You get a random password unless you set one. It is shown only once.

AlmaLinux 10 and Rocky Linux 10 need a CPU from about 2013 or newer.

Passwords go to the machine unencrypted, also with HTTPS. For the time zone, PXEChamp asks `get.geojs.io` on the internet.

## Post-install scripts

They run once as root when the new system starts for the first time. A new script starts with an example and all variables. In a
[cloud-config](https://docs.cloud-init.io) the variables work in `runcmd` and `bootcmd`.

Put no passwords into scripts. Anybody in your network can read them.

Did a script fail? The page of the machine says which one, and **History** has the output. Everything is in
`/var/log/cloud-init-output.log` on the new system.

## Problems

- **"PXEChamp did not hand out the post-install scripts":** restart the machine and try again.
- **The new system has no network:** the card needs firmware. Install `firmware-linux` on Debian, `linux-firmware` on the
  others, and `kernel-modules` too on Rocky Linux 10.
