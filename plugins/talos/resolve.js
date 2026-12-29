// Tells PXEChamp the newest version, and where its files are.
// PXEChamp calls resolve() once a day. It downloads the files only when the version is a new one.
// Guide: https://github.com/wubbl0rz/pxechamp/blob/master/guide/custom.md#always-the-newest-version
// All fields and functions: https://github.com/wubbl0rz/pxechamp/blob/master/skill/SKILL.md
function resolve() {
  // The newest release on GitHub, and its file vmlinuz-amd64
  const release = github.latest("siderolabs/talos", "^vmlinuz-amd64$");

  // The address of the release, without the file name at its end
  const dir = release.url.replace("vmlinuz-amd64", "");

  return {
    version: release.version, // for example 1.15.0
    files: [
      // sumsUrl is the list of checksums that the makers have there. PXEChamp checks the download with it.
      { url: dir + "vmlinuz-amd64", sumsUrl: dir + "sha256sum.txt" },
      { url: dir + "initramfs-amd64.xz", sumsUrl: dir + "sha256sum.txt" },
    ],
  };
}
