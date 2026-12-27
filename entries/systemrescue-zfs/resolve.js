// SystemRescue with ZFS, built by nchevsky; the version is SYSTEMRESCUE+ZFS from the ISO name.
function resolve() {
  const iso = github.latest("nchevsky/systemrescue-zfs", "^systemrescue\\+zfs-.+-amd64\\.iso$");
  return {version: iso.name.match(/^systemrescue\+zfs-(.+)-amd64\.iso$/)[1], url: iso.url, sumsUrl: iso.url + ".sha256"};
}
