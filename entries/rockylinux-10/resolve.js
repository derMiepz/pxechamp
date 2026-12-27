// The network installer of the newest Rocky Linux 10. Its files are on the server one by one, too, but
// only the list with the checksum of the ISO is signed.
function resolve() {
  const dir = "https://dl.rockylinux.org/pub/rocky/10/isos/x86_64/";
  const m = http.signed(dir + "CHECKSUM", dir + "CHECKSUM.asc").match(/SHA256 \((Rocky-(10\.\d+)-x86_64-boot\.iso)\) = ([0-9a-f]{64})/);
  return {version: m[2], url: dir + m[1], sha256: m[3]};
}
