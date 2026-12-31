# no aliases: all uses lazy / in functions; compare mismatches among binaries
import random,subprocess,sys,re,os
from collections import Counter
from concurrent.futures import ThreadPoolExecutor
bins=sys.argv[3:]; N=int(sys.argv[1]); R=random.Random(int(sys.argv[2])); TY={'Int':'1','String':'s','Float':'2.5'}; IMP=['import x','import "a/x"']+{'b':['import "b/x"'],'m':['import "b/x"','import "a/x" as m','import x as m'],'r':['import "a/x" as x']}.get(os.environ.get('IMP'),[])
def gen():
    k=[0];late=[]
    def blk(ind,d,n):
        o=[]
        for _ in range(n):
            r=R.random()
            if r<.4: o.append(ind+R.choice(IMP))
            elif r<.8 or d>1:
                i=k[0];k[0]+=1
                if R.random()<.5: o.append(f'{ind}n{i} = x::V()')
                else: o.append(f'{ind}def n{i}(): x::V()'.replace('n','g',1) if 0 else f'{ind}def g{i}(): x::V()'); 
                if o[-1].strip().startswith('def'): o.append(f'{ind}n{i} = g{i}()')
                o[-1]=o[-1].replace(f'n{i} =',f'n{i}: @{i}@ =')
                (late if not ind else o).append(f'{ind}print "{i}=", n{i}, ";"')
            else:
                c=R.randint(100,999999)
                q=R.random()
                if q<.2: o+=[ind+'if true:']+blk(ind+'    ',d+1,2)
                elif q<.35: o+=[ind+'match 1:',ind+'    case Int:']+blk(ind+'        ',d+1,2)
                elif q<.5: o+=[ind+'match 1:',ind+'    case Int as z:']+blk(ind+'        ',d+1,2)
                elif q<.6: o+=[f'{ind}i{c} = 0',f'{ind}for i{c} < 2:']+blk(ind+'    ',d+1,2)+[f'{ind}    i{c} = i{c} + 1']
                elif q<.7: o+=[f'{ind}h{c} = ||:']+blk(ind+'    ',d+1,2)+[ind+'    0']; (late if not ind else o).append(f'{ind}print h{c}(), ";"')
                else:
                    o+=[f'{ind}def f{c}():']+blk(ind+'    ',d+1,2)+[ind+'    0']; (late if not ind else o).append(f'{ind}print f{c}(), ";"')
        return o
    b=blk('',0,R.randint(3,5)); return '\n'.join(['import "a/x"' if R.random()<.7 else 'import x']+b+late)+'\n',k[0]
def run(b,s,i,t=0):
    f=f'y{i}_{os.path.basename(b)}.les';open(f,'w').write(s)
    p=subprocess.run([b]+(['-t']if t else[])+[f],capture_output=True,text=True,timeout=20);return p.returncode,p.stdout,p.stderr
def one(a):
    i,(s,n)=a;res=[]
    for b in bins:
        def f(A):
            q=s
            for j,v in enumerate(A): q=q.replace(f': @{j}@ ',f': {v} ' if v else ' ')
            return q
        A=[None]*n
        if run(b,f(A),i,1)[0]: res.append(('static',f(A)));continue
        for j in range(n):
            for t in TY:
                A[j]=t
                if run(b,f(A),i,1)[0]==0: break
            else: A[j]=None
        rc,o,e=run(b,f(A),i)
        bad=any(A[int(m[1])] and TY[A[int(m[1])]]!=m[2] for m in re.finditer(r'(\d+)=([^;]*);',o))
        res.append(('MISMATCH' if bad else 'runtime' if rc else 'ok',f(A)))
    return res
J=[Counter() for _ in bins];JX={};C=[Counter() for _ in bins];ex=[None]*len(bins)
with ThreadPoolExecutor(4) as P:
    for r in P.map(one,enumerate([gen() for _ in range(N)])):
        for j,(k,s) in enumerate(r):
            if r[0][0]=='ok':
                kk=k if k!='ok' else ('same' if s==r[0][1] else 'ok-other-type'); J[j][kk]+=1
                if kk!='same' and (( j,kk) not in JX or len(r[0][1])<len(JX[j,kk])): JX[j,kk]=r[0][1]
            C[j][k]+=1
            if k=='MISMATCH' and (ex[j] is None or len(s)<len(ex[j])): ex[j]=s
for b,c,e in zip(bins,C,ex): print(b,dict(c)); print(e)

print('=== among programs correct on base')
for b,c in zip(bins,J): print(b,dict(c))
for k,v in JX.items(): print('---',bins[k[0]],k[1]);print(v)
