"""usage: show.py results.jsonl [md] -- print the measured runs, the predictions and whether f2check agrees"""
import json,sys
def o(r):
    if r is None: return '-'
    e=r['err'].split(' / ')[0]
    return f"{r['code']} {r['out']!r}"+(f" {e}" if e else '')
for l in open(sys.argv[1]):
    r=json.loads(l); chk={}
    for x in r['check']:
        x=x.strip()
        if x[:2] in('a:','b:') or x[:2] in('a(','b('):
            chk.setdefault(x[0],[]).append(x.split(':',1)[1].split()[0])
    chk['t']=[x.split(':',1)[1].split()[0] for x in map(str.strip,r.get('check_tail',[])) if x[:2]=='a:']
    def ok(p,g):
        if p=='!version': return set(g)=={'accept'} # decided while running
        return ok2(p,g)
    def ok2(p,g): return (p[1:] in g) if p[0]=='!' else (set(g)<={'accept','unknown'} or (p.startswith('<input') and g==['missing']))
    flag=[v for v in ('abt' if r['t'] else 'ab') if not ok(r[v],chk.get(v,[]))]
    print(f"## {r['id']}  a={r['a']!r} b={r['b']!r} model={chk}{'  <<< MODEL DIFFERS '+str(flag) if flag else ''}")
    for k in('base-t','base','base-api','trial-t','trial','trial-api'):
        if k in r: print(f"   {k:10} {o(r[k])}")
