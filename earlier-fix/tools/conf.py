import ex,os
ex.setup();H=ex.H
W=lambda n,s:open(f'{H}/{n}.les','w').write(s)
def ind(s): return ''.join('    '+l+'\n' for l in s.splitlines())
D={'順序 a/x→x・別名':('import "a/x" as m\nimport "x" as k\n','m::V().String() + " " + k::V()','1 s'),
'順序 x→a/x・別名':('import "x" as k\nimport "a/x" as m\n','m::V().String() + " " + k::V()','1 s'),
'順序 a/x as m→x':('import "a/x" as m\nimport x\nn: String = x::V()\n','m::V().String() + n','1s'),
'順序 x→a/x as m':('import x\nimport "a/x" as m\nn: String = x::V()\n','m::V().String() + n','1s'),
'別名なし a/x→x':('import "a/x"\nimport x\nn: String = x::V()\n','n','s'),
'別名なし x→a/x':('import x\nimport "a/x"\nn: String = x::V()\n','n','s'),
'遅延 x::V()→a/x as m':('import x\nn: String = x::V()\nimport "a/x" as m\n','n','s'),
'遅延 x::V()→a/x':('import x\nn: String = x::V()\nimport "a/x"\n','n','s'),
'同一モジュールを別名で再利用':('import x as p\nimport x as q\nimport x\n','p::V() + q::V() + x::V()','sss')}
B={'基点':'../les-base','最小版':'./les-min'}
i=0
print('| 項目 | 場所 | 期待 | 基点 | 最小版 |\n|---|---|---|---|---|')
for k,(a,e,w) in D.items():
    for pl in ('最上位','関数内','モジュール内'):
        i+=1
        if pl=='最上位': W(f'cf{i}',a+f'print {e}\n')
        elif pl=='関数内': W(f'cf{i}','def f() -> String:\n'+ind(a)+f'    {e}\nprint f(), " ", f()\n')
        else: W(f'cm{i}',a+f'def G() -> String: {e}\n'); W(f'cf{i}',f'import cm{i} as z\nprint z::G()\n')
        r=[ex.run(os.path.abspath(b),f'cf{i}') for b in B.values()]
        print(f'| {k} | {pl} | `{w}` | `{r[0]}` | `{r[1]}` |')
