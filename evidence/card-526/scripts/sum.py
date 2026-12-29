# sum.py DIR: the provider's bill, summed.
import json, sys, collections
rows = [json.loads(l) for l in open(sys.argv[1] + "/bill")]
def add(rs): return "%d answers, in %d, out %d, read %d, write 5m %d, 1h %d, searches %d: $%.6f" % (len(rs), *(sum(r[k] for r in rs) for k in ("input", "output", "read", "w5", "w1", "searches", "usd")))
print("bill   ", add(rows))
if "-v" in sys.argv:
    by = collections.defaultdict(list)
    for r in rows: by[r["model"] + " " + r["kind"] + (" (cut off)" if r["lost"] else "")].append(r)
    for k, v in sorted(by.items()): print("   ", k, "·", add(v))
