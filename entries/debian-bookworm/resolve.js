// The netboot installer of Debian Bookworm; its version is that of the point release. InRelease is
// signed and has the checksum of the list of the installer.
function resolve() {
  const dist = "https://deb.debian.org/debian/dists/bookworm/", images = "main/installer-amd64/current/images/";
  const release = http.signed(dist + "InRelease");
  const sums = http.get(dist + images + "SHA256SUMS", release.match("\n ([0-9a-f]{64}) +\\d+ " + images + "SHA256SUMS\n")[1]);
  return {
    version: release.match(/\nVersion: (\S+)\n/)[1],
    url: dist + images + "netboot/netboot.tar.gz",
    sha256: sums.match(/^([0-9a-f]{64})  \.\/netboot\/netboot\.tar\.gz$/m)[1],
  };
}
