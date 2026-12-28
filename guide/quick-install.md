# Quick install

Installs Debian, Ubuntu Server, AlmaLinux or Rocky Linux in about 20 seconds.

1. Open **Quick install** in the web UI and add a system.
2. Restart the machine and pick **Quick install** in the boot menu, or set it as the [next boot](clients.md#next-boot).
3. Press Enter at the machine. Or scan the QR code and click **Install**.

**This erases the disk.** If there is something on it, you see what, and it asks first.

You get a random password unless you set one. It is shown only once.

The machine needs 2 GB of RAM. AlmaLinux 10 and Rocky Linux 10 also need a CPU from about 2013 or newer.

## Home Assistant OS

An image of its own: add it under **Images** and pick **Home Assistant OS** in the boot menu. It only asks for the disk, on
the tab **Screen** or at the machine, and takes about a minute. When the machine has restarted, open `http://homeassistant.local`.

It needs UEFI, and Secure Boot turned off.

## Defaults

Set your user, password, keyboard and SSH keys once under **Quick install**, and every installation uses them.

Passwords go to the machine unencrypted, also with HTTPS. For the time zone, PXEChamp asks `get.geojs.io` on the internet.

## Post-install scripts

They run once as root when the new system starts for the first time:

```sh
#!/bin/sh
apt-get update
apt-get install -y htop
```

Or write a [cloud-config](https://docs.cloud-init.io):

```yaml
#cloud-config
packages: [tmux, git]
runcmd:
  - [systemctl, enable, --now, fstrim.timer]
```

A script for all systems uses the variables:

```sh
#!/bin/sh
[ $PKG_MANAGER = dnf ] || apt-get update
$PKG_MANAGER install -y git
```

| Variable | Example |
|---|---|
| `DISTRO` | `debian`, `ubuntu`, `almalinux`, `rocky` |
| `DISTRO_VERSION` | `13`, `testing`, `sid`, `26.04`, `10` |
| `PKG_MANAGER` | `apt`, `dnf` |
| `INSTALL_USER` | `champ` |
| `INSTALL_HOSTNAME` | `debian-3f2a` |
| `PXECHAMP_URL` | `http://192.168.1.5:7930` |

In a cloud-config they work in `runcmd` and `bootcmd`.

A new script starts with an example. Select its lines and press Ctrl+/ to use it.

Turn on **Always on** to run a script every time. The others you tick on the page of the machine.

Put no passwords into scripts. Anybody in your network can read them.

Did a script fail? The page of the machine says which one, and **History** has the output. Everything is in
`/var/log/cloud-init-output.log` on the new system.

## Problems

- **Nothing happens:** look at the screen of the machine, it tells you what it waits for. If it is dark, the machine has too
  little RAM.
- **"PXEChamp did not hand out the post-install scripts":** restart the machine and try again.
- **The new system has no network:** the card needs firmware. Install `firmware-linux` on Debian, `linux-firmware` on the
  others, and `kernel-modules` too on Rocky Linux 10.
