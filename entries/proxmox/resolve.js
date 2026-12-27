// From the Proxmox download server: the newest proxmox-ve_X.Y-N.iso (amd64).
function resolve() {
  const base = "https://enterprise.proxmox.com/iso/";
  const versions = [...http.get(base).matchAll(/href="(?:\.\/)?proxmox-ve_([0-9.]+-[0-9]+)\.iso"/g)].map(m => m[1]);
  const v = semver.max(versions);
  return {version: v, url: base + "proxmox-ve_" + v + ".iso", sigUrl: base + "proxmox-ve_" + v + ".iso.asc"};
}
