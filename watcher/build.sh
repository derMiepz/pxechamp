#!/bin/sh
# Builds watcher/pxechamp-screen, which is in git. Needs musl-tools, gcc and Docker. CFLAGS=-DTEST_EGL: see picture.c.
set -e
cd "$(dirname "$0")"
# The helper runs in the system of the machine, with its glibc and its libEGL. So it is built where the glibc
# is old (CentOS 7, 2.17): AlmaLinux 8 and Rocky Linux 8 have 2.28.
OLD=quay.io/pypa/manylinux2014_x86_64@sha256:f3ba30ce0e39cd5ace96fe94e47cb9c4218e99eb1bb51610ae7a13554759d6cd
docker run --rm --network none --user "$(id -u):$(id -g)" -v "$PWD:/w" -w /w "$OLD" \
	gcc -Os -s -Wall -rdynamic -Wl,--build-id=none -o pxechamp-egl egl.c -ldl
newest=$(objdump -T pxechamp-egl | grep -o 'GLIBC_[0-9.]*' | sort -uV | tail -n 1)
echo "pxechamp-egl needs $newest"
if [ "$(printf '%s\nGLIBC_2.17\n' "$newest" | sort -V | tail -n 1)" != GLIBC_2.17 ]; then
	echo "that is newer than GLIBC_2.17" >&2
	exit 1
fi
musl-gcc -static -Os -s -Wall $CFLAGS -ffunction-sections -fdata-sections -Wl,--gc-sections -Wl,--build-id=none -idirafter /usr/include -idirafter /usr/include/x86_64-linux-gnu -o pxechamp-screen watcher.c picture.c jpeg.c monitor.c
rm pxechamp-egl
ls -l pxechamp-screen
