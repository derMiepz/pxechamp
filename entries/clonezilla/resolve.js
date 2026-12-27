// Version and checksum from clonezilla.org, the file from SourceForge, where its download page links to.
function resolve() {
  const list = "https://clonezilla.org/downloads/stable/data/CHECKSUMS.TXT";
  const m = http.signed(list, list.replace("TXT", "TXT.gpg")).match(/SHA256SUMS:[^#]*?([0-9a-f]{64})  (clonezilla-live-([0-9.-]+)-amd64\.zip)/);
  return {version: m[3], url: "https://downloads.sourceforge.net/clonezilla/" + m[2], sha256: m[1]};
}
