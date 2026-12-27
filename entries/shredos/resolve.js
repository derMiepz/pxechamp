// The lite build: nwipe and the tools for disks, all in one kernel of 100 MB. The project publishes
// SHA-1 only, the SHA-256 is the one GitHub made of the upload.
function resolve() {
  const a = github.latest("PartialVolume/shredos.x86_64", "_x86-64_.*_lite\\.iso$");
  return {version: a.version.replace(/_x86-64.*/, ""), url: a.url, sha256: a.sha256};
}
