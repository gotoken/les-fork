import json,collections,sys,os
E=[json.loads(l) for l in open(sys.argv[1])]; S=[json.loads(l) for l in open(sys.argv[2])]
P=[e for e in E if e['ev']=='parse']
print('events',collections.Counter(e['ev'] for e in E))
print('parses',len(P),'with imports',sum(bool(p['imports']) for p in P),'unique inputs',len({p['src'] for p in P}))
U={}
for p in P: U.setdefault(p['src'],p)
I=[p for p in U.values() if p['imports']]
c=collections.Counter((i['Place'],'err' if p['errs'] else 'ok') for p in I for i in p['imports'])
print('unique inputs with import',len(I),'imports by place',dict(c))
print('all parses: imports',collections.Counter(i['Place'] for p in P for i in p['imports'] or []))
for p in I:
  for i in p['imports']:
    if i['Place']!='head': print('NONHEAD',p.get('file'),p.get('line'),i)
st={s['Src'] for s in S if s['N'] and s['Source']=='gotest'}
al={s['Src'] for s in S if s['N']}
print('static distinct test inputs with import',len(st),'seen at run time',len(st&set(U)))
print('runtime-only inputs (not a static constant/.les/doc block):')
n=0
for p in I:
  if p['src'] not in al: n+=1; print('  R',p.get('file'),p.get('line'),p.get('name'),len(p['imports']),[i['Place'] for i in p['imports']],repr(p['src'][:70]))
print(n)
print('static-only:')
for s in S:
  if s['N'] and s['Source']=='gotest' and s['Src'] not in U: print('  S',s['File'],s['Line'],s['Shape'],s['N'],s['Errs'],repr(s['Src'][:80]))
# multi-input sessions
prog={p['prog']:p for p in P}
ev=collections.defaultdict(list)
for e in E:
  if e['ev']=='eval': ev[(e['pid'],e['evr'])].append(e)
inf=collections.defaultdict(list)
for e in E:
  if e['ev']=='infer': inf[(e['pid'],e['inf'])].append(e)
def rep(name,m):
  multi=[v for v in m.values() if len(v)>1]
  print(name,'sessions',len(m),'with >1 program',len(multi))
  for v in multi:
    imps=[[ (i['Path'],i['Alias']) for i in (prog.get(x['prog'],{}).get('imports') or [])] for x in v]
    if any(imps): print('   ',v[0].get('file'),[x.get('line') for x in v],imps)
progp={(p['pid'],p['prog']):p for p in P}
prog={k[1]:v for k,v in progp.items()} if len({p['pid'] for p in P})==1 else prog
class D(dict): pass
def rep2(name,m):
  multi=[v for v in m.values() if len(v)>1]
  print(name,'sessions',len(m),'with >1 program',len(multi))
  for v in multi:
    imps=[[ (i['Path'],i['Alias']) for i in (progp.get((x['pid'],x['prog']),{}).get('imports') or [])] for x in v]
    if any(imps): print('   ',v[0].get('file'),[x.get('line') for x in v],imps)
rep2('evaluator',ev); rep2('inferencer',inf)
L={ (e['path'],e['mod'],os.path.basename(e['canon'])) for e in E if e['ev']=='load'}
print('loads',sum(e['ev']=='load' for e in E)); print('declared name != tail:',sorted({x for x in L if x[1]!=os.path.basename(x[0])}))
