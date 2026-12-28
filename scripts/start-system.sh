#!/bin/sh
# Makes the programs in entries/start-system from the GRUB and the shim of Debian: our own GRUB, with
# grub.cfg inside (start.efi, start.0), and a disk with the signed ones for Secure Boot, unchanged
# (secure.img). Needs Docker. One module, net, is built from the source with start-system.patch.
# Run it after every change of the .cfg files there. For a newer GRUB: another SNAPSHOT, and the
# versions in scripts/sources.sh.
set -e
SNAPSHOT=20261220T000000Z
cd "$(dirname "$0")/../entries/start-system"
docker run --rm -i --platform linux/amd64 -v "$PWD:/out" -v "$PWD/../../scripts/start-system.patch:/net.patch:ro" -e SNAPSHOT=$SNAPSHOT -e "OWNER=$(id -u):$(id -g)" debian:trixie-slim sh -e <<'END'
rm /etc/apt/sources.list.d/*
echo "deb [check-valid-until=no] http://snapshot.debian.org/archive/debian/$SNAPSHOT forky main" >/etc/apt/sources.list
sed 's/^deb /deb-src /' /etc/apt/sources.list >/etc/apt/sources.list.d/source.list
echo 'Acquire::Retries "5";' >/etc/apt/apt.conf.d/retries
apt-get -qq update
cd /tmp
apt-get -qq -o APT::Sandbox::User=root download grub2-common grub-common grub-efi-amd64-bin grub-efi-amd64-signed grub-pc-bin shim-signed
for f in *.deb; do dpkg -x "$f" x; done
apt-get -qq install -y --no-install-recommends binutils liblzma5 libdevmapper1.02.1 mtools \
	dpkg-dev gcc libc6-dev make bison flex gawk python3 autoconf automake autopoint gettext pkg-config patch >/dev/null 2>&1
grub=/tmp/x/usr/lib/grub
apt-get -qq -o APT::Sandbox::User=root source grub2 >/dev/null 2>&1
(
	cd grub2-*/
	patch -p1 </net.patch
	{ ./autogen.sh && ./configure --with-platform=efi --target=x86_64 --disable-werror && make -C grub-core -j4 net.mod; } >/tmp/log 2>&1 || { tail -n 30 /tmp/log; exit 1; }
	cp grub-core/net.mod $grub/x86_64-efi/
)
bin=/tmp/x/usr/bin
$bin/grub-script-check /out/grub.cfg
$bin/grub-script-check /out/kernels.cfg
tar -C /out --sort=name --mtime=@0 --owner=0 --group=0 --mode=644 -cf mem.tar grub.cfg kernels.cfg
# on UEFI GRUB looks for its files where the firmware got it from
printf 'set prefix=(memdisk)\nnormal (memdisk)/grub.cfg\n' >start.cfg
# all_video without the drivers for the graphics cards of VMs: after them the screen of Linux is garbled
video() { # FOLDER DRIVERS
	for m in $2; do printf '%s\0' "$m"; done >deps
	objcopy --update-section .moddeps=deps "$1/all_video.mod"
	sed -i "s/^all_video:.*/all_video: $2/" "$1/moddep.lst"
}
video $grub/x86_64-efi efi_gop
video $grub/i386-pc "vbe vga"
# All that the grub.cfg of a distribution asks for, too. Not bli: it wants to know the disk that GRUB
# came from, and without one GRUB stops.
modules="memdisk tar normal configfile echo test true regexp search search_fs_uuid search_fs_file search_label
	linux chain boot reboot halt password password_pbkdf2 minicmd cat ls sleep loadenv keystatus serial blsuki
	gzio xzio zstdio lzopio part_gpt part_msdos ext2 btrfs xfs f2fs fat ntfs diskfilter lvm mdraid09 mdraid1x raid5rec raid6rec
	cryptodisk luks luks2 argon2 pbkdf2 gcry_rijndael gcry_sha256 gcry_sha512 gcry_sha1
	gfxterm gfxmenu gettext font png jpeg tga all_video net http"
$bin/grub-mkimage -d $grub/x86_64-efi -O x86_64-efi -m mem.tar -c start.cfg -p '(memdisk)' -o /out/start.efi $modules efinet efi_gop efifwsetup tpm
$bin/grub-mkimage -d $grub/i386-pc -O i386-pc-pxe -m mem.tar -c start.cfg -p '(memdisk)' -o /out/start.0 $modules pxe biosdisk vbe vga linux16 ntldr
mkdir -p d/EFI/BOOT d/boot/grub d/.disk
cp x/usr/lib/shim/shimx64.efi.signed d/EFI/BOOT/BOOTX64.EFI
cp $grub/x86_64-efi-signed/gcdx64.efi.signed d/EFI/BOOT/grubx64.efi
cp /out/grub.cfg /out/kernels.cfg d/boot/grub/
echo PXEChamp >d/.disk/info # by this file the signed GRUB knows its disk
find d -exec touch -d @315532800 {} + # FAT begins in 1980
rm -f /out/secure.img
export TZ=UTC SOURCE_DATE_EPOCH=315532800
mformat -C -i /out/secure.img -T 8192 -h 16 -s 32 -N 0 ::
mcopy -s -m -i /out/secure.img d/EFI d/boot d/.disk ::
cd /out
chmod 644 start.efi start.0 secure.img
chown "$OWNER" start.efi start.0 secure.img
END
sha256sum start.efi start.0 secure.img
