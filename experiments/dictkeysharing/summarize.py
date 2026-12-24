"""Turns the raw logs of run_controls.py into markdown tables under out/.

usage: python3 -I summarize.py COUNTS.jsonl TIME.jsonl [BENCH.txt [MEM.jsonl]]
           [--judge JUDGE.jsonl] [--hashmemo HASHMEMO.jsonl] [--lazy LAZY.jsonl]
"""
import collections, json, os, re, statistics, sys

OUT = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'out')
MODES = ['string', 'flat', 'node', 'cached']


def load(path):
    rows = collections.defaultdict(list)
    for line in open(path):
        r = json.loads(line)
        rows[tuple(r['args']), r['nosig'], r['mode']].append(r)
    return rows


def med(xs, scale=1, digits=None):
    def f(x):
        x /= scale
        if digits is not None:
            return f'{x:.{digits}f}'
        return f'{x:.0f}' if x >= 100 else f'{x:.1f}' if x >= 10 else f'{x:.2f}'
    return f'{f(statistics.median(xs))} ({f(min(xs))}–{f(max(xs))})'


def status(r):
    if r['status'] == 'timeout':
        return '時間切れ'
    if r['status'] == 'memory':
        return 'メモリ不足'
    return 'ok' if r['status'] == 'ok' else '失敗'


def name(args):
    return ' '.join(args).replace('.les', '')


def table(out, head, rows):
    out.write('| ' + ' | '.join(head) + ' |\n|' + '---|' * len(head) + '\n')
    for r in rows:
        out.write('| ' + ' | '.join(str(c) for c in r) + ' |\n')


def times(counts, runs, judge):
    configs = list(dict.fromkeys((a, n) for a, n, _ in counts))
    for nosig, label in (('1', '型の走査を除く (LES_DICT_NOSIG=1)'), ('0', '型の走査を含む (既定)')):
        with open(os.path.join(OUT, f'times-nosig{nosig}.md'), 'w') as out:
            out.write(f'# 時間: {label}\n\nミリ秒。中央値 (最小–最大)。'
                      'memo_expr は first / again / rebuilt、unshared は insert / same / rebuilt / unshared。'
                      '空欄は対象外か、小さい規模で打ち切られたので実行していないもの。'
                      '時間切れは、計装なしの版でプログラム全体の壁時計が 15 秒を超えたもの。'
                      '「1回」は計装版が15秒を超え、計装なしで1回だけ完走したもの。\n\n')
            present = [m for m in ['base'] + MODES + ['node:64', 'node:1024', 'cached:64', 'cached:1024']]
            for group, modes in (('方式の比較', ['base'] + MODES), ('L を変えた版', present[5:])):
                rows = []
                for args, n in configs:
                    if n != nosig or not any((args, n, m) in counts for m in modes):
                        continue
                    if group == '方式の比較' and not any((args, n, m) in counts for m in MODES):
                        continue
                    row = [name(args)]
                    rounds = set()
                    for m in modes:
                        key = (args, n, m)
                        if key not in counts:
                            row.append('')
                            continue
                        ok = [r for r in runs.get(key, []) if r['status'] == 'ok' and 'us' in r]
                        once = ''
                        if not runs.get(key) and judge.get(key):
                            ok = [r for r in judge[key] if r['status'] == 'ok' and 'us' in r]
                            once = ' (1回)'
                        if not ok or any(r['status'] != 'ok' for r in runs.get(key, [])):
                            bad = next((r for r in runs.get(key, []) if r['status'] != 'ok'),
                                       judge.get(key, counts[key])[0])
                            row.append(status(bad))
                            continue
                        if not once:
                            rounds.add(len(ok))
                        keys = [k for k in ('first', 'again', 'rebuilt', 'run', 'insert', 'same', 'unshared')
                                if k in ok[0]['us']]
                        if 'insert' in keys:
                            keys = ['insert', 'same', 'rebuilt', 'unshared']
                        row.append(' / '.join(med([r['us'][k] for r in ok], 1000) for k in keys) + once)
                    row.append(','.join(map(str, sorted(rounds))))
                    rows.append(row)
                out.write(f'## {group}\n\n')
                table(out, ['プログラム'] + modes + ['回数'], rows)
                out.write('\n')


