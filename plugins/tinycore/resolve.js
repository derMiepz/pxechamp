// Runs every day: returns the newest version and its files. A new version is downloaded.
function resolve() {
  const mirror = "https://distro.ibiblio.org/tinycorelinux/";
  const version = http.get(mirror + "latest-x86_64").trim(); // 17.1
  const dir = mirror + version.split(".")[0] + ".x/x86_64/release/distribution_files/";
  // Tiny Core has only MD5. When there is a list with SHA-256, name it: {url: ..., sumsUrl: ...}
  return {version, files: [{url: dir + "vmlinuz64"}, {url: dir + "corepure64.gz"}]};
}
