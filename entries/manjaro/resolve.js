// The edition with KDE Plasma, which the download page has first; the signature is next to the ISO.
function resolve() {
  const iso = page.match("https://manjaro.org/products/download/x86", "https://download\\.manjaro\\.org/kde/(?P<v>[0-9.]+)/manjaro-kde-[0-9.]+-(?P<build>\\d+)-linux\\d+\\.iso");
  return {version: iso.v + "-" + iso.build, url: iso[0], sigUrl: iso[0] + ".sig"};
}
