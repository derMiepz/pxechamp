// From the Proxmox download server: the newest proxmox-datacenter-manager_X.Y-N.iso (amd64).
function resolve() {
  const base = "https://enterprise.proxmox.com/iso/";
  const versions = [...http.get(base).matchAll(/href="(?:\.\/)?proxmox-datacenter-manager_([0-9.]+-[0-9]+)\.iso"/g)].map(m => m[1]);
  const v = semver.max(versions);
  return {version: v, url: base + "proxmox-datacenter-manager_" + v + ".iso", sigUrl: base + "proxmox-datacenter-manager_" + v + ".iso.asc"};
}
