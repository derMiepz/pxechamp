// The newest minimal installation CD.
function resolve() {
  const dir = "https://distfiles.gentoo.org/releases/amd64/autobuilds/";
  const iso = page.match(dir + "latest-install-amd64-minimal.txt", "(?P<v>\\d{8}T\\d{6}Z)/install-amd64-minimal-\\d{8}T\\d{6}Z\\.iso");
  return {version: iso.v, url: dir + iso[0], sigUrl: dir + iso[0] + ".asc"};
}
