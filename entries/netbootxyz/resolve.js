// The ISO for BIOS (sanboot), the SNP build for UEFI; both load their menu from the internet.
function resolve() {
  const iso = github.latest("netbootxyz/netboot.xyz", "^netboot\\.xyz\\.iso$");
  const dir = iso.url.replace(/[^/]+$/, "");
  const sumsUrl = dir + "netboot.xyz-sha256-checksums.txt";
  return {version: iso.version, files: [{url: iso.url, sumsUrl}, {url: dir + "netboot.xyz-snp.efi", sumsUrl}]};
}
