// The newest build of Fedora Rawhide, its version is the date. The checksums are those of Fedora's
// own server, whichever mirror the files come from.
function resolve() {
  const files = ["images/pxeboot/vmlinuz", "images/pxeboot/initrd.img", "images/install.img"];
  const tree = "pub/fedora/linux/development/rawhide/Everything/x86_64/os/";
  const info = http.get("https://dl.fedoraproject.org/" + tree + ".treeinfo");
  // the mirror Fedora sends us to, unless it is behind
  let from = "https://dl.fedoraproject.org/" + tree;
  try {
    const mirror = http.location("https://download.fedoraproject.org/" + tree + ".treeinfo");
    if (http.get(mirror) === info) from = mirror.replace(/\.treeinfo$/, "");
  } catch (e) {
    log("mirror:", e);
  }
  return {
    version: new Date(info.match(/\nbuild_timestamp = (\d+)/)[1] * 1000).toISOString().slice(0, 10),
    files: files.map(f => ({url: from + f, sha256: info.match("(?:^|\n)" + f + " = sha256:([0-9a-f]{64})\n")[1]}))
      .concat({url: "https://dl.fedoraproject.org/" + tree + "EFI/BOOT/BOOTX64.EFI"}), // the shim: no checksum, but the firmware checks its signature
  };
}
