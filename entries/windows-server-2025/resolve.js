// From the Evaluation Center: the link of each language leads to the ISO, whose name starts with
// the build. Microsoft publishes no checksum for it.
function resolve(picked, installed, language) {
  const page = http.get("https://www.microsoft.com/en-us/evalcenter/download-windows-server-2025");
  const link = html.select(page, "a").find(a => a.attr("aria-label").toLowerCase().includes("iso 64-bit (" + language + ")"));
  if (!link) throw new Error("the Evaluation Center has no ISO in " + language);
  const url = http.location(link.attr("href"));
  const m = url.match(/^https:\/\/[a-z0-9.-]+\.microsoft\.com\/.*\/(\d+\.\d+)\.[^/]*_SERVER_EVAL_x64FRE_[^/]*\.iso$/i);
  if (!m) throw new Error("the link leads to " + url + ", not to the ISO");
  return {version: m[1] + (language === "en-us" ? "" : "-" + language), url: url, name: "windows.iso"};
}
