# Quick install

Installs Debian, Ubuntu Server, AlmaLinux or Rocky Linux in about 20 seconds.

1. Open **Quick install** in the web UI and add a system.
2. Restart the machine and pick **Quick install** in the boot menu, or set it as the [next boot](clients.md#next-boot).
3. Press Enter at the machine. Or scan the QR code and click **Install**.

**This erases the disk.** If there is something on it, you see what, and it asks first.

You get a random password unless you set one. The page of the machine shows it until 5 minutes after the end.

AlmaLinux 10 and Rocky Linux 10 need a CPU from about 2013 or newer.

Passwords go to the machine unencrypted, also with HTTPS. Without a time zone under
**Defaults**, PXEChamp asks `get.geojs.io` on the internet for it.

## Post-install scripts

They run once as root when the new system starts for the first time. A new script starts with an example. These variables
are there, in a [cloud-config](https://docs.cloud-init.io) in `runcmd` and `bootcmd`:

| variable | example |
|---|---|
| `DISTRO` | `debian`, `ubuntu`, `almalinux`, `rocky` |
| `DISTRO_VERSION` | `13`, `testing`, `sid`, `26.04`, `10` |
| `PKG_MANAGER` | `apt`, `dnf` |
| `INSTALL_USER` | `champ` |
| `INSTALL_HOSTNAME` | `debian-3f2a` |
| `PXECHAMP_URL` | `http://192.168.1.5:7930` |

Put no passwords into scripts. Anybody in your network can read them.

Did a script fail? The page of the machine says which one, **Show output** has the end of its output. Everything is in
`/var/log/cloud-init-output.log` on the new system.