def counters(counts, runs):
    with open(os.path.join(OUT, 'counts.md'), 'w') as out:
        out.write('# 回数・キー長・メモリ\n\n計装版 (dkstats) で各1回。最大常駐メモリは時間計測の版の中央値 '
                  '(打ち切りと失敗は計装版の値で、途中までの値)。MB は 10^6 バイト。'
                  '「結果」は計装版での結果。保持量の集計が走るので、node・cached の鎖では時間と累積MBが大きくなる。\n')
        for nosig in ('1', '0'):
            rows = []
            for (args, n, m), rs in counts.items():
                if n != nosig or m == 'base' or args[0] == 'tuples.les':
                    continue
                r = rs[0]
                s = r.get('stats', {})
                timed = [x['maxrss_kb'] for x in runs.get((args, n, m), []) if x['status'] == 'ok']
                rss = statistics.median(timed) if timed else r['maxrss_kb']
                ms = lambda k: f'{int(s[k]) / 1e6:.2f}' if k in s else ''
                mb = lambda k: f'{int(s[k]) / 1e6:.0f}' if k in s else ''
                key = s.get('maxKey', '')
                if len(key) > 12:
                    key = f'{int(key):.2e}'
                rows.append([name(args), m, status(r), r.get('evals', ''), r.get('hits', ''), r.get('entries', ''),
                             s.get('keys', ''), ms('keyNs'), s.get('lookups', ''), ms('lookupNs'),
                             s.get('sets', ''), ms('setNs'), key, s.get('maxRetained', ''), s.get('visits', ''),
                             s.get('memoHits', ''), mb('totalAlloc'), mb('heapAfterGC'), f'{rss * 1024 / 1e6:.0f}'])
            out.write(f'\n## NOSIG={nosig}\n\n')
            table(out, ['プログラム', '方式', '結果', '評価', 'ヒット', '登録数', 'キー生成回', 'キー生成ms', '検索回',
                        '検索ms', '登録回', '登録ms', '最長キー(仮想B)', '最長キー(保持B)', '訪問', '記憶ヒット',
                        '累積MB', 'GC後MB', '最大RSS MB'], rows)


def bench(path):
    data = collections.defaultdict(lambda: collections.defaultdict(list))
    mode = None
    for line in open(path):
        if line.startswith('MODE '):
            mode = line.split()[1]
        m = re.match(r'BenchmarkDictSharing/(\S+?)(?:-\d+)?\s+\d+\s+([\d.]+) ns/op\s+(\d+) B/op\s+(\d+) allocs', line)
        if m:
            data[m[1]][mode].append((float(m[2]), int(m[3]), int(m[4])))
    with open(os.path.join(OUT, 'bench.md'), 'w') as out:
        out.write('# 浅いキーの Go ベンチマーク\n\nns/op は中央値 (最小–最大)、'
                  '括弧の後の % は base との中央値の差、「/」の後は同じバイナリの string との差。'
                  '方式を交互に実行。\n\n')
        rows, allocs = [], []
        for b, by in data.items():
            base = statistics.median(x[0] for x in by['base'])
            row, al = [b], [b]
            for m in ['base'] + MODES:
                ns = [x[0] for x in by[m]]
                delta = '' if m == 'base' else f' {100 * (statistics.median(ns) / base - 1):+.0f}%'
                if m not in ('base', 'string'):
                    s = statistics.median(x[0] for x in by['string'])
                    delta += f' / {100 * (statistics.median(ns) / s - 1):+.0f}%'
                row.append(med(ns) + delta)
                al.append(f'{by[m][0][1]} / {by[m][0][2]}')
            rows.append(row + [len(by['base'])])
            allocs.append(al)
        table(out, ['benchmark', 'base'] + MODES + ['回数'], rows)
        out.write('\n## B/op / allocs/op\n\n')
        table(out, ['benchmark', 'base'] + MODES, allocs)


