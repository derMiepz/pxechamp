// The newest stable version from the download page. Its kernel is that of Debian, but the ISO has no
// shim: that one comes from the installer of Debian.
function resolve() {
  const m = page.match("https://grml.org/download/",
    "https://download\\.grml\\.org/grml-full-(?P<v>[0-9]{4}\\.[0-9]{2})-amd64\\.iso");
  const dist = "https://deb.debian.org/debian/dists/trixie/", images = "main/installer-amd64/current/images/";
  const sums = http.get(dist + images + "SHA256SUMS",
    http.signed(dist + "InRelease").match("\n ([0-9a-f]{64}) +\\d+ " + images + "SHA256SUMS\n")[1]);
  return {version: m.v, files: [
    {url: m[0], sigUrl: m[0] + ".asc"},
    {url: dist + images + "netboot/netboot.tar.gz", sha256: sums.match(/^([0-9a-f]{64})  \.\/netboot\/netboot\.tar\.gz$/m)[1]},
  ]};
}
