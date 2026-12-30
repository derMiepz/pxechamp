# Windows

Install **Windows 11 Pro**, **Windows 10 Pro** or **Windows Server 2025** without a USB stick, at the machine or in the
[web UI](clients.md#screen). All are in English. Bring your own licence. Windows 10 and 11 also run without a key,
not activated. Windows Server 2025 is a trial for 180 days, longer with your own key. The machine needs 4 GB of RAM.

Another language, edition or Windows? Drop its [ISO](custom.md#your-own-iso) on the page **Images**: Windows 10, 11 or Server 2016
and newer, for 64 bits.

- Windows 10 and 11: pick "I don't have a product key", then **Pro**.
- The machine restarts during the setup. Do not touch the boot menu then, it goes on by itself.

## Windows Unattended

1. Pick **Unattended** in the boot menu, or as [next boot](clients.md#next-boot).
2. Open the page of the machine, pick the edition and the disk, and click **Install**. The disk is erased.
3. Wait for the desktop, 20 to 45 minutes. Nobody has to touch the machine.

By installing it you accept the licence terms of Microsoft: Unattended does not show them.

The password goes to the machine unencrypted.

Your own `autounattend.xml`: add it on the page **Images**, **Windows**, then pick it as **Answer file** on the page of the machine.

## Drivers

VirtIO network cards and disks work, in Proxmox for example. PXEChamp downloads their drivers with Windows, from Microsoft.

If the driver of a network card is missing, the setup shows a black window with its hardware ID:

1. Search for the ID in the [Microsoft Update Catalog](https://www.catalog.update.microsoft.com) and download the driver.
2. Add it under **Drivers** on the page **Images**, **Windows**, and click **Unpack**. An installer (`.exe`) does not work.
3. Restart the machine.

Each Windows gets the drivers made for it. Windows before 11 24H2 and Server 2025 takes only those of network cards and disks.

Windows is not in the boot menu? See [Problems](problems.md#windows-is-not-in-the-boot-menu).
