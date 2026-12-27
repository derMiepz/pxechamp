// The netboot files of the newest stable release. An installed system keeps the release that
// alpine_repo names, so it is the number and not latest-stable (which setup-alpine takes for edge).
// http, as in the netboot of Alpine itself: apk checks the signatures, and a wrong clock does no harm.
function resolve() {
  const cdn = "dl-cdn.alpinelinux.org/alpine/", dir = "https://" + cdn + "latest-stable/releases/x86_64/";
  const m = page.match(dir + "latest-releases.yaml",
    "branch: (?P<branch>v[0-9.]+)\\n  arch: x86_64\\n  version: (?P<v>[0-9.]+)\\n  flavor: alpine-netboot\\n  file: (?P<file>\\S+)\\n(?:  .*\\n)*?  sha256: (?P<sha256>[0-9a-f]{64})");
  return {
    version: m.v,
    url: "https://" + cdn + m.branch + "/releases/x86_64/" + m.file,
    sha256: m.sha256,
    sigUrl: "https://" + cdn + m.branch + "/releases/x86_64/" + m.file + ".asc",
    cmdline: "alpine_repo=http://" + cdn + m.branch + "/main",
  };
}
