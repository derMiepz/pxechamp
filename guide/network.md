# Network

Your router stays as it is. Turn off any other PXE server.

Recommended: give PXEChamp a fixed address, so that you always find the web UI.

More than one network card? Pick the right one in the settings, or start PXEChamp with `--interface`.

## Ports

| port | for |
|---|---|
| udp/67, udp/4011, udp/69 | network boot |
| tcp/7930 | web UI, boot menu, images. Change it with `--listen` |
| tcp/2222 | the [console](clients.md#console) |
| tcp/445 | Windows Setup |

The boot menu, the images and your files for them need no login.

## Secure Boot

Leave it on. The boot menu shows which images need it off.

Turn off **Secure Boot** in the settings only if a machine does not get to the menu. Then you have to turn it off on all your
UEFI machines, too.

Some new machines refuse Ubuntu, Linux Mint, Rescuezilla, AlmaLinux 8, Rocky Linux 8 and Oracle Linux 10: they only know the
Microsoft certificate of 2023. Turn off Secure Boot there.

## Enroll the Secure Boot key

Optional: with the key you see the boot menu in the web UI and control it from there, also while Secure Boot is on. Images start
without it, too.

You do this once, at the machine. Its page in the web UI shows the steps and the fingerprint. Is it different at the machine? Turn
the machine off, somebody sent you a wrong Secure Boot key.

Whoever has `secureboot.pem` from the data directory can start anything on these machines.
