// The newest cloud images of the picked systems (their file names). The files with a date in the
// name or the folder never change.
function resolve(picked) {
  const files = [], dates = [];
  const want = name => picked.includes(name + ".qcow2");
  const add = (name, date, url, sums) => {
    dates.push(date.slice(0, 8) + name);
    files.push(Object.assign({name: name + ".qcow2", url: url}, sums));
  };
  // what the pattern finds, the newest first
  const newest = (text, re) => [...text.matchAll(re)].sort((a, b) => a[1] < b[1] ? 1 : -1);

  // "generic" has the kernel for real machines. testing and sid are built every day: the one of a
  // Sunday is enough, or every server would load both every day.
  const sunday = m => new Date(m[1].slice(0, 4) + "-" + m[1].slice(4, 6) + "-" + m[1].slice(6, 8)).getUTCDay() == 0;
  for (const [name, dir, file] of [["debian-13", "trixie", "13-generic-amd64"],
    ["debian-testing", "forky/daily", "14-generic-amd64-daily"], ["debian-sid", "sid/daily", "sid-generic-amd64-daily"]]) {
    if (!want(name)) continue;
    const url = "https://cloud.debian.org/images/cloud/" + dir + "/";
    const all = newest(http.get(url), /href="(\d{8}-\d+)\/"/g);
    const v = (dir.endsWith("daily") && all.find(sunday) || all[0])[1];
    add(name, v, url + v + "/debian-" + file + "-" + v + ".qcow2",
      {sha512: http.get(url + v + "/SHA512SUMS").match("([0-9a-f]{128})  debian-" + file + "-" + v + "\\.qcow2")[1]});
  }

  if (want("ubuntu-26.04")) {
    const ubuntu = "https://cloud-images.ubuntu.com/releases/26.04/";
    const u = newest(http.get(ubuntu), /href="release-(\d{8}[.\d]*)\/"/g)[0][1];
    add("ubuntu-26.04", u, ubuntu + "release-" + u + "/ubuntu-26.04-server-cloudimg-amd64.img",
      {sha256: http.signed(ubuntu + "release-" + u + "/SHA256SUMS", ubuntu + "release-" + u + "/SHA256SUMS.gpg").match(/([0-9a-f]{64}) \*ubuntu-26\.04-server-cloudimg-amd64\.img/)[1]});
  }

  for (const v of ["10", "9"]) {
    if (want("almalinux-" + v)) {
      const alma = "https://repo.almalinux.org/almalinux/" + v + "/cloud/x86_64/images/";
      const sums = http.signed(alma + "CHECKSUM", alma + "CHECKSUM.asc");
      const a = newest(sums, /AlmaLinux-\d+-GenericCloud-[\d.]+-(\d{8})[\d.]*\.x86_64\.qcow2/g)[0];
      add("almalinux-" + v, a[1], alma + a[0], {sha256: sums.match("([0-9a-f]{64})  " + a[0])[1]});
    }
    if (want("rocky-" + v)) {
      const rocky = "https://dl.rockylinux.org/pub/rocky/" + v + "/images/x86_64/";
      const r = newest(http.signed(rocky + "CHECKSUM", rocky + "CHECKSUM.asc"), /SHA256 \(Rocky-\d+-GenericCloud-Base-[\d.]+-(\d{8})[\d.]*\.x86_64\.qcow2\) = ([0-9a-f]{64})/g)[0];
      add("rocky-" + v, r[1], rocky + r[0].match(/\((.*)\)/)[1], {sha256: r[2]});
    }
  }
  let newestDate = dates.map(d => d.slice(0, 8)).sort().pop();

  // The version that Home Assistant names for a PC: the newest release may have files only for other machines.
  if (picked.includes("homeassistant.img.xz")) {
    const v = JSON.parse(http.get("https://version.home-assistant.io/stable.json")).hassos["generic-x86-64"];
    const release = "https://github.com/home-assistant/operating-system/releases/download/" + v + "/", file = "haos_generic-x86-64-" + v + ".img.xz";
    dates.push(v);
    newestDate = newestDate || v;
    files.push({name: "homeassistant.img.xz", url: release + file,
      sha256: http.get(release + "SHA256SUMS").match("([0-9a-f]{64})  " + file + "\n")[1]});
  }

  // The shim of the Debian installer, for Secure Boot. InRelease is signed, and has the checksum of each list.
  const debian = "https://deb.debian.org/debian/";
  const signed = (dist, list) => http.get(debian + "dists/" + dist + "/" + list,
    http.signed(debian + "dists/" + dist + "/InRelease").match("\n ([0-9a-f]{64}) +\\d+ " + list + "\n")[1]);
  const images = "main/installer-amd64/current/images/", shim = "netboot/debian-installer/amd64/bootnetx64.efi";
  files.push({name: "shimx64.efi", url: debian + "dists/trixie/" + images + shim,
    sha256: signed("trixie", images + "SHA256SUMS").match("([0-9a-f]{64})  \\./" + shim + "\n")[1]});

  // The kernel, signed by Debian, and its modules, as the packages for its installer. From trixie-backports: that of
  // trixie does not know new network cards. All of one build: the newest one that is complete.
  const udebs = {};
  for (const u of signed("trixie-backports", "main/debian-installer/binary-amd64/Packages.xz").split("\n\n")) {
    const name = u.match(/^Package: (.*)-di$/m);
    if (name) udebs[name[1]] = {url: debian + u.match(/^Filename: (.*)/m)[1], sha256: u.match(/^SHA256: (.*)/m)[1]};
  }
  // our name: that of Debian. What is in base-modules was in kernel-image before.
  const parts = {"linux": "linux-binary", "kernel-image.udeb": "base-modules"};
  for (const name of ["ata-modules", "crypto-modules", "ext4-modules", "fat-modules", "input-modules", "mmc-core-modules",
    "mmc-modules", "mtd-core-modules", "nic-modules", "nic-shared-modules", "nic-usb-modules", "pata-modules",
    "sata-modules", "scsi-core-modules", "scsi-modules", "usb-modules", "usb-storage-modules", "xfs-modules"]) parts[name + ".udeb"] = name;
  const builds = Object.keys(udebs).filter(n => n.startsWith("linux-binary-")).map(n => n.slice("linux-binary-".length));
  const kernel = semver.sort(builds).reverse().find(b => Object.values(parts).every(p => udebs[p + "-" + b]));
  if (!kernel) throw new Error("trixie-backports has no kernel with all its drivers");
  dates.push(kernel);
  newestDate = newestDate || kernel.split("+")[0]; // without a system: entries/hwinfo
  for (const name in parts) files.push(Object.assign({name: name}, udebs[parts[name] + "-" + kernel]));
  files.find(f => f.name == "linux").member = "usr/lib/modules/*/vmlinuz";

  // The newest date, and all names and dates as one number: a new image, a new kernel, another driver or
  // another choice of systems gives a new version.
  const all = [...[...dates, ...files.map(f => f.name)].join()].reduce((n, c) => (n * 31 + c.charCodeAt(0)) % 16777213, 0);
  return {version: newestDate + "-" + all.toString(36), files: files};
}
