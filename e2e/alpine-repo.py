# The packages that the live system of Alpine loads, for TestLinuxScreen:
# python3 e2e/alpine-repo.py v3.25 /var/tmp/pxechamp-e2e-watch/alpine alpine-base openssl
import io, os, re, sys, tarfile, urllib.request
rel, out = sys.argv[1], sys.argv[2]
base = f"https://dl-cdn.alpinelinux.org/alpine/{rel}/main"
d = out + "/main/x86_64"; os.makedirs(d, exist_ok=True)
raw = urllib.request.urlopen(base + "/x86_64/APKINDEX.tar.gz").read()
open(d + "/APKINDEX.tar.gz", "wb").write(raw)
idx = tarfile.open(fileobj=io.BytesIO(raw), mode="r:gz").extractfile("APKINDEX").read().decode()
pk, prov = {}, {}
for block in idx.split("\n\n"):
    f = dict(l.split(":", 1) for l in block.splitlines() if ":" in l)
    if "P" not in f: continue
    pk[f["P"]] = f
    for x in [f["P"]] + f.get("p", "").split(): prov.setdefault(re.split("[=<>~]", x)[0], []).append(f["P"])
todo, done = sys.argv[3:], set()
while todo:
    n = re.split("[=<>~]", todo.pop())[0]
    if n.startswith("!") or n not in prov: continue
    p = n if n in pk else prov[n][0]
    if p in done: continue
    done.add(p); todo += pk[p].get("D", "").split()
for p in done:
    n = f"{p}-{pk[p]['V']}.apk"
    if not os.path.exists(d + "/" + n): urllib.request.urlretrieve(f"{base}/x86_64/{n}", d + "/" + n)
print(len(done), "packages")
