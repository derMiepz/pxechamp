# pxechamp self-upgrade

Replace this program by the newest release.

## Usage

```text
Usage: pxechamp self-upgrade [options]

Replace this program by the newest release.

Options:
  --check       only say whether there is a newer release
  -y, --yes     do not ask
  -h, --help    show this help

Examples:
  sudo pxechamp self-upgrade
  pxechamp self-upgrade --check
```

You can also upgrade in the [web UI](web.md#settings).

Restart `pxechamp serve` afterwards. If the new one does not start, rename
`pxechamp.old` beside it back to `pxechamp`.
