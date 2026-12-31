import json,collections,sys
R=[json.loads(l) for l in open(sys.argv[1])]
C=collections.Counter(); inp=collections.Counter(); files=collections.defaultdict(set)
for r in R:
    k=(r['Source'],r.get('Lang') or r.get('Shape') or '')
    inp[k+(r['Kind'],'err' if r['Errs'] else 'ok')]+=1
    for i in r['Imports'] or []:
        C[k+(i['Place'],'err' if r['Errs'] else 'ok')]+=1; files[r['Source']].add(r['File'])
print('imports');[print(' ',k,v) for k,v in sorted(C.items())]
print('inputs');[print(' ',k,v) for k,v in sorted(inp.items())]
print({k:len(v) for k,v in files.items()})
print('NON-HEAD')
for r in R:
    for i in r['Imports'] or []:
        if i['Place']!='head': print(r['File'],r['Line'],r.get('Shape') or r.get('Lang'),'src line',i['Line'],i['Place'],i['Path'],i['Alias'],i['Container'],i['Before'],'ERR' if r['Errs'] else '')
print('NO IMPORT BUT WORD')
for r in R:
    if r['Kind']=='none' and 'import' in r['Src'] : print(r['File'],r['Line'],r.get('Shape') or r.get('Lang'),repr(r['Src'][:90]))
