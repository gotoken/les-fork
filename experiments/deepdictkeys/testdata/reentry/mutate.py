import os,sys,subprocess,re
# usage: python3 -I mutate.py <throwaway copy of the fixed tree> <log dir> [name ...]
root,log=os.path.abspath(sys.argv[1]),os.path.abspath(sys.argv[2])
os.makedirs(log,exist_ok=True)
V,E,B='pkg/eval/value.go','pkg/eval/eval.go','pkg/eval/builtin_methods.go'
orig={p:open(f'{root}/{p}').read() for p in (V,E,B)}
M=[]
def m(name,file,old,new,nth=None,count=1):
    M.append((name,file,old,new,nth,count))
chk='len(stack) >= maxDictKeyDepth {'
m('limit-1',V,chk,'len(stack) >= maxDictKeyDepth-1 {')
m('limit+1',V,chk,'len(stack) >= maxDictKeyDepth+1 {')
m('ge-to-gt',V,chk,'len(stack) > maxDictKeyDepth {')
m('no-limit',V,chk,'len(stack) < 0 {')
vis='''		if visited[v] {
			if typ == "Dict" {
				w.sb.WriteString("{...}")
			} else {
				w.sb.WriteString("(...)")
			}
			w.endPayload(prefix)
			continue
		}
'''
lim='''		if len(stack) >= maxDictKeyDepth {
			return ErrDictKeyTooDeep
		}
'''
m('no-visited-check',V,vis,'')
m('no-visited-delete',V,'			delete(visited, f.container)\n','')
m('visited-root-missing',V,'map[any]bool{root: true}','map[any]bool{}')
m('no-visited-set',V,'		visited[v] = true\n','')
m('swap-order',V,vis+lim,lim+vis)
m('cycle-marker-swapped',V,'if typ == "Dict" {','if typ != "Dict" {')
m('cycle-no-end',V,'			w.endPayload(prefix)\n','')
m('swallow-limit',V,'			return ErrDictKeyTooDeep\n','			return nil\n')
m('child-prefix-missing',V,'		child.prefix = prefix\n','		_ = prefix\n')
m('pop-no-end',V,'				w.endPayload(f.prefix)\n','				_ = f\n')
m('missing-field-ends',V,"			w.sb.WriteByte('0')\n		}\n	}\n	return nil, false","			w.sb.WriteByte('0')\n			return nil, false\n		}\n	}\n	return nil, false")
m('swallow-top',V,'return DictKey{}, err\n	}\n	return DictKey{Type: typ','return DictKey{Type: typ}, nil\n	}\n	return DictKey{Type: typ')
m('api-panic-other-value',V,'		panic(err)\n	}\n	return dk','		panic(err.Error())\n	}\n	return dk')
# 8 evaluator paths
for f,tag in ((E,'eval'),(B,'methods')):
    n=orig[f].count('TryMakeDictKey(')
    assert n==4,(f,n)
    for i in range(n):
        m(f'{tag}{i}-MakeDictKey',f,r'dk, err := TryMakeDictKey\((.*)\)\n',r'dk, err := MakeDictKey(\1), error(nil)\n',nth=i,count=4)
        m(f'{tag}{i}-swallow',f,r'(dk, err := TryMakeDictKey\(.*\)\n\s*)if err != nil \{\n\s*return nil, err\n\s*\}',r'\1_ = err',nth=i,count=4)
for t,mark in (('Tuple','(...)'),('Dict','{...}'),('Struct','(...)')):
    m(f'old-cutoff-{t}',V,lim,f'		if typ == "{t}" && len(stack) > maxInspectDepth {{\n			w.sb.WriteString("{mark}")\n			w.endPayload(prefix)\n			continue\n		}}\n'+lim)
