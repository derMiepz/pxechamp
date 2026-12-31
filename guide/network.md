# Network

Turn off any other PXE server.

More than one network card? Pick one in the settings, or start PXEChamp with `--interface`.

## Ports

- udp/67, udp/4011, udp/69: network boot
- tcp/7930: web UI, boot menu, images. Change it with `--listen`
- tcp/2222: the [console](clients.md#console)
- tcp/445: Windows Setup

The boot menu, the images and your files for them need no login.

## Secure Boot

Leave it on. Turn off **Secure Boot** in the settings only if a machine does not get to the menu. Then you have to turn it off on
all your UEFI machines, too.

## Enroll the Secure Boot key

Optional, once at each machine: then you see and control its boot menu in the web UI, also while Secure Boot is on. The page of
the machine shows the steps and the fingerprint. Is it different at the machine? Turn the machine
off, somebody sent you a wrong key.

Whoever has `secureboot.pem` from the data directory can start anything on these machines.
