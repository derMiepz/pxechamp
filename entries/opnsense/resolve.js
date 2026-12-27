// mirror/ has the images of the newest release only.
function resolve() {
  const dir = "https://pkg.opnsense.org/releases/mirror/";
  const v = semver.max([...http.get(dir).matchAll(/href="(?:\.\/)?OPNsense-(\d+(?:\.\d+)+)-dvd-amd64\.iso\.bz2"/g)].map(m => m[1]));
  const name = "OPNsense-" + v + "-dvd-amd64.iso.bz2";
  const sum = page.match(dir + "OPNsense-" + v + "-checksums-amd64.sha256", "\\(" + name.replaceAll(".", "\\.") + "\\) = (?P<sha256>[0-9a-f]{64})");
  return {version: v, url: dir + name, name: "opnsense.iso.bz2", sha256: sum.sha256};
}
