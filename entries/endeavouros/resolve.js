// The newest ISO and its checksum are on the download page of EndeavourOS, the file is on one of the
// mirrors that the page names.
function resolve() {
  const url = "https://endeavouros.com/download/";
  const iso = page.match(url, "https://mirror\\.alpix\\.eu/endeavouros/iso/EndeavourOS_[A-Za-z-]+-(?P<v>[0-9.]+)\\.iso");
  return {version: iso.v, url: iso[0], sigUrl: iso[0] + ".sig", sha512: page.match(url, "\\b[0-9a-f]{128}\\b")[0]};
}
