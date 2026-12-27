# pxechamp update

Update entries once.

## Usage

```text
Usage: pxechamp update [options] [ENTRY...]

Update entries once: download the newest version of each (all that are
on when no ENTRY is given), verify and extract it, and switch to it. A
named ENTRY is turned on. An entry that fails keeps its installed version.

Options:
  --data DIR       keep data in DIR (default /var/lib/pxechamp)
  --entries DIR    load entries from DIR instead of the built-in ones
  -h, --help       show this help

Examples:
  sudo pxechamp update
  sudo pxechamp update --data /srv/pxechamp debian-trixie
```

It does not work while `serve` downloads something. Try again later.
