# pxechamp check

Find the newest version of images, and faults in your own.

## Usage

```text
Usage: pxechamp check [options] [ENTRY...]

Find the newest version of entries (all when no ENTRY is given) without
downloading them, and faults in your own images. Exits with 1 when one fails.

Options:
  --data DIR       your own images are in DIR (default /var/lib/pxechamp)
  --entries DIR    load entries from DIR instead of the built-in ones
  -h, --help       show this help

Examples:
  pxechamp check
  pxechamp check systemrescue clonezilla
```

Useful when you write [your own images](custom.md#your-own-images).
