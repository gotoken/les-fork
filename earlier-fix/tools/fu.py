import ex,os,subprocess
ex.setup();H=ex.H
L=[('F1a 同名の付け直し（遅延）','import x\nn: String = x::V()\nimport "a/x" as x\nprint n\n','`s`。型は String'),
('F1b 同名の付け直し（関数）','import x\ndef f() -> String: x::V()\nimport "a/x" as x\nn: String = f()\nprint n\n','`s`'),
('F1c 付け直しで、基点では偶然正しかったもの','import "a/x" as x\nn: Int = x::V()\nimport x\nprint n\n','`1`'),
('F2a 関数内だけの import を外の値に使う','def f() -> Int:\n    import "a/x" as m\n    m::V()\nprint f(), m::V()\n','型検査で拒否'),
('F2b 同上。後の import で別のモジュールになる','def f() -> String:\n    import x\n    x::V()\ndef g() -> String: x::V()\nimport "a/x"\nn: String = g()\nprint n\n','型検査で拒否'),
('F3 遅延した `is` の interface 名','import "o/i"\n'+ex.IM+'def f(v): v is i::Sub\nimport i\nprint f(S(P: 1))\n','`false`（書いた位置の i は o/i）'),
('F4 公開 interface が非公開 interface を埋め込む','import pv\n'+ex.IM+'def g(z): z is pv::Sub\nprint g(S(P: 1))\n','`true`'),
('F5 シンボリックリンクで2回初期化','import x as p\nimport y2 as q\nprint p::V(), q::V()\n','`[x]ss`'),
('F6 bufio と io','import bufio\nimport "a/io"\nimport os\nr = bufio::NewReader("abc")\nprint "ok"\n','')]
for i,(t,s,w) in enumerate(L):
    open(f'{H}/fu{i}.les','w').write(s)
    print(f'### {t}\n\n```python\n{s}```\n\n期待: {w}\n')
    for n,b in (('基点','../les-base'),('最小版','./les-min')):
        b=os.path.abspath(b)
        r=subprocess.run([b,f'fu{i}.les'],cwd=H,capture_output=True,text=True)
        print(f'- {n}: 終了コード {r.returncode}、出力 `{r.stdout.strip()}` {r.stderr.strip()}')
    print()
