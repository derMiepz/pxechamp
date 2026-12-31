# Web UI

The first time, open the link from the log and set a password. To read the log: `docker logs pxechamp` or
`sudo journalctl -u pxechamp`.

After that the web UI is at `http://SERVER:7930/`.

Ctrl+K or the magnifying glass finds pages, machines, images, settings and this guide. It also adds machines and images, picks
the next boot of a machine, wakes it up and opens its console.

## Images

Click **Add image** and pick what you want in the boot menu. PXEChamp downloads it and looks for updates every day.

## API

Under **Docs**, **Tokens** you make a token for scripts. Without HTTPS it is sent unencrypted. A new password does not end tokens, delete them there.

```sh
curl -X PUT -H "Authorization: Bearer $TOKEN" -d '{"next":"systemrescue"}' http://SERVER:7930/api/v1/machines/52:54:00:12:34:56
```

## Settings

A dot on the gear means that a new version of PXEChamp is out. The upgrade restarts PXEChamp. Machines that are loading or
installing break off.

Monitoring? `/healthz` answers `ok` without a login.
