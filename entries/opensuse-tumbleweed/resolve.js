// The files of the network installer (YaST) from the package repository, with its list of checksums.
// config names the parts that linuxrc loads beside root: fonts and a translation per language.
function resolve() {
  const repo = "https://download.opensuse.org/tumbleweed/repo/oss/";
  const files = [...http.get(repo + "CHECKSUMS").matchAll(/^([0-9a-f]{64})  (boot\/x86_64\/(?:loader\/(?:linux|initrd)|root|common|config|bind|control\.xml|[^\/\s]+\.rpm)|EFI\/BOOT\/bootx64\.efi)$/gm)]
    .map(m => ({url: repo + m[2], sha256: m[1]}));
  return {version: page.match(repo + "media.1/media", "openSUSE-(?P<v>[0-9]{8})-").v, files};
}
