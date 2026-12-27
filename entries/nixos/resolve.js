// The netboot files of the newest stable release. Hydra, the build service of NixOS, builds them
// together with the ISOs of a channel; it is asked only when there is a new version. The files come from
// the binary cache, which signs them.
function resolve(files, installed) {
  const channel = page.match("https://nixos.org/download/", "channels\\.nixos\\.org/(?P<name>nixos-[0-9.]+)/latest-nixos-minimal-x86_64").name;
  const release = page.match("https://channels.nixos.org/" + channel, "release nixos-(?P<v>[0-9.]+)\\.[0-9a-f]+<[^$]*hydra\\.nixos\\.org/eval/(?P<eval>[0-9]+)");
  if (release.v == installed) return {version: installed};
  const build = http.json("https://hydra.nixos.org/eval/" + release.eval + "/job/nixos.netboot.x86_64-linux");
  const products = Object.entries(build.buildproducts).map(([nr, p]) => ({nr: nr, name: p.name, path: p.path}));
  const script = products.find(p => p.name == "netboot.ipxe");
  return {
    version: release.v,
    files: ["bzImage", "initrd"].map(name => cached(name, products.find(p => p.name == name).path)),
    cmdline: page.match("https://hydra.nixos.org/build/" + build.id + "/download/" + script.nr + "/netboot.ipxe",
      "(?m)^kernel bzImage (?P<args>.*) \\$\\{cmdline\\}$").args,
  };
}

// cached returns the archive in the cache that has the file at path (/nix/store/HASH-NAME/FILE).
function cached(name, path) {
  const cache = "https://cache.nixos.org/";
  const info = nix.narinfo(cache + path.split("/")[3].slice(0, 32) + ".narinfo", "cache.nixos.org-1:6NCHdD59X431o0gWypbMrAURkbJ16ZPMQFGspcDShjY="); // see entries/KEYS.md
  return {url: cache + info.url, name: name + ".nar.zst", sha256: info.sha256, narSha256: info.narSha256};
}
