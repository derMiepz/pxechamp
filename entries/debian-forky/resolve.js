// Debian Forky, from the daily builds of the installer: they load their kernel modules from
// unstable, which soon drops those of an older kernel, so the newest build is the one that works.
function resolve() {
  const base = "https://d-i.debian.org/daily-images/amd64/";
  const build = semver.max([...http.get(base).matchAll(/href="(?:\.\/)?(\d{8}-\d\d:\d\d)\/"/g)].map(m => m[1]));
  const images = base + build + "/";
  return {
    version: build.replace(/^(....)(..)(..).*/, "$1-$2-$3"),
    url: images + "netboot/netboot.tar.gz",
    sha256: page.match(images + "SHA256SUMS", "(?m)^(?P<sha>[0-9a-f]{64})  \\./netboot/netboot\\.tar\\.gz$").sha,
  };
}
