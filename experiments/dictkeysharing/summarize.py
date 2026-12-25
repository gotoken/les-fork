"""Turns the raw logs into markdown tables under out/.

usage: python3 -I summarize.py DIR

DIR holds time.jsonl and counts.jsonl (run_controls.py), bench.txt, mem.jsonl,
hashmemo.jsonl and idcost.jsonl (extras.py).
"""
import collections, json, os, re, statistics, sys

OUT = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'out')
MODES = ['base', 'old', 'final', 'node', 'cached']


def load(path):
    rows = collections.defaultdict(list)
    for line in open(path):
        r = json.loads(line)
        rows[tuple(r['args']), r['nosig'], r['mode']].append(r)
    return rows


def fmt(x):
    return f'{x:.0f}' if x >= 100 else f'{x:.1f}' if x >= 10 else f'{x:.2f}'


def med(xs, scale=1):
    xs = [x / scale for x in xs]
    return f'{fmt(statistics.median(xs))} ({fmt(min(xs))}–{fmt(max(xs))})'


STATUS = {'timeout': '時間切れ', 'memory': 'メモリ不足'}


def cell(rs, keys=('first', 'again', 'rebuilt', 'run')):
    if not rs:
        return ''
    bad = next((r for r in rs if r['status'] != 'ok'), None)
    if bad:
        return STATUS.get(bad['status'], '失敗')
    if 'us' not in rs[0]:
        return med([r['wall'] for r in rs], 0.001)
    us = rs[0]['us']
    if 'insert' in us:
        keys = ('insert', 'same', 'rebuilt', 'unshared')
    return ' / '.join(med([r['us'][k] for r in rs], 1000) for k in keys if k in us)


def name(args):
    return ' '.join(args).replace('.les', '')


def write(file, title, note, head, rows):
    with open(os.path.join(OUT, file), 'w') as out:
        out.write(f'# {title}\n\n{note}\n\n')
        out.write('| ' + ' | '.join(head) + ' |\n|' + '---|' * len(head) + '\n')
        for r in rows:
            out.write('| ' + ' | '.join(str(c) for c in r) + ' |\n')


def times(runs):
    configs = list(dict.fromkeys((a, n) for a, n, _ in runs))
    for nosig, label, modes in (('1', '型の走査を除く (LES_DICT_NOSIG=1)', MODES[2:]),
                                ('0', '型の走査を含む (既定)', MODES)):
        rows = []
        for args, n in configs:
            if n != nosig:
                continue
            rounds = {len(runs[args, n, m]) for m in modes if (args, n, m) in runs}
            rows.append([name(args)] + [cell(runs.get((args, n, m), [])) for m in modes]
                        + [','.join(map(str, sorted(rounds)))])
        write(f'times-nosig{nosig}.md', f'時間: {label}',
              'ミリ秒。中央値 (最小–最大)。memo_expr と lazy_expr は 初回 / 同じ値で再実行 / 作り直した値、'
              'unshared は 登録 / 同じ値で検索 / 作り直した値 / 共有のない値、search はプログラム全体の壁時計。'
              '時間切れはプログラム全体で15秒超。空欄は対象外か、小さい規模で失敗したので実行していないもの。'
              'none と id と lazy_expr は final だけで測る。base と old に走査を除く版はない。',
              ['プログラム'] + modes + ['回数'], rows)


def builds(runs):
    rows = []
    for (args, n, m), rs in runs.items():
        if args[0] in ('memo_expr.les', 'lazy_expr.les') and n == '1' and m == 'final' \
                and all(r['status'] == 'ok' and 'build' in r.get('us', {}) for r in rs):
            rows.append([name(args)] + [med([r['us'][k] for r in rs], 1000) for k in ('build', 'rebuild')])
    write('build.md', '値の構築時間',
          '辞書を使う前に式のグラフを組み立てる時間 (final、走査を除く)。ミリ秒、中央値 (最小–最大)。',
          ['プログラム', 'build', 'rebuild'], rows)


def counts(runs, timed):
    rows = []
    for (args, n, m), rs in runs.items():
        if m in ('base', 'old'):
            continue  # without LES_BASE and LES_OLD these are repeats of final
        r = rs[0]
        s = r.get('stats', {})
        mb = lambda k: f'{int(s[k]) / 1e6:.0f}' if k in s else ''
        key = s.get('maxKey', '')
        if len(key) > 12:
            key = f'{int(key):.2e}'
        rows.append([name(args), n, m, STATUS.get(r['status'], r['status']), r.get('evals', ''), r.get('hits', ''),
                     r.get('entries', ''), s.get('keys', ''), key, s.get('maxRetained', ''), s.get('visits', ''),
                     s.get('memoHits', ''), mb('totalAlloc'), mb('heapAfterGC')]
                    + [f'{int(s[k]) / 1e6:.2f}' if k in s else '' for k in ('keyNs', 'setNs', 'lookupNs')])
        ok = [x['maxrss_kb'] for x in timed.get((args, n, m), []) if x['status'] == 'ok']
        rows[-1].append(f'{statistics.median(ok) * 1024 / 1e6:.0f}' if ok else '')
    write('counts.md', '回数・キー長・メモリ',
          '計装版 (dkstats) で各1回。MB は 10^6 バイト。計装版は保持量を集計するので、ここの結果欄は時間の判定に使わない。'
          'キー生成・登録・検索の時間も計装版の1回の値。'
          '最大RSS は時間計測の版の中央値 (計測側の Python の大きさが下限になる)。',
          ['プログラム', 'NOSIG', '方式', '結果', '評価', 'ヒット', '登録数', 'キー生成回', '最長キー(仮想B)',
           '最長キー(保持B)', '訪問', '記憶ヒット', '累積MB', 'GC後MB', 'キー生成ms', '登録ms', '検索ms', '最大RSS MB'], rows)


