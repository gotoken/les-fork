import re,glob,ast,sys
tot=0;files=0;rows=[]
for f in sorted(glob.glob('ar/base/**/*_test.go',recursive=True)):
    files+=1; s=open(f).read()
    i=0
    for m in re.finditer(r'//[^\n]*|/\*.*?\*/|`[^`]*`|"(?:\\.|[^"\\\n])*"|\'(?:\\.|[^\'\\])+\'',s,re.S):
        t=m.group()
        if t[0]=='`': v=t[1:-1]
        elif t[0]=='"':
            try:v=ast.literal_eval(t)
            except Exception:v=t
        else: continue
        n=0
        for k,l in enumerate(re.split(r'[\n;]',v)):
            if re.match(r'\s*import\s+("[^"]+"|[A-Za-z_./\-]\S*)(\s+as\s+\w+)?\s*(#.*)?$',l): n+=1
        if n: rows.append((f,s.count('\n',0,m.start())+1,n,v)); tot+=n
print(files,tot,len(rows))
# indented or non-leading
for f,l,n,v in rows:
    seen=False
    for x in v.split('\n'):
        if re.match(r'\s*import\s',x):
            if seen or x[0] in ' \t': print('MID/IND',f,l,repr(x),repr(v[:80]))
        elif x.strip() and not re.match(r'\s*(#|module\b)',x): seen=True
