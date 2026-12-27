#!/bin/sh
# Builds watcher/dropbear, which is in git, from the newest source package of Debian 13 with its
# security fixes: only public keys, no forwarding. Needs musl-tools and dpkg-dev, no root.
# dropbear.sh FILE.dsc builds from that source package instead, without the network.
set -e
out=$(cd "$(dirname "$0")" && pwd)
dsc=${1:+$(realpath "$1")}
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cd "$tmp"
if [ "$dsc" ]; then
	dpkg-source --no-check -x "$dsc" dropbear-src >/dev/null
else
	mkdir -p lists/partial cache/archives/partial
	cat >debian.sources <<END
Types: deb-src
URIs: http://deb.debian.org/debian
Suites: trixie
Components: main
Signed-By: /usr/share/keyrings/debian-archive-keyring.pgp

Types: deb-src
URIs: http://deb.debian.org/debian-security
Suites: trixie-security
Components: main
Signed-By: /usr/share/keyrings/debian-archive-keyring.pgp
END
	apt="apt-get -qq -o Dir::Etc::sourcelist=$tmp/debian.sources -o Dir::Etc::sourceparts=/dev/null -o Dir::State::lists=$tmp/lists -o Dir::Cache=$tmp/cache"
	$apt update
	$apt source dropbear
fi
cd dropbear-*/
head -n 1 debian/changelog | sed 's/.*(\(.*\)).*/\1/' >"$out/VERSION"
for o in DROPBEAR_SVR_PASSWORD_AUTH DROPBEAR_SVR_LOCALTCPFWD DROPBEAR_SVR_REMOTETCPFWD DROPBEAR_SVR_LOCALSTREAMFWD DROPBEAR_SVR_AGENTFWD DROPBEAR_X11FWD DROPBEAR_DSS DROPBEAR_SFTPSERVER DO_MOTD; do
	echo "#define $o 0"
done >localoptions.h
# it has the random numbers of the kernel; SELinux forbids it these files, and a desktop shows that as an alarm
sed -i '/"\/proc\/net\//d' src/dbrandom.c
./configure --quiet --host=x86_64-linux-musl CC="musl-gcc -idirafter /usr/include -idirafter /usr/include/x86_64-linux-gnu" CFLAGS=-Os --enable-static --disable-zlib \
	--disable-pam --disable-syslog --disable-lastlog --disable-utmp --disable-utmpx --disable-wtmp --disable-wtmpx --disable-loginfunc >/dev/null
make -j8 PROGRAMS="dropbear dropbearkey" MULTI=1 STATIC=1 >make.log 2>&1 || { tail -n 30 make.log; exit 1; }
strip dropbearmulti
cp dropbearmulti "$out/dropbear"
ls -l "$out/dropbear"
