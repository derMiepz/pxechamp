# Web UI

The first time, open the link from the log and set a password. To read the log: `docker logs pxechamp` or
`sudo journalctl -u pxechamp`.

After that the web UI is at `http://SERVER:7930/`.

Forgot your password? Run `sudo pxechamp passwd`.

## Images

Click **Add image** and pick what you want in the boot menu. PXEChamp downloads it and looks for updates every day.

A yellow triangle means that something went wrong. Point at it to see what. After a failed update the old version stays.

## API

Under **Docs**, **Tokens** you make a token for scripts. Without HTTPS it is sent unencrypted. A new password does not end tokens, delete them there.

```sh
curl -X PUT -H "Authorization: Bearer $TOKEN" -d '{"next":"systemrescue"}' http://SERVER:7930/api/v1/machines/52:54:00:12:34:56
```

## Settings

A dot on the gear means that a new version of PXEChamp is out. The upgrade restarts PXEChamp. Machines that are loading or
installing break off.

Monitoring? `/healthz` answers `ok` without a login.

The logos of the images belong to their projects. Debian logo: Copyright (c) 1999 Software in the Public Interest, Inc.
([CC BY-SA 3.0](https://creativecommons.org/licenses/by-sa/3.0/)).
