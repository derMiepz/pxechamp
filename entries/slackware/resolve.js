// The installer of the newest stable release. The server makes the checksum of each file.
function resolve() {
  const root = "https://mirrors.slackware.com/slackware/";
  const v = semver.max([...http.get(root).matchAll(/href="slackware64-(\d+\.\d+)\/"/g)].map(m => m[1]));
  const dir = root + "slackware64-" + v + "/";
  return {version: v, files: ["kernels/huge.s/bzImage", "isolinux/initrd.img"].map(f => ({url: dir + f, sumsUrl: dir + f + ".sha256"}))};
}
