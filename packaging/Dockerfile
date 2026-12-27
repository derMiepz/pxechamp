# Everything of a release that gets built. scripts/release.sh runs it with the commit as its
# context (git archive), never the working tree. Images by digest, downloads by checksum.
ARG DEBIAN=debian:trixie-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979
ARG NODE=node:26-trixie-slim@sha256:a74d637856659a6f5bb7e8e815a0c9c0be1901711ae0d0279c1e8a53e8d0c27e
# go.mod's
ARG GO_VERSION=1.27.5
ARG GO_SHA256=174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91
ARG NFPM_VERSION=2.49.0
ARG NFPM_SHA256=2afaa5ffb5e3493402e31e7c67a5a1fb42133e3f66fc315ca0051934125561c7

FROM ${NODE} AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund --ignore-scripts
COPY . /src
RUN --network=none npm run prepare && npm run build

FROM ${DEBIAN} AS go
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates && rm -rf /var/lib/apt/lists/*
ARG GO_VERSION
ARG GO_SHA256
ADD --checksum=sha256:${GO_SHA256} https://go.dev/dl/go${GO_VERSION}.linux-amd64.tar.gz /tmp/go.tar.gz
RUN tar -C /usr/local -xzf /tmp/go.tar.gz && rm /tmp/go.tar.gz
ENV PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=local CGO_ENABLED=0 GOFLAGS=-buildvcs=false
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/build web/build
ARG VERSION
ARG COMMIT
ARG SOURCE_DATE_EPOCH
RUN --network=none VERSION=$VERSION COMMIT=$COMMIT SKIP_WEB=1 scripts/build.sh all

FROM ${DEBIAN} AS packages
ARG NFPM_VERSION
ARG NFPM_SHA256
ADD --checksum=sha256:${NFPM_SHA256} https://github.com/goreleaser/nfpm/releases/download/v${NFPM_VERSION}/nfpm_${NFPM_VERSION}_Linux_x86_64.tar.gz /tmp/nfpm.tar.gz
RUN tar -xzf /tmp/nfpm.tar.gz -C /usr/local/bin nfpm
WORKDIR /pkg
COPY packaging LICENSE ./
COPY --from=web /src/web/build/THIRD-PARTY.txt ./
COPY --from=go /src/build ./
ARG VERSION
ARG SOURCE_DATE_EPOCH
RUN --network=none set -e; \
	gzip -9n THIRD-PARTY.txt; \
	./pxechamp-linux-amd64 package-files files; \
	gzip -9n files/man?/*; \
	find . -exec touch -h -d "@$SOURCE_DATE_EPOCH" {} +; \
	mkdir /out; \
	for a in amd64:x86_64 arm64:aarch64; do \
		export ARCH=${a%:*}; \
		nfpm package -p deb -t /out/pxechamp_${VERSION}_$ARCH.deb; \
		nfpm package -p rpm -t /out/pxechamp-$VERSION-1.${a#*:}.rpm; \
		cp -p pxechamp-linux-$ARCH /out/pxechamp-$VERSION-linux-$ARCH; \
	done

FROM scratch AS out
COPY --from=packages /out/ /
