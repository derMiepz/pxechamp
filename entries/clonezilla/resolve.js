// Version and checksum from the server of its makers, as clonezilla.org asks programs whether they are robots. The file
// from SourceForge, where its download page links to.
function resolve() {
  const list = "https://free.nchc.org.tw/clonezilla-live/stable/CHECKSUMS.TXT";
  const m = http.signed(list, list.replace("TXT", "TXT.gpg")).match(/SHA256SUMS:[^#]*?([0-9a-f]{64})  (clonezilla-live-([0-9.-]+)-amd64\.zip)/);
  return {version: m[3], url: "https://downloads.sourceforge.net/clonezilla/" + m[2], sha256: m[1]};
}
