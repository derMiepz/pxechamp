# pxechamp start

## Usage

```text
Usage: pxechamp start [options]

Run the server in the background until pxechamp stop. The log is in
DATA/pxechamp.log.

Options:
  --data DIR          keep data in DIR (default /var/lib/pxechamp)
  --listen ADDR       serve HTTP on ADDR (default :7930)
  --interface NAME    answer machines on NAME
                      (default: the interface of the default route)
  -h, --help          show this help

Examples:
  sudo pxechamp start
  sudo pxechamp start --interface eth1 --listen 192.168.1.10:8080
```

After a reboot, start it again. With a package it starts by itself.
