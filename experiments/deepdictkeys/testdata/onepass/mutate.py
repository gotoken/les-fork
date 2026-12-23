import os,sys,subprocess,re
# usage: python3 -I mutate.py <throwaway copy of the fixed tree> <log dir> [name ...]
root,log=os.path.abspath(sys.argv[1]),os.path.abspath(sys.argv[2])
os.makedirs(log,exist_ok=True)
V,E,B='pkg/eval/value.go','pkg/eval/eval.go','pkg/eval/builtin_methods.go'
orig={p:open(f'{root}/{p}').read() for p in (V,E,B)}
M=[]
def m(name,file,old,new,nth=None,count=1):
    M.append((name,file,old,new,nth,count))
chk='depth >= maxDictKeyDepth {'
m('limit-1',V,chk,'depth >= maxDictKeyDepth-1 {')
m('limit+1',V,chk,'depth >= maxDictKeyDepth+1 {')
m('ge-to-gt',V,chk,'depth > maxDictKeyDepth {')
m('no-limit',V,chk,'depth < 0 {')
vis='''	if visited[v] {
		if _, ok := v.(*DictValue); ok {
			w.sb.WriteString("{...}")
		} else {
			w.sb.WriteString("(...)")
		}
		return nil
	}
'''
lim='''	if depth >= maxDictKeyDepth {
		return ErrDictKeyTooDeep
	}
'''
m('no-visited-check',V,vis,'')
m('no-visited-delete',V,'	defer delete(visited, v)\n','')
m('swap-order',V,vis+lim,lim+vis)
m('cycle-marker-swapped',V,'if _, ok := v.(*DictValue); ok {','if _, ok := v.(*TupleValue); ok {')
# child errors swallowed
m('swallow-tuple',V,'w.writeValue(el, visited, depth+1); err != nil {\n				return err','w.writeValue(el, visited, depth+1); err != nil {\n				return nil')
m('swallow-dict',V,'w.writeValue(e.val, visited, depth+1); err != nil {\n				return err','w.writeValue(e.val, visited, depth+1); err != nil {\n				return nil')
m('swallow-struct',V,'w.writeValue(fVal, visited, depth+1); err != nil {\n					return err','w.writeValue(fVal, visited, depth+1); err != nil {\n					return nil')
m('swallow-writeValue',V,'w.writeContainer(v, visited, depth); err != nil {\n		return err','w.writeContainer(v, visited, depth); err != nil {\n		return nil')
m('swallow-top',V,'return DictKey{}, err\n	}\n	return DictKey{Type: typ','return DictKey{Type: typ}, nil\n	}\n	return DictKey{Type: typ')
m('api-panic-other-value',V,'		panic(err)\n	}\n	return dk','		panic(err.Error())\n	}\n	return dk')
# 8 evaluator paths
for f,tag in ((E,'eval'),(B,'methods')):
    n=orig[f].count('TryMakeDictKey(')
    assert n==4,(f,n)
    for i in range(n):
        m(f'{tag}{i}-MakeDictKey',f,r'dk, err := TryMakeDictKey\((.*)\)\n',r'dk, err := MakeDictKey(\1), error(nil)\n',nth=i,count=4)
        m(f'{tag}{i}-swallow',f,r'(dk, err := TryMakeDictKey\(.*\)\n\s*)if err != nil \{\n\s*return nil, err\n\s*\}',r'\1_ = err',nth=i,count=4)
# one branch back to the old truncation
for t,mark in (('TupleValue','(...)'),('DictValue','{...}'),('StructInstance','(...)')):
    m(f'old-cutoff-{t}',V,lim,f'	if _, ok := v.(*{t}); ok && depth > maxInspectDepth {{\n		w.sb.WriteString("{mark}")\n		return nil\n	}}\n'+lim)
# framing
m('digits-gt',V,'n >= 10; n /= 10','n > 10; n /= 10')
m('digits-100',V,'n >= 10; n /= 10','n >= 100; n /= 10')
m('digits-no-colon',V,'w.omitted += len("0:")','w.omitted += len("0")')
m('digits-only-one',V,'		w.omitted++\n','		break\n')
m('digits-max-4',V,'n >= 10; n /= 10','n >= 10 && n < 100000; n /= 10')
m('omitted-never-updated',V,'	for w.omitted += len("0:"); n >= 10; n /= 10 {\n		w.omitted++\n	}\n','')
m('omitted-overwritten',V,'for w.omitted += len("0:")','for w.omitted = len("0:")')
m('len-ignores-omitted',V,'n := w.sb.Len() + w.omitted - start','n := w.sb.Len() - start')
m('start-ignores-omitted',V,'start := len(w.prefixes), w.sb.Len()+w.omitted','start := len(w.prefixes), w.sb.Len()')
m('at-minus-1',V,'dictKeyPrefix{at: w.sb.Len()}','dictKeyPrefix{at: w.sb.Len() - 1}')
m('at-before-type',V,'''	writeFramedDictField(&w.sb, typ)
	i, start := len(w.prefixes), w.sb.Len()+w.omitted
	w.prefixes = append(w.prefixes, dictKeyPrefix{at: w.sb.Len()})
''','''	at := w.sb.Len()
	writeFramedDictField(&w.sb, typ)
	i, start := len(w.prefixes), w.sb.Len()+w.omitted
	w.prefixes = append(w.prefixes, dictKeyPrefix{at: at})
''')
m('wrong-record',V,'w.prefixes[i].n = n','_ = i\n	w.prefixes[len(w.prefixes)-1].n = n')
m('pos-not-advanced',V,'		pos = p.at\n','')
m('skip-single-prefix',V,'len(w.prefixes) == 0 {','len(w.prefixes) <= 1 {')
m('grow-without-omitted',V,'out.Grow(len(payload) + w.omitted)','out.Grow(len(payload))')

# type arguments put in place after the traversal
m('targs-omitted-missing',V,'		w.omitted += len(ta)\n','')
m('targs-index-zero',V,'out.WriteString(w.typeArgs[^p.n])','out.WriteString(w.typeArgs[0])')
m('targs-index-negated',V,'n: ^len(w.typeArgs)}','n: -len(w.typeArgs)}')
m('targs-no-length',V,'		w.sb.WriteString(strconv.Itoa(len(ta)))\n		w.sb.WriteByte(\':\')\n','')
m('targs-definition-key',V,'		for _, ta := range val.TypeArgs {\n			writeFramedDictField(&sb, ta)\n		}\n','')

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
