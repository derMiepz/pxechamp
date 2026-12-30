# pxechamp check

## Usage

```text
Usage: pxechamp check [options] [IMAGE | FOLDER]...

Look for new versions of the images without downloading them, and for
faults in your image plugins. Without a name: of all. Exits with 1 when
one fails.

FOLDER is the folder of one image plugin, anywhere on this machine.

Options:
  --data DIR    the data of the server (default /var/lib/pxechamp)
  --watch       check image plugins again at each save, until Ctrl+C
  -h, --help    show this help

Examples:
  pxechamp check
  pxechamp check systemrescue clonezilla
  pxechamp check --watch ./my-linux/
```

For [image plugins](custom.md#check-your-plugin) of your own, too.
