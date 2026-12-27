// Each release has builds of several Ubuntu versions; its notes name the one to take.
function resolve() {
  const r = http.json("https://api.github.com/repos/rescuezilla/rescuezilla/releases/latest");
  const name = r.body.match(/\[(rescuezilla-[^\]]+-64bit\.[a-z]+\.iso)\]/)[1];
  const a = r.assets.find(a => a.name == name);
  return {version: r.tag_name, url: a.browser_download_url, sha256: a.digest.replace("sha256:", "")};
}
