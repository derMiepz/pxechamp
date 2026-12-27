// The live CD of the newest release. Not from download.freedos.org: its robots.txt wants no programs.
function resolve() {
  const root = "https://www.ibiblio.org/pub/micro/pc-stuff/freedos/files/distributions/";
  const v = semver.max([...http.get(root).matchAll(/href="(\d+\.\d+)\/"/g)].map(m => m[1]));
  const name = "FD" + v.replace(".", "") + "-LiveCD.zip";
  return {version: v, url: root + v + "/" + name, sha256: page.match(root + v + "/verify.txt", "(?m)^([0-9a-f]{64})  " + name + "\\s*$")[1]};
}
