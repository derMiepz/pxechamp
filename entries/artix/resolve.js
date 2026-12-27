// The stable image with KDE Plasma and dinit, from the fastest mirror that the download page names.
function resolve() {
  const dir = "https://mirrors.dotsrc.org/artix-linux/iso/";
  const iso = page.match("https://download.artixlinux.org/iso/sha256sums", "artix-plasma-dinit-(?P<v>\\d+)-x86_64\\.iso");
  return {version: iso.v, url: dir + iso[0], sigUrl: dir + iso[0] + ".sig"};
}
