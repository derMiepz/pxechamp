// The newest monthly ISO: version and checksum from archlinux.org, the file from the mirror of Arch itself.
function resolve() {
  const list = http.json("https://archlinux.org/releng/releases/json/");
  const v = list.latest_version;
  return {
    version: v,
    url: "https://geo.mirror.pkgbuild.com/iso/" + v + "/archlinux-" + v + "-x86_64.iso",
    sha256: list.releases.find(r => r.version == v).sha256_sum,
    sigUrl: "https://archlinux.org/iso/" + v + "/archlinux-" + v + "-x86_64.iso.sig",
  };
}