# framing
m('digits-gt',V,'n >= 10; n /= 10','n > 10; n /= 10')
m('digits-100',V,'n >= 10; n /= 10','n >= 100; n /= 10')
m('digits-no-colon',V,'w.omitted += len("0:")','w.omitted += len("0")')
m('digits-only-one',V,'		w.omitted++\n','		break\n')
m('digits-max-4',V,'n >= 10; n /= 10','n >= 10 && n < 100000; n /= 10')
m('omitted-never-updated',V,'	for w.omitted += len("0:"); n >= 10; n /= 10 {\n		w.omitted++\n	}\n','')
m('omitted-overwritten',V,'for w.omitted += len("0:")','for w.omitted = len("0:")')
m('len-ignores-omitted',V,'n := w.sb.Len() + w.omitted - w','n := w.sb.Len() - w')
m('start-ignores-omitted',V,'n: w.sb.Len() + w.omitted}','n: w.sb.Len()}')
m('at-minus-1',V,'dictKeyPrefix{at: w.sb.Len(), n: w.sb.Len() +','dictKeyPrefix{at: w.sb.Len() - 1, n: w.sb.Len() +')
m('type-after-prefix',V,'''		writeFramedDictField(&w.sb, typ)
		prefix := w.startPayload()
''','''		prefix := w.startPayload()
		writeFramedDictField(&w.sb, typ)
''')
m('wrong-record',V,'w.prefixes[prefix].n = n','w.prefixes[len(w.prefixes)-1].n = n')
m('pos-not-advanced',V,'		pos = p.at\n','')
m('skip-single-prefix',V,'len(w.prefixes) == 0 {','len(w.prefixes) <= 1 {')
m('grow-without-omitted',V,'out.Grow(len(payload) + w.omitted)','out.Grow(len(payload))')

# type arguments put in place after the traversal
m('targs-omitted-missing',V,'		w.omitted += len(ta)\n','')
m('targs-index-zero',V,'out.WriteString(w.typeArgs[^p.n])','out.WriteString(w.typeArgs[0])')
m('targs-index-negated',V,'n: ^len(w.typeArgs)}','n: -len(w.typeArgs)}')
m('targs-no-length',V,'		w.sb.WriteString(strconv.Itoa(len(ta)))\n		w.sb.WriteByte(\':\')\n','')
m('targs-definition-key',V,'		for _, ta := range val.TypeArgs {\n			writeFramedDictField(&sb, ta)\n		}\n','')

# the slices are those the traversal started with, and they are not copied
m('reread-tuple-slice',V,'el := f.elems[0]\n','el := val.Elements[len(val.Elements)-len(f.elems)]\n')
m('reread-field-order',V,'fName := f.fields[0]\n','fName := val.Def.FieldOrder[len(val.Def.FieldOrder)-len(f.fields)]\n')
m('reread-tuple-header',V,'		if len(f.elems) > 0 {\n			el := f.elems[0]\n			f.elems = f.elems[1:]\n','		if i := len(f.elems); i > 0 {\n			el := val.Elements[0]\n			if i <= len(val.Elements) {\n				el = val.Elements[len(val.Elements)-i]\n			}\n			f.elems = f.elems[1:]\n')
m('copy-elements',V,'f.elems = val.Elements\n','f.elems = append([]Value(nil), val.Elements...)\n')
m('copy-field-names',V,'f.fields = val.Def.FieldOrder\n','f.fields = append([]string(nil), val.Def.FieldOrder...)\n')

only=sys.argv[3:]
for name,f,old,new,nth,count in M:
    if only and name not in only: continue
    for p,s in orig.items(): open(f'{root}/{p}','w').write(s)
    s=orig[f]
    if nth is None:
        assert s.count(old)==1,(name,s.count(old))
        s=s.replace(old,new)
    else:
        ms=list(re.finditer(old,s)); assert len(ms)==count,(name,len(ms))
        x=ms[nth]; s=s[:x.start()]+x.expand(new)+s[x.end():]
    open(f'{root}/{f}','w').write(s)
    r=subprocess.run(f"cd {root} && ulimit -v 4000000 && timeout -k 5 300 go test -count=1 -run 'DictDeepKey|DictKeyAPI' ./pkg/eval",shell=True,capture_output=True,text=True)
    out=r.stdout+r.stderr
    open(f'{log}/{name}.log','w').write(out)
    fails=sorted(set(re.findall(r'--- FAIL: (Test[A-Za-z]+)',out)))
    how='build failed' if '[build failed]' in out else ('PASS(survived)' if r.returncode==0 else 'FAIL rc=%d'%r.returncode)
    extra=''
    if not fails and r.returncode:
        mm=re.search(r'^(panic:.*|fatal error:.*)$',out,re.M); extra=mm.group(1)[:120] if mm else out[-200:]
    print(f'{name}\t{how}\t{",".join(fails)} {extra}',flush=True)
for p,s in orig.items(): open(f'{root}/{p}','w').write(s)
