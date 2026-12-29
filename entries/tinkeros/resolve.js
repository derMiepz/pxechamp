// The ISO that its maker builds for memdisk: TempleOS and its other forks want a real CD drive once they run.
function resolve() {
  const iso = github.latest("tinkeros/TinkerOS", "^TinkerOS_MemDisk_\\d[\\d.]*\\.ISO\\.C$");
  return {version: iso.version, files: [
    {url: iso.url, sha256: iso.sha256, name: "tinkeros.iso"},
    {url: "https://deb.debian.org/debian/pool/main/s/syslinux/syslinux-common_6.04~git20190206.bf6db5b4+dfsg1-3.1_all.deb",
      sha256: "8138b10dfbca473cc078e5184b9ec527e0e097802a0216e092f87bcbdf69e4ad", name: "memdisk", member: "usr/lib/syslinux/memdisk"},
  ]};
}
