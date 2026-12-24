# usage: python3 -I sens.py <throwaway copy of the fixed tree with zz_diff_test.go and zz_refs_test.go>
# Each of the mutations must make TestDiff fail.
import os,subprocess,sys
root=os.path.abspath(sys.argv[1])
p=root+'/pkg/eval/value.go'
o=open(p).read()
M={
'digits-wrong':('n >= 10; n /= 10','n > 10; n /= 10'),
'pre-force':('	case *TupleValue:\n		if val.IsVariadic {','	case *TupleValue:\n		for _, el := range val.Elements {\n			Force(el)\n		}\n		if val.IsVariadic {'),
'limit-off-by-one':('len(stack) >= maxDictKeyDepth {','len(stack) > maxDictKeyDepth {'),
'type-args-not-counted':('		w.omitted += len(ta)\n',''),
'type-args-wrong-index':('out.WriteString(w.typeArgs[^p.n])','out.WriteString(w.typeArgs[0])'),
'sharing-as-cycle':('			delete(visited, f.container)\n',''),
}
for n,(a,b) in M.items():
    assert o.count(a)==1,n
    open(p,'w').write(o.replace(a,b))
    r=subprocess.run(f"cd {root} && ulimit -v 6000000 && DIFF_N=30000 timeout -k 5 280 go test -count=1 -run TestDiff -v -timeout 270s ./pkg/eval",shell=True,capture_output=True,text=True)
    lines=[l for l in r.stdout.splitlines() if 'zz_diff' in l or l.startswith('--- FAIL')]
    print(n,r.returncode,' | '.join(lines)[:220],flush=True)
open(p,'w').write(o)
