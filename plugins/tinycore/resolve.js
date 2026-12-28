// Tells PXEChamp the newest version, and where its files are.
// PXEChamp calls resolve() once a day. It downloads the files only when the version is a new one.
// Guide: https://github.com/wubbl0rz/pxechamp/blob/master/guide/custom.md#what-resolve-gives-back
// All fields and functions: https://github.com/wubbl0rz/pxechamp/blob/master/skill/SKILL.md
function resolve() {
  const mirror = "https://distro.ibiblio.org/tinycorelinux/";

  // This small text file has only the newest version in it, for example 17.1
  // http.get is from PXEChamp. There is no fetch() here.
  const version = http.get(mirror + "latest-x86_64").trim();

  // The files of 17.1 are in the folder 17.x
  const major = version.split(".")[0];
  const dir = mirror + major + ".x/x86_64/release/distribution_files/";

  // What PXEChamp wants to know:
  return {
    // Shown in the boot menu. Another one than yesterday: PXEChamp downloads the files again.
    version: version,

    // What to download. Each file keeps its name, and entry.yaml starts it by that name.
    files: [
      { url: dir + "vmlinuz64" },      // the kernel
      { url: dir + "corepure64.gz" },  // the initrd: here, the whole system
    ],
    // Does the maker have a list of SHA-256 sums? Then PXEChamp checks the download:
    //   { url: dir + "vmlinuz64", sumsUrl: dir + "SHA256SUMS" },
    // Tiny Core has only MD5, which PXEChamp does not take.
  };
}
