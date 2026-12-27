// The graphical netboot installer, which has the one for text, too. Kali is rolling: current/ leads to the
// newest build, and the modules of its kernel are on the mirrors only until the next one.
function resolve() {
  const root = "https://http.kali.org/dists/";
  const at = http.location(root + "kali-rolling/main/installer-amd64/current/images/SHA256SUMS");
  const build = decodeURIComponent(at).match(/\/installer-amd64\/((\d{4})(\d\d)(\d\d)[^\/]*)\//);
  const images = root + "kali-dev/main/installer-amd64/" + build[1] + "/images/";
  const sums = http.signed(images + "SHA256SUMS", images + "SHA256SUMS.gpg");
  return {
    version: build.slice(2).join("-"),
    url: images + "netboot/gtk/netboot.tar.gz",
    sha256: sums.match(/^([0-9a-f]{64})  \.\/netboot\/gtk\/netboot\.tar\.gz$/m)[1],
  };
}
