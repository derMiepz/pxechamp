# pxechamp check

## Usage

```text
Usage: pxechamp check [options] [IMAGE...]

Look for new versions of the images without downloading them. Without a
name: of all. Finds faults in your image plugins, too. Exits with 1 when
one fails.

Options:
  --data DIR    the data of the server (default /var/lib/pxechamp)
  -h, --help    show this help

Examples:
  pxechamp check
  pxechamp check systemrescue clonezilla
```

Useful when you write [image plugins](custom.md#image-plugins).
