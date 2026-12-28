# Network

Your router stays as it is. Give PXEChamp a fixed address, and turn off any other PXE server.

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

With Secure Boot on, the web UI cannot show the boot menu until the machine knows the Secure Boot key of PXEChamp.
You do this once, at the machine:

1. Open the page of the machine in the web UI. You need the fingerprint there.
2. Pick "Enroll the Secure Boot key of PXEChamp" in the boot menu and press `e`.
3. Press any key when the blue screen comes. You have 10 seconds.
4. Pick "Enroll key from disk", "iPXE", `pxechamp.cer`.
5. Pick "View key 0" and compare the fingerprint. Is it different? Turn the machine off, somebody sent you a wrong Secure Boot key.
6. Pick "Continue", "Yes", "Reboot".

Whoever has `secureboot.pem` from the data directory can start anything on these machines.
