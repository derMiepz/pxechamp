// The newest Oracle Linux 10: Oracle has no tree with the files for the network, so they come from its
// boot ISO (the one with the kernel of Red Hat, not UEK). The page of the checksums has the versions.
function resolve() {
  const sums = "https://linux.oracle.com/security/gpg/";
  const updates = [...http.get(sums).matchAll(/checksum\/OracleLinux-R10-U(\d+)-Server-x86_64\.checksum/g)].map(m => m[1]);
  const u = semver.max(updates);
  const list = sums + "checksum/OracleLinux-R10-U" + u + "-Server-x86_64.checksum";
  return {
    version: "10." + u,
    url: "https://yum.oracle.com/ISOS/OracleLinux/OL10/u" + u + "/x86_64/OracleLinux-R10-U" + u + "-x86_64-boot.iso",
    sumsUrl: list, sigUrl: list,
  };
}
