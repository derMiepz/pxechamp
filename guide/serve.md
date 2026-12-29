# pxechamp serve

## Usage

```text
Usage: pxechamp serve [options]

Serve ProxyDHCP, TFTP, the boot files and the web UI until stopped.
Needs root or CAP_NET_BIND_SERVICE for the ports below 1024.

Options:
  --data DIR          keep data in DIR (default /var/lib/pxechamp)
  --listen ADDR       serve HTTP on ADDR (default :7930)
  --interface NAME    answer machines on NAME
                      (default: the interface of the default route)
  --daemon            the same as pxechamp start
  -h, --help          show this help

Downloads the images that you have added, and updates them daily (04:00,
set in the web UI).

Examples:
  sudo pxechamp serve
  sudo pxechamp serve --interface eth1 --listen 192.168.1.10:8080
```

To run it in the background: [pxechamp start](start.md).

The first time, open the link from the log to set the password of the [web UI](web.md).

Installed from a package it runs by itself. Its options are in
`/etc/default/pxechamp`. To read the log: `sudo journalctl -u pxechamp`.
