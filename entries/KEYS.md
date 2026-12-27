# The keys of the makers

PXEChamp checks the signatures of the images with the `.asc` files in this folder (`keys` in entry.yaml). It never fetches a
key. Each one is from its maker, and its fingerprint was compared with a second source that the maker does not run, or that
is not the server of the images. All compared on 2026-12-25 and 26.

| file | fingerprint | from | second source |
|---|---|---|---|
| almalinux.asc | BC5EDDCADF502C077F1582882AE81E8ACED7258B (8) | repo.almalinux.org/almalinux/RPM-GPG-KEY-AlmaLinux | distribution-gpg-keys |
| | BF18AC2876178908D6E71267D36CB86CB86B3716 (9) | repo.almalinux.org/almalinux/RPM-GPG-KEY-AlmaLinux-9 | distribution-gpg-keys |
| | EE6DB7B98F5BF5EDD9DA0DE5DEE5C11CC2A1E572 (10) | repo.almalinux.org/almalinux/RPM-GPG-KEY-AlmaLinux-10 | distribution-gpg-keys |
| alpine.asc | 0482D84022F52DF1C4E7CD43293ACD0907D9495A | alpinelinux.org/keys, alpinelinux.org/downloads | the same page as archive.org saw it on 2019-05-17 |
| archlinux.asc | 3E80CA1A8B89F69CBA57D98A76A5EF9054449A5C | archlinux.org/download names it | Debian package archlinux-keyring (the key is from there) |
| artix.asc | A574A1915CEDE31A3BFF5A68606520ACB886B428 | artixlinux.org/download.php names the last 8 digits (the key is from keyserver.ubuntu.com) | three other developers of Artix have signed it, checked with the package artix-keyring |
| cachyos.asc | 882DCFE48E2051D48E2562ABF3B607488DB35A47 | github.com/CachyOS/CachyOS-PKGBUILDS, github.com/ptr1337.gpg | a user in discuss.cachyos.org (2026-04-27) shows what pacman asks |
| clonezilla.asc | 54C0821A48715DAFD61BFCAF667857D045599AFD | drbl.org/GPG-KEY-DRBL, clonezilla.org/gpg-verify.php | the same page as archive.org saw it on 2021-05-14 |
| debian.asc | B8B80B5B623EAB6AD8775C45B7C5D7D6350947F8 (12, automatic) | ftp-master.debian.org/keys.html | package debian-archive-keyring of an installed Debian |
| | 4D64FEC119C2029067D6E791F8D2585B8783D481 (12, stable) | the same | the same |
| | 04B54C3CDCA79751B16BC6B5225629DF75B188BD (13, automatic) | the same | the same |
| | 41587F7DB8C774BCCF131416762F67A0B2C39DE4 (13, stable) | the same | the same |
| endeavouros.asc | 8F43FC374CD4CEEA19CEE323E3D8752ACDF595A1 | github.com/endeavouros-team/keyring, endeavouros.com/download | distribution-gpg-keys |
| fedora.asc | 4F50A6114CD5C6976A7F1179655A4B02F577861E (45) | fedoraproject.org/fedora.gpg, fedoraproject.org/security | distribution-gpg-keys |
| | D924B10D3E810DABDD8B56B596E7E91491211FCE (46) | the same | distribution-gpg-keys |
| freebsd.asc | 82563B84D0620EDC0DFB86413897F2E22E65AD3F | docs.freebsd.org/pgpkeys | distribution-gpg-keys |
| gentoo.asc | 13EBBDBEDE7A12775DFDB1BABB572E0E2D182910 | qa-reports.gentoo.org/output/service-keys.gpg, www.gentoo.org/downloads/signatures | sec-keys/openpgp-keys-gentoo-release in the package tree, from GitHub |
| gparted.asc | EB1DD5BF6F88820BBCF5356C8E94C9CD163E3FB0 | gparted.org/gpg-verify.php names it (the key is from keyserver.ubuntu.com) | the same page as archive.org saw it on 2021-02-02 |
| grml.asc | 33CCB136401AFEC843A3876396A87872B7EA3737 | grml.org/download | Debian package debian-keyring |
| kali.asc | 827C8569F2518CC677FECA1AED65462EC8D5E4C5 | archive.kali.org/archive-keyring.gpg, www.kali.org/blog/new-kali-archive-signing-key | keys.openpgp.org, which has checked devel@kali.org |
| kde-neon.asc | B74EA2162376765BEAC3AE4345F4C354638D1F29 | neon.kde.org/download names it (the key is from keyserver.ubuntu.com) | a user in discuss.kde.org (2025-10) shows what gpg says about an ISO |
| manjaro.asc | 3B794DE6D4320FCE594F4171279E7CF5D8D56EC8 | keys.openpgp.org, which has checked build@manjaro.org | a user in forum.manjaro.org (2021-11-23) shows what gpg says about an ISO |
| mint.asc | 27DEB15644C6B3CF3BD7D291300F846BA25BAE09 | linuxmint-installation-guide.readthedocs.io names it | distribution-gpg-keys (the key is from there) |
| omarchy.asc | 40DFB630FF42BCFFB047046CF0134EE680CAC571 | github.com/omacom/omarchy, install/preflight/pacman.sh, names it | keys.openpgp.org, which has checked pkgs@omarchy.org (the key is from there) |
| nixos/resolve.js | cache.nixos.org-1:6NCHdD59X431o0gWypbMrAURkbJ16ZPMQFGspcDShjY= | the manual of Nix, nixos.org | Debian package nix-bin |
| openbsd/resolve.js | RWSMSt0erHTctUxq2JDAgQRo64ztikp8JvQeiSPte3NZ0Geou0TkTEiE (8.0) | www.openbsd.org/80.html, github.com/openbsd/src | Debian package signify-openbsd-keys 2026.1 |
| | RWQirufSCy10G6Y9Ou9ao2R9RbhzN6E+2hgB6n0Cbj3Eq1aEssZaeHJu (8.1) | github.com/openbsd/src | the same |
| opensuse.asc | AD485664E901B867051AB15F35A2F86E29B700A4 | download.opensuse.org, repomd.xml.key of Leap | distribution-gpg-keys |
| oraclelinux.asc | 3E6D826D3FBAB389C2F38E34BC4D06A08D8B756F | yum.oracle.com/RPM-GPG-KEY-oracle-ol10, linux.oracle.com/security/gpg | distribution-gpg-keys |
| | 982231759C7467065D0CE9B2A7DD07088B4EFBE6 (backup) | the same | distribution-gpg-keys |
| proxmox.asc | F4E136C67CDCE41AE6DE6FC81140AF8F639E0C39 (12) | enterprise.proxmox.com/debian | pve.proxmox.com/wiki has the checksum of the file |
| | 24B30F06ECC1836A4E5EFECBA7BCD1420BFE778E (13) | the same | the same |
| rockylinux.asc | 7051C470A929F454CEBE37B715AF5DAC6D745A60 (8) | dl.rockylinux.org, rockylinux.org/resources/gpg-key-info | distribution-gpg-keys |
| | 21CB256AE16FC54C6E652949702D426D350D275D (9) | the same | distribution-gpg-keys |
| | FC226859C0860BF0DDB95B085B106C736FEDFC85 (10) | the same | distribution-gpg-keys |
| systemrescue.asc | 0FF11AF081E98345594812037091115F8320B897 | www.system-rescue.org/security/signing-keys | github.com/fdupoux.gpg and gitlab.com/fdupoux.gpg |
| tails.asc | A490D0F4D311A4153E2BB7CADBB802B258ACD84F | tails.net/tails-signing.key | five Debian developers have signed it, checked with the Debian package debian-keyring |
| truenas.asc | C8D62DEF767C1DB0DFF4E6EC358EAA9112CF7946 | www.truenas.com/docs names it (the key is from keyserver.ubuntu.com) | github.com/truenas/documentation |
| ubuntu.asc | 843938DF228D22F7B3742BC0D94AA3F0EFE21092 | ubuntu.com/tutorials/how-to-verify-ubuntu names it | Debian package ubuntu-keyring (the key is from there) |
| | D2EB44626FDDC30B513D5BB71A5D6C4C7DB87C81 (cloud images) | archive.ubuntu.com, package ubuntu-keyring | Debian package ubuntu-keyring |
| void/resolve.js | RWT5+SoQD+dWTeOdNuc4Q/jq2+3+jpql7+JJp4WukkxTdpsZlk2EGuPj (20250202) | github.com/void-linux/void-packages, void-release-keys | the package void-release-keys on repo-default.voidlinux.org, which has the images, too |
| zfsbootmenu/resolve.js | RWSUawlGznCLF8NxEb1EyrGpP2eIR9l7JIZgLzCdv+64uBDvfXNJm+cF | github.com/zbm-dev/zfsbootmenu, releng/keys, where the images are, too | the same file as archive.org saw it on 2025-11-25 |

distribution-gpg-keys: github.com/rpm-software-management/distribution-gpg-keys, kept by people of Red Hat, also a package of
Debian and Fedora.

## Not checked

- **Parrot** signs its list, with a key that only its own servers name: no second source found.
- **Bazzite**: the installer is that of Fedora, which is checked. Bazzite itself comes from ghcr.io on the machine, over HTTPS; its
  installer does not check the signature of that image either.
- **Slackware** signs only a list with MD5 sums, not the two files we take.
- **OPNsense** has another key for each release, on the server of the images.
- **openSUSE Tumbleweed**: a kind of signature (version 3) that the library does not read.
- Not signed: Debian Forky and Sid (daily builds), the Debian images of Quick install, Fedora Rawhide, FreeDOS, Memtest86+,
  netboot.xyz, Nobara, Rescuezilla, ShredOS, SystemRescue with ZFS, Windows.

Void and OpenBSD have another key for each release. The next one of OpenBSD is known half a year before, that of Void only
with the release.

To add or change one: compare it the same way, write it down here, and leave out the signatures of others
(`gpg --armor --export-options export-minimal --export FINGERPRINT`).
