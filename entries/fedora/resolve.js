// The network installer of the newest Fedora. Its files are on the server one by one, too, but only the
// list with the checksum of the ISO is signed.
function resolve() {
  const isos = http.json("https://fedoraproject.org/releases.json")
    .filter(r => /^\d+$/.test(r.version) && r.arch == "x86_64" && r.variant == "Everything" && /-netinst-.*\.iso$/.test(r.link)); // no "45 Beta"
  const version = semver.max(isos.map(r => r.version));
  const url = isos.find(r => r.version == version).link;
  const build = url.match(/-x86_64-([\d.-]+)\.iso$/)[1];
  const list = "https://dl.fedoraproject.org/pub/fedora/linux/releases/" + version + "/Everything/x86_64/iso/Fedora-Everything-" + build + "-x86_64-CHECKSUM";
  return {version: version, url: url, sumsUrl: list, sigUrl: list};
}
