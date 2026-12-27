// The newest stable release, from the file that the updater of Tails reads itself.
function resolve() {
  const releases = http.json("https://tails.net/install/v2/Tails/amd64/stable/latest.json").installations;
  const version = semver.max(releases.map(r => r.version));
  const iso = releases.find(r => r.version == version)["installation-paths"].find(p => p.type == "iso")["target-files"][0];
  return {version: version, url: iso.url, sha256: iso.sha256, sigUrl: "https://tails.net/torrents/files/" + iso.url.split("/").pop() + ".sig"};
}
