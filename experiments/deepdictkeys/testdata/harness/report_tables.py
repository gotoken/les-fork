# Emit markdown tables (medians, before -> after) from two benchmark logs.
import statistics, sys
from summarize_lib import load

def fmt(x):
    return f"{x:,.0f}" if x >= 1000 else f"{x:.4g}"

b, a = load(sys.argv[1]), load(sys.argv[2])
print("| ベンチ | ns/op | 差 | B/op | allocs/op | ns/op 最小..最大 (前 / 後) |")
print("|---|---|---|---|---|---|")
for name in a:
    cells = []
    for unit in ("ns/op", "B/op", "allocs/op"):
        mb = statistics.median(r[unit] for r in b[name])
        ma = statistics.median(r[unit] for r in a[name])
        cells.append((mb, ma))
    (nb, na) = cells[0]
    rb = [r["ns/op"] for r in b[name]]
    ra = [r["ns/op"] for r in a[name]]
    print(f"| {name.replace('BenchmarkExp', '')} | {fmt(nb)} → {fmt(na)} | {100*(na-nb)/nb:+.1f}% | "
          f"{fmt(cells[1][0])} → {fmt(cells[1][1])} | {fmt(cells[2][0])} → {fmt(cells[2][1])} | "
          f"{fmt(min(rb))}..{fmt(max(rb))} / {fmt(min(ra))}..{fmt(max(ra))} |")
