// The last one of the old catalogue of Microsoft's Media Creation Tool (go.microsoft.com/fwlink/?LinkId=841361),
// 22H2: the support has ended, so there is no newer one to look for. The file comes over plain HTTP and the catalogue
// has a SHA-1 only. The SHA-256 is ours, of the file with that SHA-1, e35f49be74010d22e1bf9d2f200e48f3f7fd0a66.
function resolve() {
  return {
    version: "19045.3803",
    url: "http://dl.delivery.mp.microsoft.com/filestreamingservice/files/f7d48c2e-eb2c-4f13-97e1-45a08c90bcfe/" +
      "19045.3803.231204-0204.22h2_release_svc_refresh_CLIENTCONSUMER_RET_x64FRE_en-us.esd",
    name: "install.esd",
    sha256: "0c8cc284d29d6b9bee19daa3fbb7bafd7536d98069c2cd0cc7055e2703eda7e9",
  };
}
