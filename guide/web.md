# Web UI

The first time, open the link from the log and set a password. The log shows `docker logs pxechamp` or
`sudo journalctl -u pxechamp`:

```text
Open this link to set the admin password:
http://192.168.1.10:7930/#setup=1234-5678
```

After that the web UI is at `http://SERVER:7930/`.

Forgot your password? Run `sudo pxechamp passwd`.

## Images

Click **Add image** and pick what you want in the boot menu. PXEChamp downloads it and looks for updates every day.
Or drop [your own ISO](custom.md#your-own-iso) on the page.

Click an image to update it now, add [kernel arguments](entries.md#kernel-arguments) or delete it.
**Delete** takes it out of the boot menu and deletes its files.

A yellow triangle means that something went wrong. Point at it to see what. After a failed update you still have the old version.

## API

Under **Docs**, **Tokens** you make a token for scripts: Read only sees things, Control can also set the next boot, start it, turn on and reboot machines and update images. Without HTTPS it is sent unencrypted. A new password does not end tokens, delete them there.

```sh
curl -X PUT -H "Authorization: Bearer $TOKEN" -d '{"next":"systemrescue"}' http://SERVER:7930/api/v1/machines/52:54:00:12:34:56
```

## Settings

- **Menu timeout**: how long the boot menu waits before the machine starts from its disk. With 0 it waits forever.
- **Splash pictures**: the background of the boot menu. PNG, 1024 x 768. Turn on several to get a random one at each boot.
- **Logs**: how long the log of each start is there. **Server log** is what PXEChamp did since it was started,
  **Errors only** shows what went wrong.
- **About**: the version and where the data is.

A dot on the gear means that a new version of PXEChamp is out. The settings show what to do: click **Upgrade**, or copy
the command. The upgrade restarts PXEChamp. Machines that are loading or installing break off.

PXEChamp looks once a day. To turn that off: **About**, **Look for new versions of PXEChamp**. **Look now** looks at once.

Monitoring? `/healthz` answers `ok` without a login.

The logos of the images belong to their projects. Debian logo: Copyright (c) 1999 Software in the Public Interest, Inc.
([CC BY-SA 3.0](https://creativecommons.org/licenses/by-sa/3.0/)).
