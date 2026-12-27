// The recovery images of the newest release, one per kernel (which ones changes with the
// release). sha256.sig names them all, as "SHA256 (NAME) = SUM".
function resolve() {
  const sums = github.latest("zbm-dev/zfsbootmenu", "^sha256\\.sig$");
  const dir = sums.url.replace(/[^/]+$/, "");
  const names = /^SHA256 \((zfsbootmenu-recovery-x86_64-v[^-\s]+(?:-(?:linux)?(.+))?\.tar\.gz)\) = ([0-9a-f]{64})$/gm;
  const list = http.signify(sums.url, "", ["RWSUawlGznCLF8NxEb1EyrGpP2eIR9l7JIZgLzCdv+64uBDvfXNJm+cF"]); // see entries/KEYS.md
  const files = [...list.matchAll(names)].map(m => ({url: dir + m[1], variant: m[2] || "kernel", sha256: m[3]}));
  return {version: sums.version, files};
}
