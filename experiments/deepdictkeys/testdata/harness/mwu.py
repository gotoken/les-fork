# Two-sided Mann-Whitney U test (normal approximation) on ns/op of two logs.
import math, sys
from summarize_lib import load
b, a = load(sys.argv[1]), load(sys.argv[2])
for name in a:
    x = [r["ns/op"] for r in b[name]]
    y = [r["ns/op"] for r in a[name]]
    u = sum((q > p) + 0.5 * (q == p) for p in x for q in y)
    n, m = len(x), len(y)
    z = (u - n * m / 2) / math.sqrt(n * m * (n + m + 1) / 12)
    print(name.replace("BenchmarkExp", ""), f"P(after>before)={u/(n*m):.2f} p={math.erfc(abs(z)/math.sqrt(2)):.3f}")
