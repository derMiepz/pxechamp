// From the Proxmox download server: the newest proxmox-mail-gateway_X.Y-N.iso (amd64).
function resolve() {
  const base = "https://enterprise.proxmox.com/iso/";
  const versions = [...http.get(base).matchAll(/href="(?:\.\/)?proxmox-mail-gateway_([0-9.]+-[0-9]+)\.iso"/g)].map(m => m[1]);
  const v = semver.max(versions);
  return {version: v, url: base + "proxmox-mail-gateway_" + v + ".iso", sigUrl: base + "proxmox-mail-gateway_" + v + ".iso.asc"};
}
