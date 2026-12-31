# Changelog

Every change of PXEChamp, newest first. For users: [RELEASE-NOTES.md](RELEASE-NOTES.md).

## Unreleased

- **Zero touch** (experimental), off until you turn it on in the settings: **Select** in the list of machines installs one or
  several without a question at them, with Quick install or Windows Unattended. You answer beforehand and see which disks get
  erased. It counts for one start within 24 hours, or as long as you set. The list shows how far each is.
- Machines: **Select** ticks several, for the next boot, **Wake up** and **Delete** of all of them at once.
  Before it erases the disk, the machine counts down 30 seconds in big digits: any key there or **Cancel** on its page stops it.
- The Hardware scan and Quick install also tell the serial numbers of the disks and what is on them.
- Windows Unattended waits 90 minutes for the new Windows before it says that there is no word from it. Before, it was 45.
- Windows in several languages at the same time: **Add language** on its page.
- An ISO for ARM computers: the page says that ARM is not supported. Fedora Workstation for ARM was offered as if it could start.
- CONTRIBUTING.md, and a template for pull requests: they say which AI model has helped.
- The container has a title, a description and a licence as labels.
- New image: TempleOS. It is TinkerOS, a TempleOS that is still alive, with Doom on it. Only with BIOS.
- While a system starts, its page shows a bar until its screen comes.
- Boot menu: some uploaded pictures were not shown, the menu was plain blue.
- Theme Weeb: no coloured frame around a screen that fills the window.
- New themes: Monokai, Windows 98 and Cats.
- New picture for the boot menu: Cats.
- Settings: the page always has the theme that is chosen, also when the mouse moves on quickly.
- Your own themes: a CSS file in `custom/themes/` is in the list of themes.
- Ctrl+K, or the magnifying glass: go to a page, a machine, an image, a setting or a place in the guide, add a machine or an image,
  pick the next boot, wake a machine up, open its console.
- Next boot: Hardware scan and Hardware test are below one heading, **Hardware**, as in the boot menu.
- New images: Windows Server 2022 and 2019, as a trial for 180 days, with **Setup** and **Unattended**.
- Windows 11, 10 and Server in other languages: 38 of them, 8 for Server. Pick one when you add the image, or later on its page.
- An ISO that is broken, or made to do harm, can no longer take gigabytes of memory while PXEChamp looks into it.
- The installers of Debian and Kali no longer hang at "Checking the Debian archive mirror" when the network announces IPv6 that does
  not work.
- Windows 11, 10 and Server 2025 in other languages: 38 of them, 8 for Server. Pick one when you add the image, or later on its page.
- Windows Unattended works with your own ISO, too: Windows 10, 11 or Server, with the editions that are in it.
- Images, Windows: a switch to install Windows 11 on a PC without TPM 2.0. Microsoft does not support that.
- Images, Windows: the editor for your own answer file has colours, and Ctrl+S saves. Links lead to unattend.tools
  and schneegans.de, which make such files.
- The editors open with their colours at once, also on a slow line.
- By adding a Windows you accept Microsoft's licence terms. Windows Unattended may accept them in the setup for you.
- Windows installs on VirtIO disks and network cards, as in Proxmox, with nothing to add. The drivers come from the Microsoft
  Update Catalog, together with Windows.
- Windows drivers: of several for one card, each Windows gets the one made for it. Windows 10 and other older ones keep the drivers
  of network cards and disks after the setup.
- The random password of Quick install and Windows Unattended is hidden until you click the eye, and has a button to copy it. PXEChamp
  forgets it 5 minutes after the installation, with Windows too.
- At the end of Quick install the page of the machine says how the post-install scripts went. A click opens the log of
  the last boot, which has their output under **Scripts** when one failed.
