// From the Evaluation Center: the link of each language leads to the ISO, whose name starts with
// the build, only that of March 2022 has none. Microsoft publishes no checksum for it: the one of the English ISO is ours.
function resolve(picked, installed, language) {
  const page = http.get("https://www.microsoft.com/en-us/evalcenter/download-windows-server-2022");
  // the label of the Russian one says ko-KR, its address is right
  const link = html.select(page, "a").find(a => a.attr("aria-label").includes(" ISO 64-bit") && a.attr("href").toLowerCase().includes("culture=" + language + "&"));
  if (!link) throw new Error("the Evaluation Center has no ISO in " + language);
  const url = http.location(link.attr("href"));
  const m = url.match(/^https:\/\/[a-z0-9.-]+\.microsoft\.com\/.*\/(?:(\d+\.\d+)\.[^/]*_|888969d5-f34g-4e03-ac9d-1f9786c66749\/)SERVER_EVAL_x64FRE_([a-z-]+)\.iso$/i);
  if (!m || m[2].toLowerCase() !== language) throw new Error("the link leads to " + url + ", not to the ISO");
  const file = {version: (m[1] || "20348.587") + (language === "en-us" ? "" : "-" + language), url: url, name: "windows.iso"};
  if (file.version === "20348.587") file.sha256 = "3e4fa6d8507b554856fc9ca6079cc402df11a8b79344871669f0251535255325";
  return file;
}
