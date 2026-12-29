# pxechamp update

## Usage

```text
Usage: pxechamp update [options] [IMAGE...]

Download the newest versions of the images. Without a name: of all that you
have added. A name adds the image, too. When a download fails, the old
version stays.

Options:
  --data DIR    the data of the server (default /var/lib/pxechamp)
  -h, --help    show this help

Examples:
  sudo pxechamp update
  sudo pxechamp update --data /srv/pxechamp debian-trixie
```

It does not work while `serve` downloads something. Try again later.
