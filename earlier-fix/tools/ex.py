import os,subprocess,sys
H='$WORK/min64/ex'
X='print "[x]"\ndef V() -> String: "s"\n';A='print "[a/x]"\ndef V() -> Int: 1\n'
F={'x.les':X,'a/x.les':A,'a/y.les':'def V() -> Int: 1\n','q.les':'module y\ndef V() -> String: "s"\n','d/module.les':'module d\nprint "[d]"\ndef V() -> Int: 1\n',
 'i.les':'interface Base:\n    def Foo(self): Int\ninterface Sub:\n    Base\n    def Bar(self): Int\n','o/i.les':'interface Base:\n    def Zed(self): Int\ninterface Sub:\n    Base\n    def Bar(self): Int\n',
 'b.les':'interface Base:\n    def Foo(self): Int\n','o/b.les':'interface Base:\n    def Zed(self): Int\n','u.les':'import b\ninterface Sub:\n    b::Base\n    def Bar(self): Int\n',
 'w.les':'import "./i" as p\ndef G() -> Int: 1\n','a/json.les':'def V() -> Int: 1\n','r/x.les':'import x\ndef V() -> Float: 2.5\ndef S() -> String: x::V()\n',
 'uu.les':'import "a/x" as m\nimport x\nn: String = x::V()\nN = n\ndef G() -> String: x::V()\n'}
