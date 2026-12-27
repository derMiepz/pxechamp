# iPXE

- `bin/` is our own build of [iPXE v2.0.0](https://github.com/ipxe/ipxe/tree/v2.0.0): `build.sh` makes it
  from the source with `config/`, `src/` and the patches. Licence: GPL version 2 or later. Its source is the tag
  of that repository and the files here.
- `signed/` is for machines with Secure Boot on. The files are unchanged, `signed.sh` fetches them and
  checks the downloads, and `TestSignedFiles` checks them again:

| file | from | SHA-256 |
|---|---|---|
| `snponly-signed.efi` | `x86_64-sb/snponly.efi` in `ipxeboot.tar.gz` of [iPXE v2.0.0](https://github.com/ipxe/ipxe/releases/tag/v2.0.0), signed by the iPXE project | `b1e67c3e4a1e8708ddfd0079ad4505e3a02245acb55ee9a95437ab3c507be82a` |
| `snponly-signed-shim.efi` | `ipxe-shimx64.efi` of [shim ipxe-16.1](https://github.com/ipxe/shim/releases/tag/ipxe-16.1), signed by Microsoft with the certificates of 2011 and 2023 | `5eecca2780bd49c900565e124516a1bd666ec5e012825f34991b6ba1ef2fa6cf` |
| `mmx64.efi` | MokManager of the same shim release, signed by the iPXE project | `ccb0c430608f453398c8f97004a97aadbafeade952740822bee616fff2aa9b7f` |

  The licence of this iPXE is the GPL version 2 or later, that of the shim is BSD-2-Clause
  (`signed/shim.COPYRIGHT.txt`). The source of both is in these releases.

`snponly.efi` is built by the rules for Secure Boot of the iPXE project (`bin-x86_64-efi-sb`): the build
fails when a file is in it that they do not allow to be signed (`FILE_SECBOOT`). PXEChamp signs it with the
key of the installation (`secureboot.go`). Our own `remotecon.c` says it is permitted: it sends what iPXE
prints and presses keys, and loads and starts nothing. The check of kernels and EFI programs is in the
firmware and the shim, as with the signed one.

The shim loads the file that is named like itself without `-shim`.

A new version of iPXE: set the version and the checksums in `signed.sh`, run `build.sh VERSION`, and
commit the results. Both have to be of the same version (`TestSignedFiles`). Do it soon after a security
release: updated machines then refuse the older signed file.
