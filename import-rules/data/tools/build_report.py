"""usage: build_report.py ROOT -- fill the example tables of report.src.md and write ROOT/report.md"""
import sys,re,subprocess,json
r=sys.argv[1]; s=open(r+'/data/tools/report.src.md').read(); used=[]
allids=[json.loads(l)['id'] for l in open(r+'/data/out/results.jsonl')]
def t(m):
    k=m[1]; kind=''
    if k[:2] in('F:','H:'): kind,k=k[0],k[2:]
    ids=k.split(); used.extend(ids)
    rows=subprocess.run([sys.executable,'-I',r+'/data/tools/table.py',r+'/data/cases',r+'/data/out/results.jsonl']+([ '--module'] if kind=='H' else [])+(['--both'] if kind=='F' else [])+ids,capture_output=True,text=True,check=True).stdout
    return '| 入力 | 現行（実測） | 試作（実測） | f2-a（予測） | f2-b（予測） |\n| --- | --- | --- | --- | --- |\n'+rows.rstrip('\n')
s=re.sub(r'\{\{((?:[FH]:)?[a-z][^}]*)\}\}',t,s); s=s.replace('{{N}}',str(len(allids)))
print('not shown:',set(allids)-set(used), 'dup:',len(used)-len(set(used)),'chars',len(s)); open(r+'/report.md','w').write(s)