IM='struct S:\n    P: Int\n    def Foo(self) -> Int: 1\n    def Bar(self) -> Int: 2\n'
P=[]
def c(n,s,w): P.append((n,s,w))
c('i-order','import "a/x" as m\nimport "x" as k\nprint m::V(), " ", k::V()\n','[a/x][x]1 s')
c('i-order-rev','import "x" as k\nimport "a/x" as m\nprint m::V(), " ", k::V()\n','[x][a/x]1 s')
c('ii-lazy','import x\nn: String = x::V()\nimport "a/x" as m\nprint n\n','[x][a/x]s')
c('ii-eager-after','import x\nimport "a/x" as m\nn: String = x::V()\nprint n\n','[x][a/x]s')
c('ii-y','import "a/y"\nimport "q" as m\nn: Int = y::V()\nprint n\n','1')
c('iii-lazy','import x\nn: String = x::V()\nimport "a/x"\nprint n\n','[x][a/x]s')
c('iii-after','import x\nimport "a/x"\nn: String = x::V()\nprint n\n','[x][a/x]s')
c('iv-dot','import "./x" as p\nimport x as q\nprint p::V(), q::V()\n','[x]ss')
c('iv-dot-rev','import x as p\nimport "./x" as q\nprint p::V(), q::V()\n','[x]ss')
c('iv-updir','import "a/../x" as p\nimport x as q\nprint p::V(), q::V()\n','[x]ss')
c('iv-parent','import "../ex/x" as p\nimport x as q\nprint p::V(), q::V()\n','[x]ss')
c('iv-slash','import "/x" as p\nimport x as q\nprint p::V(), q::V()\n','[x]ss')
c('iv-linkdir','import "l/x" as p\nimport x as q\nprint p::V(), q::V()\n','[x]ss')
c('iv-linkfile','import y2 as p\nimport x as q\nprint p::V(), q::V()\n','[x]ss')
c('iv-dirmod','import "d/module" as p\nimport d as q\nprint p::V(), q::V()\n','[d]11')
c('v-outer','import x\ndef f() -> Int:\n    import "a/x" as x\n    x::V()\nn: Int = x::V()\nprint n, f()\n','TYPE')
c('v-outer-ok','import x\ndef f() -> Int:\n    import "a/x" as x\n    x::V()\nn: String = x::V()\nprint n, f()\n','[x][a/x]s1')
c('v-implied','import x\ndef f() -> Int:\n    import "a/x"\n    x::V()\nn: String = x::V()\nprint n, f()\n','[x][a/x]s1')
c('v-implied-in','import x\ndef f() -> String:\n    import "a/x"\n    x::V()\nprint f()\n','TYPE')
c('v-type-outside','def f():\n    import x\n    x::V()\nn = f()\nprint n\n','[x]s')
c('v-leak-then-implied','def f() -> String:\n    import x\n    x::V()\nimport "a/x"\nn: Int = x::V()\nprint n, f()\n','[a/x][x]1s')
c('share-if-json','if true:\n    import "a/x" as json\nn: Int = json::V()\nprint n\n','[a/x]1')
c('share-if','import "a/x"\nif true:\n    import x\nn: String = x::V()\nprint n\n','[a/x][x]s')
c('vi-alias','import i as p\nimport "o/i" as m\n'+IM+'def g(v): (v is p::Sub, v is m::Sub)\na, b = g(S(P: 1))\nprint a, b\n','truefalse')
c('vi-qual-alias','import b as q\nimport u\n'+IM+'def g(v): v is u::Sub\nprint g(S(P: 1))\n','true')
c('vi-qual-plain','import b\nimport u\n'+IM+'def g(v): v is u::Sub\nprint g(S(P: 1))\n','true')
c('vi-qual-taken','import u\nimport "o/b" as b\n'+IM+'def g(v): v is u::Sub\nprint g(S(P: 1))\n','true')
c('vi-shared-file','import w\nimport i as q\nimport "o/i" as m\n'+IM+'def g(v): (v is q::Sub, v is m::Sub)\na, b = g(S(P: 1))\nprint a, b\n','truefalse')
c('vii-asself','import "a/y"\nimport q as q\nn: Int = y::V()\nprint n\n','1')
c('vii-asself-lazy','import "a/y"\nn: Int = y::V()\nimport q as q\nprint n\n','1')
c('r1','import "a/x"\nn: Int = x::V()\nimport x\nprint n\n','[a/x][x]1')
c('r2','import "a/x"\nn: Int = x::V()\nimport x\ns: String = x::V()\nprint n, s\n','[a/x][x]1s')
c('r1-func','import "a/x"\ndef f() -> Int: x::V()\nimport x\nn: Int = f()\nprint n, x::V()\n','[a/x][x]1s')
c('r1-inner','import "a/x"\ndef f() -> Int:\n    n: Int = x::V()\n    import x\n    n\nm: Int = f()\nprint m\n','[a/x][x]1')
c('r1-builtin','n = json::Stringify([1])!\nimport "a/json"\nprint n, json::V()\n','[1]1')
c('shadow-after-use','import x\ndef f() -> String:\n    n: String = x::V()\n    import "a/x" as x\n    n\nprint f()\n','[x][a/x]s')
c('rebind','import x\nn: String = x::V()\nimport "a/x" as x\nprint n\n','[x][a/x]s')
c('r1-is','import i\nimport "o/i" as m\n'+IM+'v: i::Sub | Int = S(P: 1)\nb = v is i::Sub\nprint b\n','true')
c('mod','import uu\nprint uu::N, uu::G()\n','[a/x][x]ss')
c('func-lazy','def f() -> String:\n    import x\n    n: String = x::V()\n    import "a/x" as m\n    n\nprint f()\n','[x][a/x]s')
F['b/x.les']='print "[b/x]"\ndef V() -> Float: 2.5\n'
F['t.les']='struct T:\n    P: Int\ndef Mk() -> T: T(P: 1)\n';F['a/t.les']='struct T:\n    P: String\ndef Mk() -> T: T(P: "q")\n'
c('imp-imp','import "a/x"\nn: Int = x::V()\nimport "b/x"\nprint n, x::V()\n','[a/x][b/x]12.5')
c('imp-loop','i = 0\nfor i < 2:\n    import "a/x"\n    n: Int = x::V()\n    import "b/x"\n    m: Float = x::V()\n    print n, m\n    i = i + 1\n','[a/x][b/x]12.512.5')
c('is-struct','import "a/t"\ndef f(v): v is t::T\nw = t::Mk()\nimport t\nprint f(w), f(t::Mk())\n','truefalse')
c('is-iface','import "o/i"\n'+IM+'def f(v): v is i::Sub\nimport i\nprint f(S(P: 1))\n','false')
c('ctor','import "a/t"\ndef f(): t::T(P: "z").P\nimport t\nprint f()\n','z')
c('embed','import "a/t"\nstruct C:\n    t::T\ndef f(): C(P: "z").P\nimport t\nprint f()\n','z')
c('generic','import "a/t"\ndef id[Q](v: Q) -> Q: v\ndef f(): id[t::T](t::Mk()).P\nimport t\nprint f()\n','q')
c('leak-g','def f() -> String:\n    import x\n    x::V()\ndef g() -> String: x::V()\nimport "a/x"\nprint g()\n','TYPE')
F['v.les']='import "o/i" as v\ninterface Base:\n    def Foo(self): Int\ninterface Sub:\n    Base\n    def Bar(self): Int\n'
c('vi-owner-name','import v\n'+IM+'def g(z): z is v::Sub\nprint g(S(P: 1))\n','true')
c('vi-private','import pv\n'+IM+'def g(z): z is pv::Sub\nprint g(S(P: 1))\n','true')
F['pv.les']='interface base:\n    def Foo(self): Int\ninterface Sub:\n    base\n    def Bar(self): Int\n'
c('rebind-regress','import "a/x" as x\nn: Int = x::V()\nimport x\nprint n\n','[a/x][x]1')
c('mix-order-u4','import x\ndef f() -> Int:\n    import "a/x" as ax\n    ax::V()\nn: Int = f()\nprint n, x::V()\n','[x][a/x]1s')
F['a/io.les']='def V() -> Int: 1\n'
c('bufio-io','import "a/io" as io\nimport bufio\nr = bufio::NewReader(io::Stdin)\nprint 1\n','TYPE')
c('func-value-outside','def f() -> Int:\n    import "a/x" as m\n    m::V()\nprint f(), m::V()\n','TYPE')
def setup():
    for k,v in F.items():
        p=f'{H}/{k}';os.makedirs(os.path.dirname(p),exist_ok=True);open(p,'w').write(v)
    for l,t in (('l','.'),('y2.les','x.les')):
        if not os.path.islink(f'{H}/{l}'): os.symlink(t,f'{H}/{l}')
    for n,s,w in P: open(f'{H}/{n}.les','w').write(s)
def run(b,n):
    r=subprocess.run([b,'-t',n+'.les'],cwd=H,capture_output=True,text=True)
    if r.returncode: return 'TYPE'
    o=set()
    for _ in range(12 if n.startswith('vi-') else 1):
        r=subprocess.run([b,n+'.les'],cwd=H,capture_output=True,text=True); o.add(('ERR ' if r.returncode else '')+r.stdout.strip()+(r.stderr.strip()[-60:] if r.returncode else ''))
    return '|'.join(sorted(o))
if __name__=='__main__':
    setup(); bins=[os.path.abspath(b) for b in sys.argv[1:]]
    for n,s,w in P:
        r=[run(b,n) for b in bins]
        print(f'{n:22} want {w}'); print('   ',' ; '.join(f"{os.path.basename(b)[4:]}={'ok' if x==w else 'x '+x}" for b,x in zip(bins,r)))
