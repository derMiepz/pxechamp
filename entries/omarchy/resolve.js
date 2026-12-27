// The notes of the newest release name the ISO and its SHA-256.
function resolve() {
  const iso = page.match("https://api.github.com/repos/omacom/omarchy/releases/latest",
    "https://iso\\.omarchy\\.org/omarchy-(?P<v>[0-9.]+)-x86\\.iso\\).*?(?P<sha>\\b[0-9a-f]{64}\\b)");
  return {version: iso.v, url: "https://iso.omarchy.org/omarchy-" + iso.v + "-x86.iso", sha256: iso.sha,
    sigUrl: "https://iso.omarchy.org/omarchy-" + iso.v + "-x86.iso.sig"};
}
