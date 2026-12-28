#!/bin/sh
# Collects the sources of the programs in git that PXEChamp hands out to machines, at exactly their
# versions, and their licence texts, into a new folder: what has to lie beside a public binary.
# scripts/sources-check.sh builds from it. Needs Docker, git, curl and Go; about 1 GB while it runs.
#
#	scripts/sources.sh DIR
#
# Run it after every change of these programs, too: it renews THIRD-PARTY-PROGRAMS.txt, the licence texts
# that go into the binary. A test of tools/licences fails until then.
set -eu
[ $# = 1 ] || { echo "usage: scripts/sources.sh DIR" >&2; exit 2; }
mkdir "$1"
out=$(cd "$1" && pwd)
cd "$(dirname "$0")/.."
tmp=$(mktemp -d "$out/tmp.XXXX")
trap 'rm -rf "$tmp"; docker rmi -f pxechamp-sources >/dev/null 2>&1 || true' EXIT
rule='================================================================================'
die() { echo "sources.sh: $*" >&2; exit 1; }

# PXEChamp itself: with the patches, the settings and the build scripts of the rest
git diff --quiet HEAD || die "changes that are not committed"
git archive --prefix=pxechamp/ -o "$out/pxechamp.tar.gz" HEAD

# upstream NAME TAG COMMIT: a tag of github.com/ipxe/NAME, with its submodules, checked against the commit
upstream() {
	git clone -q -c advice.detachedHead=false --depth 1 --branch "$2" --recurse-submodules --shallow-submodules "https://github.com/ipxe/$1.git" "$tmp/$1"
	[ "$(git -C "$tmp/$1" rev-parse HEAD)" = "$3" ] || die "$1 $2 is not the commit $3 any more"
	# iPXE puts the commit into its version, from this file
	find "$tmp/$1" -name .git -prune -exec rm -rf {} +
	mkdir "$tmp/$1/.git"
	echo "$3" >"$tmp/$1/.git/HEAD"
	tar -C "$tmp" --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner -cf - "$1" | gzip -9n >"$out/$1-$2.tar.gz"
}
upstream ipxe "$(cat ipxe/bin/VERSION)" 12798ec29aa8a64d8675c4378b99f5fe28447afb
upstream wimboot v2.9.0 e5875648bd52a3b915ae54933d9adf8ac763baca
upstream shim ipxe-16.1 d0367b25d04ec90d332909b99d932571f15e5a06

# The small Linux of Quick install: build it again, and take the source of every Debian package that
# has a file in it. apt checks the signatures and checksums of Debian.
docker build -q --platform linux/amd64 --target build --build-arg "SNAPSHOT=$(sed -n 's/^SNAPSHOT=${1:-\(.*\)}$/\1/p' installer/build.sh)" -t pxechamp-sources installer >/dev/null
mkdir "$out/debian" "$tmp/licences"
# the GRUB and shim of entries/start-system, from Debian forky
forky='grub2=2.14-5
grub-efi-amd64-signed=1+2.14+5
shim=16.1-2
shim-signed=1.51'
docker run --rm -i -v "$out/debian:/debian" -v "$tmp/licences:/licences" -e "OWNER=$(id -u):$(id -g)" \
	-e "WANT=$(sha256sum <entries/quick-install/initrd.img)" -e "DROPBEAR=$(cat watcher/VERSION)" -e MUSL=1.2.5-3.1~deb13u1 -e "FORKY=$forky" -e "FORKY_SNAPSHOT=$(sed -n 's/^SNAPSHOT=//p' scripts/start-system.sh)" pxechamp-sources sh -eu <<'END'
[ "$(sha256sum </out/initrd.img)" = "$WANT" ] || { echo "installer/ does not give the initrd.img in git" >&2; exit 1; }
# which package has a file with this content?
cat /var/lib/dpkg/info/*.list | sort -u | while read -r f; do [ ! -f "$f" ] || [ -L "$f" ] || echo "$f"; done | tr '\n' '\0' | xargs -0 sha256sum | sort >/tmp/have
for l in /var/lib/dpkg/info/*.list; do p=$(basename "$l" .list); sed "s|^|$p |" "$l"; done >/tmp/owner
cd /root-fs
find . -type f ! -path './keymaps/*' ! -path ./layouts ! -path ./zones ! -path ./etc/passwd ! -path ./init ! -path ./bin/lspci ! -path ./share/misc/pci.ids ! -path ./bin/gum | sort | while read -r f; do
	from=$(grep "^$(sha256sum <"$f" | cut -d' ' -f1)" /tmp/have | head -n 1 | cut -c 67-)
	[ -n "$from" ] || { echo "$f is from no package" >&2; exit 1; }
	p=$(awk -v f="$from" '{ n = $1; sub(/^[^ ]* /, "") } $0 == f { print n; exit }' /tmp/owner)
	echo "$f $p $(dpkg-query -W -f '${Version} ${source:Package} ${source:Version}' "$p")"
done >/debian/FILES
# the keymaps come from xkb-data, the names of the time zones from tzdata, those for lspci from pci.ids
packages="$(cut -d' ' -f2 /debian/FILES | sort -u) xkb-data tzdata pci.ids"
for p in $packages; do
	cp -L "/usr/share/doc/$(basename "$p" :amd64)/copyright" "/licences/$(dpkg-query -W -f '${source:Package}' "$p").txt"
done
mkdir /licences/common-licenses # the texts that those point to
find /usr/share/common-licenses -type f -exec cp {} /licences/common-licenses/ \; # GPL, LGPL and GFDL are links to the newest
cp /root-fs/bin/gum /licences/
sed -i 's/^deb \(.*\) non-free-firmware$/deb-src \1/' /etc/apt/sources.list # no firmware: it has no source
echo "deb-src [check-valid-until=no] http://snapshot.debian.org/archive/debian/$FORKY_SNAPSHOT forky main" >>/etc/apt/sources.list
apt-get -qq update
{
	dpkg-query -W -f '${source:Package}=${source:Version}\n' $packages | grep -v ^firmware-nonfree
	dpkg-query -W -f '${Built-Using}, ${Static-Built-Using}\n' $packages | tr ',' '\n' | sed -n 's/^ *\([^ ]*\) (= \([^)]*\)).*/\1=\2/p'
	echo "dropbear=$DROPBEAR"
	echo "musl=$MUSL"
	echo "$FORKY"
} | sort -u >/debian/SOURCES
cd /debian
apt-get -qq -o APT::Sandbox::User=root source --download-only $(cat SOURCES)
chown -R "$OWNER" /debian /licences
END
n=$(ls "$out"/debian/*.dsc | wc -l)
[ "$n" = "$(wc -l <"$out/debian/SOURCES")" ] || die "$n source packages, but debian/SOURCES has another number"

# the licence texts of what is not from Debian; the Go modules of gum are those that the program names
l=$tmp/licences
text() { # text ARCHIVE NAME PATTERN...: the files of that name in it
	a=$1 n=$2
	shift 2
	tar -xOf "$a" --wildcards "$@" >"$l/$n.txt"
}
text "$out"/ipxe-*.tar.gz ipxe 'ipxe/COPYING*'
text "$out"/wimboot-*.tar.gz wimboot wimboot/LICENSE.txt
text "$out"/shim-*.tar.gz shim shim/COPYRIGHT shim/gnu-efi/README.efilib
# the OpenSSL in it comes without its LICENSE, but both licences are at the top of this file
tar -xOf "$out"/shim-*.tar.gz shim/Cryptlib/OpenSSL/crypto/cryptlib.c | sed '/^#include/,$d' >>"$l/shim.txt"
text "$out"/debian/dropbear_*.orig.tar.bz2 dropbear '*/LICENSE'
text "$out"/debian/musl_*.orig.tar.gz musl '*/COPYRIGHT'
cp entries/uefi-shell/License.txt "$l/uefi-shell.txt"
text "$out"/debian/grub2_*.debian.tar.xz grub2 debian/copyright
text "$out"/debian/shim_*.debian.tar.xz shim-debian debian/copyright
chmod +x "$l/gum"
go version -m "$l/gum" | awk '$1 == "mod" || $1 == "dep" { print $2 "@" $3 }' | while read -r m; do
	dir=$(cd "$tmp" && GOFLAGS=-mod=mod go mod download -json "$m" | sed -n 's/^\t"Dir": "\(.*\)",$/\1/p')
	printf '\n===== %s\n\n' "$m"
	find "$dir" -maxdepth 1 -type f \( -iname 'licen[cs]e*' -o -iname 'copying*' -o -iname 'notice*' \) | LC_ALL=C sort | xargs -r -d '\n' cat | grep . || die "no licence in $m"
done >"$l/gum.txt"
cat "$(go env GOROOT)/LICENSE" >>"$l/gum.txt"
rm "$l/gum"
mv "$l" "$out/licences"

# all of them in one file, with the checksums of the programs that it was made for
programs="entries/quick-install/initrd.img entries/start-system/secure.img entries/start-system/start.efi entries/start-system/start.0 entries/uefi-shell/shellx64.efi ipxe/bin/VERSION ipxe/signed/mmx64.efi ipxe/signed/snponly-signed-shim.efi ipxe/signed/snponly-signed.efi watcher/dropbear windows/wimboot"
(
	echo "The licence texts of the programs that PXEChamp sends to the machines that boot."
	echo "Made by scripts/sources.sh, do not edit. THIRD-PARTY.md lists the programs. Of these files:"
	echo
	sha256sum $programs
	echo
	echo "The texts named /usr/share/common-licenses/... are at the end; GPL, LGPL and GFDL without a number are version 3, 3 and 1.3."
	cd "$out/licences"
	export LC_ALL=C # the order of the files
	for f in *.txt common-licenses/*; do
		printf '\n%s\n%s\n%s\n\n' "$rule" "$f" "$rule"
		cat "$f"
	done
) >"$out/THIRD-PARTY-PROGRAMS.txt"

(cd "$out" && find . -type f ! -path './tmp.*' ! -name SHA256SUMS | LC_ALL=C sort | xargs sha256sum >SHA256SUMS)
du -sh "$out"
cmp -s "$out/THIRD-PARTY-PROGRAMS.txt" THIRD-PARTY-PROGRAMS.txt || {
	cp "$out/THIRD-PARTY-PROGRAMS.txt" .
	die "THIRD-PARTY-PROGRAMS.txt has changed: commit it, and run this again for an archive that has it"
}
