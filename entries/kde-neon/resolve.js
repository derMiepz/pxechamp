// The user edition, which the download page has first; the signature is next to the ISO.
function resolve() {
  const iso = page.match("https://neon.kde.org/download", "https://files\\.kde\\.org/neon/images/desk/user/(?P<v>[0-9-]+)/neon-user-desk-[0-9-]+\\.iso");
  return {version: iso.v, url: iso[0], sigUrl: iso[0] + ".sig"};
}
