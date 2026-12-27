// The bootonly ISO of the newest release that is announced: the download server has the next one
// days before, and its betas.
function resolve() {
  const releases = [...http.get("https://www.freebsd.org/where/").matchAll(/\/releases\/([0-9.]+)R\/announce/g)].map(m => m[1]);
  const v = semver.max(releases);
  const dir = "https://download.freebsd.org/releases/amd64/amd64/ISO-IMAGES/" + v + "/", name = "FreeBSD-" + v + "-RELEASE-amd64";
  const list = "https://www.freebsd.org/releases/" + v + "R/checksums/CHECKSUM.SHA256-" + name + ".asc"; // beside the ISO it is not signed
  const sum = http.signed(list).match("\\(" + name + "-bootonly\\.iso\\) = ([0-9a-f]{64})")[1];
  return {version: v, url: dir + name + "-bootonly.iso", name: "freebsd.iso", sha256: sum};
}
