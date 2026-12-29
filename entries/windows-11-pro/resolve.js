// From the catalogue of Microsoft's Media Creation Tool. Its update service answers over HTTPS
// with the address and the SHA-256 of the catalogue, and that has the SHA-256 of each ESD file:
// both files come over plain HTTP. The values below are generic, none is about this machine.
const service = "https://fe3.delivery.mp.microsoft.com/UpdateMetadataService/updates/search/v1/bydeviceinfo";
const device = {
  App: "Setup360", AppVer: "10.0", AttrDataVer: "338", BuildFlighting: "0", CompositionEditionId: "Professional",
  CurrentBranch: "ge_release", DUInternal: "0", DUScan: "1", EditionId: "Professional", FlightRing: "Retail",
  HotPatchEligible: "0", InstallationType: "Client", IsoCountryShortCode: "US", LCUVersion: "10.0.26100.1",
  MediaBranch: "ge_release", MediaVersion: "10.0.26100.1", OfflineAttributesOnly: "0", OSArchitecture: "AMD64",
  OSSKUId: "48", OSVersion: "10.0.26100.1", PreviewBuilds: "0",
};

function microsoft(url) {
  if (!/^https?:\/\/([a-z0-9-]+\.)*delivery\.mp\.microsoft\.com\//.test(url)) throw new Error("not an address of Microsoft: " + url);
  return url;
}

function resolve(picked, installed, language) {
  const answer = http.json(service, {
    Products: "PN=Windows.Products.Cab.amd64&V=26100.0.0.0",
    DeviceAttributes: Object.entries(device).map(d => d.join("=")).join(";"),
  });
  const files = answer.flatMap(u => u.FileLocations);
  const cat = files.find(f => f.FileName === "products.cab");
  if (!cat) throw new Error("the update service of Microsoft names no catalogue");
  const catalogue = cab.first(microsoft(cat.Url), cat.Digest);

  for (const [file] of catalogue.matchAll(/<File [^]*?<\/File>/g)) {
    const get = tag => file.match("<" + tag + ">([^<]*)</" + tag + ">")?.[1];
    if (get("LanguageCode") !== language || get("Edition") !== "Professional" || get("Architecture") !== "x64") continue;
    const build = get("FileName").match(/^\d+\.\d+/);
    const sha256 = get("Sha256");
    if (!build || !sha256) throw new Error("the catalogue has no build or checksum for " + get("FileName"));
    return {version: build[0] + (language === "en-us" ? "" : "-" + language), url: microsoft(get("FilePath")), name: "install.esd", sha256: sha256};
  }
  throw new Error("the catalogue has no Windows 11 Pro in " + language);
}
