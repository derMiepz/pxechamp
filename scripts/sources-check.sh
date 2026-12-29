#!/bin/sh
# Proves that a folder of scripts/sources.sh is complete: builds our programs from nothing but it and
# compares them with those in git, and checks the source packages of Debian against their lists.
# Needs Docker. The compiler for what contains musl is that of Debian 13, in a container: another one gives other bytes.
#
#	scripts/sources-check.sh DIR
set -eu
[ $# = 1 ] || { echo "usage: scripts/sources-check.sh DIR" >&2; exit 2; }
cd "$1"
dir=$PWD
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"; docker rmi -f pxechamp-sources-check >/dev/null 2>&1 || true' EXIT
die() { echo "sources-check.sh: $*" >&2; exit 1; }

sha256sum -c --quiet SHA256SUMS
echo "ok  checksums of $(wc -l <SHA256SUMS) files"

# every file that a .dsc names is there, and every package that has a file in initrd.img has its .dsc
cd debian
for d in *.dsc; do
	awk '/^[^ ]/ { on = /^Checksums-Sha256:/ } on && /^ / { print $1 "  " $3 }' "$d" | sha256sum -c --quiet || die "$d: a file is missing or another one"
done
sed 's/^\([^ ]*\) [^ ]* [^ ]* \([^ ]*\) \([^ ]*\)$/\2=\3/' FILES | sort -u | grep -v ^firmware-nonfree= | while read -r p; do
	grep -qxF "$p" SOURCES || die "no source of $p"
done
while IFS='=' read -r p v; do
	[ -f "${p}_${v#*:}.dsc" ] || die "no $p $v"
done <SOURCES
echo "ok  $(wc -l <SOURCES) source packages of Debian"

cd "$tmp"
for a in pxechamp ipxe-v2.0.0; do tar -xzf "$dir/$a.tar.gz"; done
# iPXE as in ipxe/Dockerfile, but from the archive
mv ipxe pxechamp/ipxe/upstream
sed 's|^RUN git clone.*|COPY upstream /ipxe|; s|git apply --verbose /patches/\*.patch|for p in /patches/*.patch; do patch -p1 <$p \|\| exit 1; done|' pxechamp/ipxe/Dockerfile |
	docker build -q --platform linux/amd64 -t pxechamp-sources-check --output type=local,dest=ipxe -f - pxechamp/ipxe >/dev/null
cmp ipxe/undionly.kpxe pxechamp/ipxe/bin/undionly.kpxe
echo "ok  undionly.kpxe, the same bytes"
# only the build ID and the time of the build may differ: two numbers of 4 bytes side by side
cmp -l ipxe/snponly.efi pxechamp/ipxe/bin/snponly.efi | awk '!a { a = $1 } { b = $1 } END { exit NR > 8 || b - a > 15 }' ||
	die "snponly.efi is another one"
[ "$(wc -c <ipxe/snponly.efi)" = "$(wc -c <pxechamp/ipxe/bin/snponly.efi)" ] || die "snponly.efi has another size"
echo "ok  snponly.efi, the same but for the time of the build"

cp pxechamp/watcher/dropbear pxechamp/watcher/pxechamp-screen .
docker build -q -t pxechamp-sources-check - >/dev/null <<'END'
FROM debian:trixie
RUN apt-get update -qq && apt-get install -qqy --no-install-recommends build-essential dpkg-dev musl-tools >/dev/null
END
cat >musl-gcc <<END
#!/bin/sh
exec docker run --rm --network none --user "$(id -u):$(id -g)" -v "$tmp:$tmp" -v "$dir:$dir:ro" -w "\$PWD" pxechamp-sources-check "\${0##*/}" "\$@"
END
chmod +x musl-gcc
ln -s musl-gcc sh
./sh pxechamp/watcher/dropbear.sh "$dir"/debian/dropbear_*.dsc >/dev/null
rm sh
cmp dropbear pxechamp/watcher/dropbear
PATH="$tmp:$PATH" pxechamp/watcher/build.sh >/dev/null
cmp pxechamp-screen pxechamp/watcher/pxechamp-screen
cp pxechamp/watcher/pxechamp-screen.exe.gz .
pxechamp/watcher/windows/build.sh >/dev/null
cmp pxechamp-screen.exe.gz pxechamp/watcher/pxechamp-screen.exe.gz
echo "ok  dropbear and pxechamp-screen, the same bytes"
