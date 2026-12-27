// The binaries from memtest.org; one file boots as a Linux kernel (BIOS) and as an EFI program.
function resolve() {
  const m = page.match("https://memtest.org/", "/download/v(?P<v>[0-9.]+)/mt86plus_[0-9.]+\\.binaries\\.zip");
  return {version: m.v, url: "https://memtest.org" + m[0], sumsUrl: "https://memtest.org/download/v" + m.v + "/sha256sum.txt"};
}
