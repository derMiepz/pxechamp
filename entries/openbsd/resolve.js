// The CD of the newest release without the file sets: the installer gets them from the internet.
function resolve() {
  const dir = "https://cdn.openbsd.org/pub/OpenBSD/";
  const v = semver.max([...http.get(dir).matchAll(/href="(\d+\.\d)\/"/g)].map(m => m[1]));
  const list = http.signify(dir + v + "/amd64/SHA256.sig", "", [ // of 8.0 and 8.1, see entries/KEYS.md
    "RWSMSt0erHTctUxq2JDAgQRo64ztikp8JvQeiSPte3NZ0Geou0TkTEiE", "RWQirufSCy10G6Y9Ou9ao2R9RbhzN6E+2hgB6n0Cbj3Eq1aEssZaeHJu"]);
  const iso = list.match(/\((cd\d+\.iso)\) = ([0-9a-f]{64})/);
  return {version: v, url: dir + v + "/amd64/" + iso[1], name: "openbsd.iso", sha256: iso[2]};
}
