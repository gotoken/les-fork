"""usage: table.py CASES_DIR results.jsonl [id ...] -- markdown rows for the report"""
import json,sys,os,html
D,F,*ids=sys.argv[1:]
opts=[i for i in ids if i[:2]=='--']; ids=[i for i in ids if i[:2]!='--']
J={'block':'ブロック内','position':'冒頭でない','conflict':'名前の衝突','early':'import 前の参照','declared':'宣言名での参照','unknown':'未 import（従来の診断）','cycle':'循環','version':'検査した内容と違う（実行時）','missing':'ファイルがない（型検査なしでは `zz`）'}
import re
def cell(s): return '`'+s.strip().replace('|','\\|')+'`' if s.strip() else '出力なし'
def m(r,v):
    def one(x):
        if len(r['inputs'])>1 and x['code']:
            return cell(re.sub(r'<input (\d) error: .*? at col \d+>',r'(入力\1は失敗)',x['out'].split(' <loader')[0]))
        if x['code']==0 or 'exit with code 0' in x['out']: return cell(x['out'].split(' <loader')[0].split('<input')[0])
        out=x['out'].split('<input')[0]
        return '実行時エラー'+(f'（先に {cell(out)}）' if out.strip() else '')
    api=one(r[v+'-api'])
    if v not in r: return api
    cli='型エラー' if r[v+'-t']['code'] else one(r[v])
    return cli if cli==api or r['id'].startswith('exit') else f'{cli}<br>型検査なし: {api}'
def p(s): return '診断: '+J[s[1:]] if s[0]=='!' else cell(s.replace('<input 1 error>','(入力1は失敗)'))
R={json.loads(l)['id']:json.loads(l) for l in open(F)}
for i in ids or R:
    r=R[i]; src=[]
    fs=['m.les'] if '--module' in opts else (['u.les' if i=='iface-embed-qualified' else 'm.les'] if '--both' in opts else [])+r['inputs']
    for f in fs:
        t=open(os.path.join(D,i,f)).read()
        t=t.lstrip('\n') if len(t)-len(t.lstrip('\n'))<2 else '(空行6)\n'+t.lstrip('\n')
        src.append('<br>'.join('<code>'+html.escape(x).replace('|','&#124;').replace('    ','&nbsp;&nbsp;').replace('*','&#42;')+'</code>' for x in t.rstrip('\n').split('\n')))
    s=('<br>— main.les —<br>' if '--both' in opts else '<br>— 次の入力 —<br>').join(src)
    print(f"| {s} | {m(r,'base')} | {m(r,'trial')} | {p(r['a'])} | {'同じ' if r['a']==r['b'] else p(r['b'])} |")
