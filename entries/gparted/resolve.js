// Version and checksum from gparted.org, the file from SourceForge, where its download page links to.
function resolve() {
  const list = "https://gparted.org/gparted-live/stable/CHECKSUMS.TXT";
  const m = http.signed(list, list.replace("TXT", "TXT.gpg")).match(/SHA256SUMS:[^#]*?([0-9a-f]{64})  (gparted-live-([0-9.-]+)-amd64\.zip)/);
  return {version: m[3], url: "https://downloads.sourceforge.net/gparted/" + m[2], sha256: m[1]};
}
