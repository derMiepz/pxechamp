function resolve() {
  const m = page.match("https://www.system-rescue.org/Download/",
    "https://fastly-cdn\\.system-rescue\\.org/releases/(?P<v>[0-9.]+)/systemrescue-[0-9.]+-amd64\\.iso");
  return {version: m.v, url: m[0], sigUrl: "https://www.system-rescue.org/releases/" + m.v + "/systemrescue-" + m.v + "-amd64.iso.asc"};
}
