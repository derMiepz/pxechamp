// The newest Linux Mint, edition Cinnamon, from the mirror that its download page names. The
// checksums come from pub.linuxmint.io, the server of Linux Mint itself.
function resolve() {
  const mirror = "https://mirrors.edge.kernel.org/linuxmint/stable/";
  const v = semver.max([...http.get(mirror).matchAll(/href="(\d[\d.]*)\/"/g)].map(m => m[1]));
  const name = "/linuxmint-" + v + "-cinnamon-64bit.iso";
  return {version: v, url: mirror + v + name, sumsUrl: "https://pub.linuxmint.io/stable/" + v + "/sha256sum.txt",
    sigUrl: "https://pub.linuxmint.io/stable/" + v + "/sha256sum.txt.gpg"};
}
