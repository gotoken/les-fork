# Parser for go test -benchmem output.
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

