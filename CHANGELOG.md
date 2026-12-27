# Changelog

Every change of PXEChamp, newest first. For users: [RELEASE-NOTES.md](RELEASE-NOTES.md).

## Unreleased

- The boot menu comes up faster with UEFI: iPXE no longer sets the same video mode twice for the splash picture, and
  the server paints that picture as soon as a machine loads the menu.
- **Unpack** for a ZIP on the page of the UEFI Shell: it shows first which files come out of it.
- The log has a link for the first setup, so nobody has to type the setup code.
- `pxechamp serve --daemon` runs in the background, `pxechamp stop` ends it.
- The page of a machine shows its last 5 hardware tests, and what got worse.

## 0.1.0-beta.1 - 2026-12-27

- First release.
