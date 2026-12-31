# The container, made of the programs of a release (release.sh publish programs)
FROM gcr.io/distroless/static-debian13@sha256:4c2cd1dee442c9a99924a378c7c126fac8fef14771579ef567c3f2bdd7a5122a
LABEL org.opencontainers.image.title="PXEChamp" \
	org.opencontainers.image.description="Boot and install PCs over the network" \
	org.opencontainers.image.documentation="https://github.com/wubbl0rz/pxechamp/tree/master/guide" \
	org.opencontainers.image.licenses="GPL-3.0-only"
ARG TARGETARCH
COPY pxechamp-linux-$TARGETARCH /usr/bin/pxechamp
VOLUME /var/lib/pxechamp
ENTRYPOINT ["/usr/bin/pxechamp"]
CMD ["serve"]