- Quick install and Windows Unattended: set the time zone under **Defaults**.
- Windows Unattended: your own answer file has a line of its own on the page of the machine, above System.
- **Discard changes** in the settings, box **Server**, too. **Save** is at the same place in every box with several fields.
- The name of your own ISO is changed at the top of its page, with the pencil.
- **Last boot**, **Log** is always there, with **PXEChamp**, **System** and **Scripts**. What has nothing in it is greyed out.
- Downloads and uploads show their speed in MB/s, the upgrade of PXEChamp also how far it is.
- `pxechamp completion --install` completes commands, options and images with Tab in bash, zsh and fish.
- `pxechamp check ./my-linux/` checks the folder of an image plugin, wherever it is. `--watch` checks it again at each save.
- Options count behind the arguments, too: `pxechamp check ./my-linux/ --data DIR`.
- `pxechamp check` says in which folder it looked and how many image plugins are there, and shows what `resolve.js` logs.
- "Your folder has the name of a built-in image" says so in plain words.
- The example for a Windows PE is the folder `winpe.example` now, and no image until you rename it to `winpe`. In it is a
  `resolve.js.example`, for a `boot.wim` on your own web server. If you have a folder `winpe` already, it stays as it is.
- `pxechamp check` and the web UI warn when a script starts a file that is not there.
- **Add machine** on the page **Machines** shows what is in the network, so a machine can get its name and its next boot before it
  has ever booted from PXEChamp. For one that is off, type its MAC. Likely PCs come first. PXEChamp looks for them every 10
  minutes, and every 30 seconds while the dialog is open. **Automatic scan** in the settings changes that
  or turns it off. Thanks to thakilla.
- A click on a column sorts the machines, the last boot first by default. On a phone there is a list to pick from.
- The boot menu shows on **Screen** after an image was started before. "No connection" came and went each second, and after a key the
  screen was gone.
- The page of a machine no longer jumps between **Screen** and **Unattended** or **Quick install** every 2 seconds, when the machine was
  deleted after an installation and came back.
- A deleted machine no longer comes back with its old installation. While an installation runs on it, it can't be deleted.
- The page of a machine no longer changes to **Quick install** by itself, its tab lights up. The tab is in the address, so a reload keeps it.
- **Wake up** instead of **Turn on**: it is there at once for every machine without a connection to PXEChamp, not only after 5 minutes of
  silence.
- A machine that is turned off in its boot menu loses its screen here after half a minute.
- In the boot menu the button beside **Next boot** is called **Start**: it starts the image at once.
- **Screen**, **Keys** for a desktop: Ctrl+Alt+Del, Alt+Tab, Alt+F4, the Windows key and Ctrl+Alt+F1 to F6, for Windows Setup Shift+F10.
- The words over a screen that is gone no longer jump at each refresh.
- Demo: Windows Unattended can be played through, also for several machines at once, and every page opens by its address.

## 0.1.0-beta.2 - 2026-12-29

- Downloads are up to three times faster on a Raspberry Pi 4 and other CPUs without instructions for AES.
- An image is ready as soon as its own files are on the disk. Before, it waited for the downloads beside it, too.
- Images that come as `.tar.xz` unpack faster.
- The files of an ISO are written to the disk once, while it downloads: Fedora, AlmaLinux, Rocky Linux, Nobara, Parrot and others
  are ready sooner, above all on a microSD card.
- Downloads of AlmaLinux show how far they are, and go on after a break.
- **Paste** on the tab **Screen**, or Ctrl+Shift+V, types a text on the machine: on a text console, on a desktop and in
  Windows Setup.
- Start a broken system: the menu comes also when the firmware has no HTTP boot, with Secure Boot from the second try
  on. The monitor says what it is doing.
- New image: Kali Linux, its graphical and its text installer.
- New image: FreeDOS, for flash tools that need DOS. Only with BIOS. Drop your files on its page, and they are there in DOS, no USB
  stick needed.
- Your own ISO can be a FreeBSD or an OPNsense, too.
- Images, Windows: your own drivers. Add a .cab, a .zip or a folder. It shows what each driver is for, and why
  Windows cannot use it.
