// From the Evaluation Center: the link of each language leads to the ISO, whose name starts with
// the build. Microsoft publishes no checksum for it: the one of the English ISO is ours.
function resolve(picked, installed, language) {
  const page = http.get("https://www.microsoft.com/en-us/evalcenter/download-windows-server-2019");
  const link = html.select(page, "a").find(a => a.attr("aria-label").toLowerCase().includes("iso 64-bit (" + language + ")"));
  if (!link) throw new Error("the Evaluation Center has no ISO in " + language);
  const url = http.location(link.attr("href"));
  // the name of the Italian one lacks the 1 of 17763
  const m = url.match(/^https:\/\/[a-z0-9.-]+\.microsoft\.com\/.*\/1?(7763\.\d+)\.[^/]*_SERVER_EVAL_x64FRE_([a-z-]+)\.iso$/i);
  if (!m || m[2].toLowerCase() !== language) throw new Error("the link leads to " + url + ", not to the ISO");
  const file = {version: "1" + m[1] + (language === "en-us" ? "" : "-" + language), url: url, name: "windows.iso"};
  if (file.version === "17763.3650") file.sha256 = "6dae072e7f78f4ccab74a45341de0d6e2d45c39be25f1f5920a2ab4f51d7bcbb";
  return file;
}
