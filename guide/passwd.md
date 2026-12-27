# pxechamp passwd

Set the admin password of the web UI.

## Usage

```text
Usage: pxechamp passwd [options]

Set the admin password of the web UI and log out every session.
Asks for it twice on the terminal.

Options:
  --data DIR    keep data in DIR (default /var/lib/pxechamp)
  --stdin       read the password from the first line of stdin
  -h, --help    show this help

Examples:
  sudo pxechamp passwd
  echo "$PASSWORD" | sudo pxechamp passwd --stdin
```

You do not have to stop `serve` for this.