- The boot menu comes up faster with UEFI: iPXE no longer sets the same video mode twice for the splash picture, and
  the server paints that picture as soon as a machine loads the menu.
- With BIOS, the boot menu answers at once to keys from the browser.
- **Unpack** for a ZIP or a TAR on the page of the UEFI Shell: it shows first which files come out of it. **Delete all files** empties
  the page.
- Windows drivers: the page says how many models a driver fits.
- The log has a link for the first setup, so nobody has to type the setup code.
- The log and the table of `pxechamp check` say `image` instead of `entry`: `image=debian-trixie`.
- `pxechamp serve --daemon` runs in the background, `pxechamp stop` ends it.
- At the first start `pxechamp serve` says which folder has the images and settings.
- The first line of the log has the version, the commit, the build time and the version of Go.
- The web UI says when a new version of PXEChamp is out, and upgrades it
  from the settings. With a package or a container it shows the command. **Look now** looks at once.
- The page of a machine shows its last 5 hardware tests, and what got worse.
- Each start of a machine keeps its log: click it in **History**. **Keep logs for** in the settings says how long.
- Images of your own can be a Windows PE: `${server}/client/wimboot` is wimboot, and `boot.wim` is all that you need.
- Images of your own: two more examples, `talos` for Talos Linux, a project on GitHub with checksums, and `winpe` for a Windows PE of
  your own. They come to who still has the first one, too.
- Images of your own: `http.signed` in a `resolve.js` checks signatures of OpenPGP, signify and minisign. `http.signify` stays for
  images that have it.
- Images of your own: the example `tinycore` explains each line, and the guide says what `resolve()` gives back. A login in an
  address, `https://user:password@host/file`, also goes on after a redirect on the same server, and shows in no log and no error.
- When an EFI program of an image with a `script` ends, the boot menu is back. Before, the next image in the menu started.
- New image: Home Assistant OS. It only asks for the disk, at its screen, and needs UEFI with Secure Boot off.
- The browser extension Dark Reader leaves the web UI alone, which has a dark mode of its own.
- Quick install: post-install scripts get variables such as `DISTRO` and `PKG_MANAGER`. A new script lists them, with an example to uncomment.
- Quick install tells what is in the machine, too: see **Hardware** on its page. Nothing needs to be installed for it.
- New image: Hardware scan. It shows what is in the machine, on its screen and under **Hardware** on its page, and needs only 1 GB of RAM.
  It replaces **Info only** of the hardware test. Add it under **Images**, **Hardware**.
- Ctrl+S saves a post-install script and the notes of a machine.
- New theme Weeb, with Pixie and her friends, and the splash picture Weeb.
- The settings show the log of the server.
- The settings are in order: **Logs** has all about logs, **About** the version and the look for new ones. Both save at once.
- Quick install: the page of a machine says which post-install scripts failed, with their output.
- Windows 11 Pro, 10 Pro and Server 2025 have two choices in the boot menu and as next boot: **Setup** and **Unattended**.
  Unattended installs Windows by itself after a click on the page of the machine. The ID of the image alone still starts the setup.
- Images, Windows: your own `autounattend.xml`, and defaults for Unattended.
- **Reboot** on the page of a machine also works while Windows Setup runs.
- The page **Clients** is called **Machines** now. Its addresses and the API stay. Buttons say **Delete** instead of **Remove**.
- The page **Install** is called **Quick install** now, in the bar only **Quick**. Its address stays `/install`.
- When a Linux shows no screen, the page of the machine says that it may have no driver for the network card. For Debian it says
  so after 2 minutes instead of 5.
- Clonezilla updates again: its site lets no programs in any more, so the checksums come from another server of its makers.
- With BIOS, some virtual machines did not get from the boot menu to their disk.
- Many tabs of the web UI: the seventh no longer stays empty.

## 0.1.0-beta.1 - 2026-12-27

- First release.
