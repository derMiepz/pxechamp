FROM debian:trixie AS build
RUN apt-get update && apt-get install -y --no-install-recommends \
	ca-certificates git build-essential liblzma-dev && rm -rf /var/lib/apt/lists/*
ARG VERSION
RUN git clone --depth 1 --branch "$VERSION" https://github.com/ipxe/ipxe.git /ipxe
COPY config/local/ /ipxe/src/config/local/
COPY src/ /ipxe/src/
COPY *.patch /patches/
# fails when a patch does not fit this version
RUN cd /ipxe && git apply --verbose /patches/*.patch
WORKDIR /ipxe/src
# -sb: fails when a file is in it that the iPXE project does not sign for Secure Boot (FILE_SECBOOT)
RUN make -j"$(nproc)" bin/undionly.kpxe bin-x86_64-efi-sb/snponly.efi

FROM scratch
COPY --from=build /ipxe/src/bin/undionly.kpxe /ipxe/src/bin-x86_64-efi-sb/snponly.efi /