def bench(path):
    data = collections.defaultdict(lambda: collections.defaultdict(list))
    mode = None
    for line in open(path):
        if line.startswith('MODE '):
            mode = line.split()[1]
        m = re.match(r'BenchmarkDictSharing/(\S+?)(?:-\d+)?\s+\d+\s+([\d.]+) ns/op\s+(\d+) B/op\s+(\d+) allocs', line)
        if m:
            data[m[1]][mode].append((float(m[2]), int(m[3]), int(m[4])))
    rows, allocs = [], []
    for b, by in data.items():
        base = min(x[0] for x in by['base'])
        row = [b, fmt(base)]
        for m in by:
            if m != 'base':
                row.append(f'{100 * (min(x[0] for x in by[m]) / base - 1):+.0f}% / '
                           f'{100 * (statistics.median(a[0] / c[0] for a, c in zip(by[m], by["base"])) - 1):+.0f}%')
        rows.append(row + [len(by['base'])])
        # B/op is not the same in every process for some cases: take the most frequent.
        allocs.append([b] + ['%d / %d' % collections.Counter(x[1:] for x in by[m]).most_common(1)[0][0] for m in by])
        modes = list(by)
    write('bench.md', '浅いキーの Go ベンチマーク',
          'base は基点の ns/op(最小値)。各欄は「最小値どうしの比 / 同じ回の base との比の中央値」。'
          'exp-* は実行時に方式を選ぶ版、fix-* は方式をコンパイル時に固定した版。交互に実行。',
          ['benchmark', 'base ns'] + modes[1:] + ['回数'] if modes[0] == 'base' else
          ['benchmark', 'base ns'] + [m for m in modes if m != 'base'] + ['回数'], rows)
    with open(os.path.join(OUT, 'bench.md'), 'a') as out:
        out.write('\n## B/op / allocs/op (最頻値)\n\n| benchmark | ' + ' | '.join(modes) + ' |\n|'
                  + '---|' * (len(modes) + 1) + '\n')
        for r in allocs:
            out.write('| ' + ' | '.join(r) + ' |\n')


def memory(path):
    rows = load(path)
    out = []
    for (args, n, m), rs in rows.items():
        get = lambda rs, k: statistics.median(int(r['stats'][k]) for r in rs)
        base = rows[args, n, 'base']
        out.append([args[1], args[2], m] + [
            f'{get(rs, k) / 1e6:.1f} ({100 * (get(rs, k) / get(base, k) - 1):+.1f}%)'
            for k in ('heapAfterGC', 'totalAlloc')] + [med([r['us']['run'] for r in rs], 1000), len(rs)])
    write('memory.md', 'キーに使わない値のメモリ (tuples.les)',
          'base は基点、他は方式を固定した版。node の版は値に記憶欄がない。10万件は制限15秒、100万件は60秒。',
          ['値', '個数', '版', 'GC後ヒープ MB', '累積割り当て MB', '時間 ms', '回数'], out)


def hashmemo(path):
    rows, names = {}, {}
    for line in open(path):
        r = json.loads(line)
        rows.setdefault(tuple(r['args'][:3]), {}).setdefault(r['mode'], []).append(r)
        names[r['mode']] = True
    write('hashmemo.md', 'ハッシュ記憶の実装の違い',
          '部分木をキーにしたメモ化の初回 (lcs は全体)。ミリ秒、中央値 (最小–最大)。走査を除く。'
          '-copy は以前の実装 (1件増えるたびに列を全複写) に差し替えた版。制限は1回60秒。',
          ['プログラム'] + list(names),
          [[name(a)] + [cell(by.get(m, []), ('first', 'run')) for m in names] for a, by in rows.items()])


def idcost(path):
    d = collections.defaultdict(list)
    for line in open(path):
        r = json.loads(line)
        d[r['args'][1], r['mode']].append(r)
    write('idcost.md', 'ID の受け渡しの費用 (build_cost.les)',
          '鎖の構築を100回繰り返した全体。ミリ秒、中央値 (最小–最大)。',
          ['段数', 'ID あり', 'ID なし'], [[n, cell(d[n, 'id']), cell(d[n, 'noid'])] for n in ('600', '1500')])


def main():
    d = sys.argv[1]
    at = lambda f: os.path.join(d, f)
    os.makedirs(OUT, exist_ok=True)
    timed = load(at('time.jsonl'))
    times(timed)
    builds(timed)
    counts(load(at('counts.jsonl')), timed)
    bench(at('bench.txt'))
    memory(at('mem.jsonl'))
    hashmemo(at('hashmemo.jsonl'))
    idcost(at('idcost.jsonl'))


main()
