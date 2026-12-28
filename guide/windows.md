# Windows

Install **Windows 11 Pro**, **Windows 10 Pro** or **Windows Server 2025** without a USB stick. You click through the setup as
always, at the machine or in the [web UI](clients.md#screen). All are in English, and you need your own licence.

Another language, edition or Windows? Drop its [ISO](custom.md#your-own-iso) on the page **Images**: Windows 10, 11 or Server 2016
and newer, for 64 bits. The setup asks for the edition.

| | download | needs |
|---|---|---|
| Windows 11 Pro | 6.6 GB | UEFI, TPM 2.0, 4 GB of RAM |
| Windows 10 Pro | 4.2 GB | 4 GB of RAM |
| Windows Server 2025 | 8.2 GB | 4 GB of RAM |

- Windows 10 and 11: pick "I don't have a product key", then **Pro**.
- The machine restarts during the setup. Do not touch the boot menu then, it goes on by itself.
- Want Server Core? Pick an edition without "(Desktop Experience)".
- Windows Server runs for 180 days. Do you have a key? Then run this in Windows:

  ```text
  DISM /online /Set-Edition:ServerStandard /ProductKey:XXXXX-XXXXX-XXXXX-XXXXX-XXXXX /AcceptEula
  ```

## Without a click

Pick **Quick install**, then the Windows, in the boot menu or as next boot. Open the page of the machine, pick the edition and the disk
and click **Install**. The disk is erased. At the end you see the desktop. The password is sent unencrypted.

Your own `autounattend.xml`: add it on the page **Quick install**, then pick it as **System**.

## Drivers

Windows does not know every network card. If yours is missing, the setup shows a black window with its hardware ID:

1. Search for the ID in the [Microsoft Update Catalog](https://www.catalog.update.microsoft.com) and download the driver.
2. Drop it on the page **Images**, **Windows drivers**, and click **Unpack**. A `.zip` or a folder works, too, an installer
   (`.exe`) does not.
3. Restart the machine.

Windows before 11 24H2 and Server 2025 has these drivers only during the setup. Install them again afterwards.

In a virtual machine, use an Intel E1000E network card and a SATA disk.

## Windows is not in the boot menu

Is Samba running on the server? It uses the same port, 445. Stop it, or change **Windows share port** in the settings. Another
port works only with Windows 11 24H2, Server 2025 and newer.
