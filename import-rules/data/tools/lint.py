"""usage: lint.py report.md -- publication checks: bare references, mentions, URLs, local paths, table columns"""
import re,sys
s=open(sys.argv[1]).read()
t=re.sub(r'```.*?```','',s,flags=re.S); t=re.sub(r'<code>.*?</code>','',t); t2=re.sub(r'`[^`\n]*`','',t)
print('bare refs',re.findall(r'#\d+',t2),'mentions',re.findall(r'@\w+',s),'urls',re.findall(r'https?:\S+',s),'local/model',re.findall(r'/home|/tmp|/root|unak|Opus|Sonnet|Claude|Fable',s),'bare sha',re.findall(r'\b[0-9a-f]{7,40}\b',t2),'details',s.count('<details>'),s.count('</details>'),'fences',s.count('```'))
c=None
for l in t2.split('\n'):
    if l.count('`')%2: print('ODD',l[:100])
    if l.startswith('|'):
        n=l.replace('\\|','').count('|')
        if c and n!=c: print('COL',n,c,l[:100])
        c=n
    else: c=None
print('chars',len(s),'bytes',len(s.encode()),'without tables in details',len(re.sub(r'<details>.*?</details>','',s,flags=re.S)))
