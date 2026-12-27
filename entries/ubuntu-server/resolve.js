// The newest release of Ubuntu Server, LTS or not: the last one in the list that Ubuntu itself upgrades by.
function resolve() {
  const releases = [...http.get("https://changelogs.ubuntu.com/meta-release").matchAll(/^Version: (\d+\.\d+)/gm)].map(m => m[1]);
  const dir = "https://releases.ubuntu.com/" + semver.max(releases) + "/";
  const list = [...http.get(dir + "SHA256SUMS").matchAll(/ubuntu-([\d.]+)-live-server-amd64\.iso/g)].map(m => m[1]);
  const v = semver.max(list);
  return {version: v, url: dir + "ubuntu-" + v + "-live-server-amd64.iso", sumsUrl: dir + "SHA256SUMS", sigUrl: dir + "SHA256SUMS.gpg"};
}
