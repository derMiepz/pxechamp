// The newest numbered directory: latest/ is older than that, and the dates there tell nothing.
function resolve() {
  const base = "https://deb.parrot.sh/parrot/iso/";
  const version = semver.max([...http.get(base).matchAll(/href="(?:\.\/)?(\d+(?:\.\d+)+)\/"/g)].map(m => m[1]));
  const name = "Parrot-security-" + version + "_amd64.iso";
  return {
    version: version,
    url: base + version + "/" + name,
    sha256: page.match(base + version + "/signed-hashes.txt", "(?m)^(?P<sha>[0-9a-f]{64})  " + name.replaceAll(".", "\\.") + "$").sha,
  };
}
