import sys,re,statistics as st,collections
d=collections.OrderedDict()
for f in sys.argv[1:]:
    for l in open(f):
        m=re.match(r'BenchmarkKey/(\S+?)/(\S+?)(-\d+)?\s+\d+\s+([\d.]+) ns/op\s+([\d.e+]+) keylen\s+(\d+) B/op\s+(\d+) allocs',l)
        if m: d.setdefault((m[1],m[2]),[]).append((float(m[4]),int(m[6]),int(m[7]),float(m[5])))
print('| case | variant | ns/op median (min..max) | B/op | allocs | key len | n |\n|---|---|--:|--:|--:|--:|--:|')
for (c,v),x in d.items():
    ns=[a[0] for a in x]
    print(f'| {c} | {v} | {st.median(ns):,.0f} ({min(ns):,.0f}..{max(ns):,.0f}) | {st.median(a[1] for a in x):,.0f} | {st.median(a[2] for a in x):,.0f} | {x[0][3]:,.0f} | {len(x)} |')
