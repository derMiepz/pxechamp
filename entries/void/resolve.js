// The newest live system with the Xfce desktop.
function resolve() {
  const dir = "https://repo-default.voidlinux.org/live/current/";
  const list = http.signify(dir + "sha256sum.txt", dir + "sha256sum.sig", ["RWT5+SoQD+dWTeOdNuc4Q/jq2+3+jpql7+JJp4WukkxTdpsZlk2EGuPj"]); // of this release, see entries/KEYS.md
  const iso = list.match(/\((void-live-x86_64-(\d+)-xfce\.iso)\) = ([0-9a-f]{64})/);
  return {version: iso[2], url: dir + iso[1], sha256: iso[3]};
}
