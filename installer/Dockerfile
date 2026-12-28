FROM debian:trixie-slim AS build
# all packages as they were at this moment: a build next year gives the same file
ARG SNAPSHOT
RUN rm /etc/apt/sources.list.d/* && for s in "debian trixie" "debian trixie-updates" "debian trixie-backports" "debian-security trixie-security"; do \
	set -- $s; echo "deb [check-valid-until=no] http://snapshot.debian.org/archive/$1/$SNAPSHOT $2 main non-free-firmware"; \
	done >/etc/apt/sources.list
RUN echo 'Acquire::Retries "5";' >/etc/apt/apt.conf.d/retries && apt-get update && \
	DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends attr busybox console-setup cpio dmidecode \
	firmware-bnx2 firmware-bnx2x firmware-misc-nonfree firmware-realtek/trixie-backports kbd klibc-utils \
	pci.ids qemu-utils tzdata util-linux xkb-data zstd
ADD --checksum=sha256:d842e06d93dbed90af48cb8dd10698db6f22e331fc40346bb37bbc753109edc2 \
	https://github.com/charmbracelet/gum/releases/download/v2.0.2/gum_2.0.2_Linux_x86_64.tar.gz /gum.tar.gz
COPY init lspci pack /
RUN sh /pack

FROM scratch
COPY --from=build /out/ /
