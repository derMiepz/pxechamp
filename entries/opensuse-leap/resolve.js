// The online installer of the release that the project calls stable. A mirror serves the ISO, the
// checksum comes from download.opensuse.org itself.
function resolve() {
  const dir = "https://download.opensuse.org/distribution/openSUSE-stable/offline/";
  const m = page.match(dir, "Leap-(?P<v>[0-9.]+)-online-installer-x86_64\\.install\\.iso");
  return {version: m.v, url: dir + m[0], sumsUrl: dir + m[0] + ".sha512", sigUrl: dir + m[0] + ".sha512.asc"};
}
