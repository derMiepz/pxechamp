// The desktop ISO; its folders are named by date (YYMMDD).
function resolve() {
  const base = "https://mirror.cachyos.org/ISO/desktop/";
  const dirs = html.select(http.get(base), "td.link a").map(a => a.attr("title")).filter(t => /^\d{6}$/.test(t));
  const version = semver.max(dirs);
  const iso = base + version + "/cachyos-desktop-linux-" + version + ".iso";
  return {version, url: iso, sigUrl: iso + ".sig"};
}
