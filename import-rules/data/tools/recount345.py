"""usage: recount345.py ROOT -- count lines that look like an import inside Go test string literals (regex only, no parser)"""
import re,sys,glob,collections
n=collections.Counter(); 
for f in glob.glob(sys.argv[1]+'/**/*_test.go',recursive=True):
    s=open(f).read()
    lits=re.findall(r'`[^`]*`|"(?:\\.|[^"\\\n])*"',re.sub(r'(?m)^import \((?:.|\n)*?^\)|^import ".*"$','',s))
    for l in lits:
        raw=l[1:-1]
        if l[0]=='"': raw=raw.replace('\\n','\n').replace('\\t','\t').replace('\\"','"')
        for name,rx in (('line start',r'(?m)^import[ \t]+["\w]'),('line start or indented',r'(?m)^[ \t]*import[ \t]+["\w]'),('strict end',r'(?m)^[ \t]*import[ \t]+("[^"\n]+"|\w+)([ \t]+as[ \t]+\w+)?[ \t]*(#.*)?$'),('after ; too',r'(?m)(^|;)[ \t]*import[ \t]+["\w]')):
            n[name]+=len(re.findall(rx,raw))
print(dict(n))
