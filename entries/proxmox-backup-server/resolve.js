// From the Proxmox download server: the newest proxmox-backup-server_X.Y-N.iso (amd64).
function resolve() {
  const base = "https://enterprise.proxmox.com/iso/";
  const versions = [...http.get(base).matchAll(/href="(?:\.\/)?proxmox-backup-server_([0-9.]+-[0-9]+)\.iso"/g)].map(m => m[1]);
  const v = semver.max(versions);
  return {version: v, url: base + "proxmox-backup-server_" + v + ".iso", sigUrl: base + "proxmox-backup-server_" + v + ".iso.asc"};
}