def memory(path, runs):
    rows = load(path)
    with open(os.path.join(OUT, 'memory.md'), 'w') as out:
        out.write('# キーに使わない値のメモリ (tuples.les)\n\n'
                  'base は基点に計測だけを足した版。string と cached は値にポインタを1つ足した同じ構造体を使う。'
                  '型の走査は影響しないので NOSIG=1。GC後ヒープは3回の中央値、時間と RSS は時間計測の版。\n\n')
        out_rows = []
        for (args, n, m), all_rs in rows.items():
            rs = [r for r in all_rs if 'stats' in r]
            timed = [r for r in all_rs if 'stats' not in r]
            if not rs:
                continue
            heap = statistics.median(int(r['stats']['heapAfterGC']) for r in rs)
            alloc = statistics.median(int(r['stats']['totalAlloc']) for r in rs)
            base = [r for r in rows[args, n, 'base'] if 'stats' in r]
            bheap = statistics.median(int(r['stats']['heapAfterGC']) for r in base)
            balloc = statistics.median(int(r['stats']['totalAlloc']) for r in base)
            t = [r for r in runs.get((args, '1', m), []) + timed if r['status'] == 'ok']
            out_rows.append([args[1], args[2], m, f'{heap / 1e6:.1f} ({100 * (heap / bheap - 1):+.1f}%)',
                             f'{alloc / 1e6:.0f} ({100 * (alloc / balloc - 1):+.1f}%)',
                             med([r['maxrss_kb'] for r in t], 1e6 / 1024) if t else '',
                             med([r['us']['run'] for r in t], 1000) if t else '', len(t)])
        table(out, ['値', '個数', '版', 'GC後ヒープ MB', '累積割り当て MB', '最大RSS MB', '時間 ms', '回数'], out_rows)


def builds(runs):
    with open(os.path.join(OUT, 'build.md'), 'w') as out:
        out.write('# 値の構築時間 (memo_expr)\n\nミリ秒。build / rebuild の中央値 (最小–最大)。'
                  '辞書を使う前に、式のグラフを組み立てる時間。走査を除く版 (NOSIG=1)、string。\n\n')
        rows = {}
        for (args, n, m), rs in runs.items():
            if args[0] != 'memo_expr.les' or n != '1' or m != 'string':
                continue
            ok = [r for r in rs if r['status'] == 'ok' and 'us' in r]
            if ok:
                rows.setdefault(args[1:3], {})[args[3]] = ' / '.join(
                    med([r['us'][k] for r in ok], 1000) for k in ('build', 'rebuild'))
        modes = ['none', 'id', 'tree']
        table(out, ['プログラム'] + modes, [[' '.join(k)] + [v.get(m, '') for m in modes] for k, v in rows.items()])


def extra(path, file, title, note, value):
    rows, variants = {}, {}
    for line in open(path):
        r = json.loads(line)
        rows.setdefault(tuple(r['args'][:3]), {}).setdefault(r['mode'], []).append(r)
        variants[r['mode']] = True
    with open(os.path.join(OUT, file), 'w') as out:
        out.write(f'# {title}\n\n{note}\n\n')
        body = []
        for args, by in rows.items():
            row = [name(args)]
            for m in variants:
                rs = by.get(m, [])
                bad = next((r for r in rs if r['status'] != 'ok'), None)
                row.append('' if not rs else status(bad) if bad else value(rs))
            body.append(row + [','.join(map(str, sorted({len(v) for v in by.values()})))])
        table(out, ['プログラム'] + list(variants) + ['回数'], body)


def main():
    argv = sys.argv[1:]
    opts = {}
    for o in ('--judge', '--hashmemo', '--lazy'):
        if o in argv:
            i = argv.index(o)
            opts[o] = argv[i + 1]
            del argv[i:i + 2]
    os.makedirs(OUT, exist_ok=True)
    counts, runs = load(argv[0]), load(argv[1])
    times(counts, runs, load(opts['--judge']) if '--judge' in opts else {})
    counters(counts, runs)
    builds(runs)
    if len(argv) > 2:
        bench(argv[2])
    if len(argv) > 3:
        memory(argv[3], runs)
    if '--hashmemo' in opts:
        extra(opts['--hashmemo'], 'hashmemo.md', 'ハッシュ記憶の実装の違い',
              '部分木をキーにしたメモ化の初回 (lcs は全体)、ミリ秒、中央値 (最小–最大)。走査を除く。'
              '-table は節ごとのハッシュ記憶を固定長256の表にした版 (fixed-hash-table.patch)。'
              '単一 goroutine 用で、試作には採用していない。制限は1回60秒。',
              lambda rs: med([r['us'].get('first', r['us'].get('run')) for r in rs], 1000))
    if '--lazy' in opts:
        extra(opts['--lazy'], 'lazy.md', '遅延評価による再利用と明示的なメモ化',
              'ミリ秒、中央値 (最小–最大)。値は1回目の評価 / 2回目 / 作り直した式の評価。build_cost は全体。'
              'lazy は辞書を使わず、値を ! で先に評価しない版。走査を除く。',
              lambda rs: ' / '.join(med([r['us'][k] for r in rs], 1000)
                                    for k in ('first', 'again', 'rebuilt', 'run') if k in rs[0]['us']))


main()
