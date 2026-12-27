# pxechamp serve

Serve PXE clients and the web UI until stopped.

## Usage

```text
Usage: pxechamp serve [options]

Serve ProxyDHCP, TFTP, the boot files and the web UI until stopped.
Needs root or CAP_NET_BIND_SERVICE for the ports below 1024.

Options:
  --data DIR          keep data in DIR (default /var/lib/pxechamp)
  --listen ADDR       serve HTTP on ADDR (default :7930)
  --interface NAME    answer PXE clients on NAME
                      (default: the interface of the default route)
  --entries DIR       load entries from DIR instead of the built-in ones
  --daemon            run in the background, with the log in DATA/pxechamp.log
  -h, --help          show this help

Downloads the entries that are on and not installed yet at start, then
updates them daily (04:00, set in the web UI).

Examples:
  sudo pxechamp serve
  sudo pxechamp serve --daemon
  sudo pxechamp serve --interface eth1 --listen 192.168.1.10:8080
```

With `--daemon` it runs in the background until you [stop](stop.md) it. After a reboot, start it again.
To have it start by itself, install the package.

The first time, open the link from the log to set the password of the [web UI](web.md).

Installed from a package it runs by itself. Its options are in
`/etc/default/pxechamp`, its log shows `sudo journalctl -u pxechamp`.
