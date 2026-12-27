// Ubuntu Desktop 26.04 LTS, with its newest point release.
function resolve() {
  const dir = "https://releases.ubuntu.com/26.04/";
  const list = [...http.get(dir + "SHA256SUMS").matchAll(/ubuntu-([\d.]+)-desktop-amd64\.iso/g)].map(m => m[1]);
  const v = semver.max(list);
  return {version: v, url: dir + "ubuntu-" + v + "-desktop-amd64.iso", sumsUrl: dir + "SHA256SUMS", sigUrl: dir + "SHA256SUMS.gpg"};
}
