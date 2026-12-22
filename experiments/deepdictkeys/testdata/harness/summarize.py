# Print median ns/op, B/op, allocs/op (and ns/op range) for two benchmark logs.
import re, statistics, sys

def load(path):
    rows = {}
    for line in open(path):
        m = re.match(r"(Benchmark\S+?)(?:-\d+)?\s+\d+\s+(.*)", line)
        if not m:
            continue
        vals = dict((u, float(v)) for v, u in re.findall(r"([\d.]+) (ns/op|B/op|allocs/op)", m.group(2)))
        rows.setdefault(m.group(1), []).append(vals)
    return rows

before, after = load(sys.argv[1]), load(sys.argv[2])
for name, a in after.items():
    b = before[name]
    out = [name.replace("BenchmarkExp", ""), f"n={len(b)}/{len(a)}"]
    for unit in ("ns/op", "B/op", "allocs/op"):
        mb = statistics.median(r[unit] for r in b)
        ma = statistics.median(r[unit] for r in a)
        out.append(f"{mb:.6g} -> {ma:.6g}")
    ns_b = [r["ns/op"] for r in b]
    ns_a = [r["ns/op"] for r in a]
    mb, ma = statistics.median(ns_b), statistics.median(ns_a)
    out.append(f"delta={100 * (ma - mb) / mb:+.1f}%")
    out.append(f"range {min(ns_b):.6g}..{max(ns_b):.6g} / {min(ns_a):.6g}..{max(ns_a):.6g}")
    print(" | ".join(out))
