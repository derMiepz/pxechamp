// The desktop edition, for all graphics cards; the checksum is next to the ISO.
function resolve() {
  const iso = page.match("https://nobaraproject.org/download-nobara/", "https://nobara-images\\.nobaraproject\\.org/Nobara-(?P<v>\\d+)-Desktop-(?P<day>[0-9-]+)\\.iso");
  return {version: iso.v + "-" + iso.day, url: iso[0], sumsUrl: iso[0] + ".sha256sum"};
}
