// The newest release on the download page: it has the one before, too, and no betas.
function resolve() {
  const isos = [...http.get("https://www.truenas.com/download-truenas-community-edition/").matchAll(/https:\/\/[^"\s]+\/TrueNAS-(?:SCALE-)?(\d+(?:\.\d+)+)\.iso(?=")/g)];
  const v = semver.max(isos.map(m => m[1]));
  const url = isos.find(m => m[1] === v)[0];
  return {version: v, url: url, sigUrl: url + ".gpg", sha256: page.match(url + ".sha256", "(?P<sha256>[0-9a-f]{64})").sha256};
}
