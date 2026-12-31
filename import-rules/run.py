import os,subprocess,sys
B=os.path.abspath('bin')
def run(name,files,inputs=('main.les',),args=(),stdin='',api_only=False):
    d=os.path.abspath('t/'+name)
    print('##',name)
    for tag in ('base','trial'):
        for mode in ('-t','run','api'):
            if api_only and mode!='api': continue
            dd=d+'/'+tag+mode.replace('-','_')
            for f,s in files.items():
                p=os.path.join(dd,f); os.makedirs(os.path.dirname(p),exist_ok=True); open(p,'w').write(s)
            cmd={'-t':[B+'/les-'+tag,'-t','main.les'],'run':[B+'/les-'+tag,'main.les'],'api':[B+'/api-'+tag,*args,*inputs]}[mode]
            r=subprocess.run(cmd,cwd=dd,input=stdin,capture_output=True,text=True,timeout=10)
            print(f'  {tag:5} {mode:3} rc={r.returncode} {r.stdout!r} {r.stderr.strip()[:170]!r}')
    for f in ('main.les',):
        if len(inputs)==1:
            r=subprocess.run([B+'/f2check','main.les'],cwd=dd,capture_output=True,text=True); print('   ',r.stdout.replace('\n',' | '))
        else:
            r=subprocess.run([B+'/f2check','-session',*inputs],cwd=dd,capture_output=True,text=True); print('   ',r.stdout.replace('\n',' | '))
X='print "[x]"\ndef V() -> String: "s"\n'; A='print "[a/x]"\ndef V() -> Int: 1\n'
P='print "[p]"\ndef V() -> String: "p"\n';Q='print "[q]"\ndef V() -> String: "q"\n'
# 1 file generated/overwritten in between
run('gen-overwrite',{'g.les':'def V() -> Int: 1\n','main.les':'import fs\nfs::WriteFile("g.les", "def V() -> String: \\"zz\\"\\n")!\nimport g\nn: Int = g::V()\nprint n\n'})
run('gen-overwrite-init',{'g.les':'def V() -> Int: 1\n','a.les':'import fs\nfs::WriteFile("g.les", "def V() -> String: \\"zz\\"\\n")!\n','main.les':'import a\nimport g\nn: Int = g::V()\nprint n\n'})
run('gen-new',{'main.les':'import fs\nfs::WriteFile("g.les", "def V() -> String: \\"zz\\"\\n")!\nimport g\nprint g::V()\n'})
run('chdir',{'g.les':'def V() -> Int: 1\n','d/g.les':'def V() -> String: "zz"\n','main.les':'import os\nos::Chdir("d")!\nimport g\nn: Int = g::V()\nprint n\n'})
# 2 module decl w/ non-identifier path
run('mymod-decl',{'my-mod.les':'module my_mod\ndef V() -> Int: 5\n','main.les':'import "my-mod"\nprint my_mod::V()\n'})
# 3 session of independent scripts
run('sess-indep',{'p/x.les':P,'q/x.les':Q,'i1.les':'import "p/x" as db\nprint db::V()\n','i2.les':'import "q/x" as db\nprint db::V()\n'},('i1.les','i2.les'),api_only=True)
# failed input leaves name
run('sess-fail-after-import',{'p/x.les':P,'q/x.les':Q,'i1.les':'import "p/x" as db\nprint 1/0\n','i2.les':'import "q/x" as db\nprint db::V()\n'},('i1.les','i2.les'),api_only=True)
run('sess-fail-builtin',{'a/json.les':'def V() -> Int: 1\n','i1.les':'print [1,2][9]!, json::Stringify([1])!\n','i2.les':'import "a/json"\nprint json::V()\n'},('i1.les','i2.les'),api_only=True)
# 4 cross-file others
T={"x.les": 'struct T:\n    P: Int\ndef Mk() -> T: T(P: 1)\ndef V() -> String: "s"\n', "a/x.les": 'struct T:\n    P: String\ndef Mk() -> T: T(P: "q")\ndef V() -> Int: 1\n'}
def cr(n,m,main): run('cr-'+n,dict(T,**{'m.les':m,'main.les':'import m\nimport x\n'+main}))
cr('method-default','import "a/x"\nstruct B:\n    v: Int\n    def M(self, w: Int = x::V()) -> Int: w\n','n: Int = m::B(v: 1).M()\nprint n\n')
cr('init-body','import "a/x"\nstruct B:\n    v: Int\n    def init(self):\n        self.v = x::V()\n','n: Int = m::B().v\nprint n\n')
cr('field-annot','import "a/x"\nstruct B:\n    t: x::T\ndef Mk() -> x::T: x::Mk()\n','b = m::B(t: m::Mk())\nprint b.t.P\nprint b is m::B\n')
cr('init-param-annot','import "a/x"\nstruct B:\n    s: String\n    def init(self, t: x::T):\n        self.s = t.P\ndef Mk() -> x::T: x::Mk()\n','b = m::B(m::Mk())\nprint b.s\n')
cr('func-param-annot','import "a/x"\ndef F(t: x::T) -> String: t.P\ndef Mk() -> x::T: x::Mk()\n','print m::F(m::Mk())\n')
cr('iface-embed-embed','import "a/x"\ninterface I[U]:\n    def Get(self): U\nstruct S:\n    def Get(self) -> x::T: x::Mk()\ndef Make(): S()\ndef C(v): v is I[x::T]\n','print m::C(m::Make())\n')
cr('embedded-init','import "a/x"\nstruct Base:\n    v: Int\n    def init(self, v: Int = x::V()):\n        self.v = v\nstruct D:\n    Base\n','n: Int = m::D().v\nprint n\n')
cr('constraint','import "a/x"\ninterface I:\n    def Get(self): Int\nstruct Box[U: I]:\n    v: U\n','print "ok"\n')
cr('two-alias-same-struct','V=1\n','import "a/x" as k\nprint x::Mk() is k::T, k::Mk() is k::T, k::Mk() is x::T\nprint k::Mk().P\n')
