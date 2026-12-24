"""Measurements that run_controls.py does not cover.

usage: python3 -I extras.py hashmemo LES_EXP LES_TABLE OUT.jsonl [--lock FILE]
       python3 -I extras.py lazy     LES_EXP OUT.jsonl [--lock FILE]
       python3 -I extras.py memory   LES_BASE_MEMSTATS LES_STATS LES_BASE LES_EXP OUT.jsonl [--lock FILE]
       python3 -I extras.py repro    LES_BASE LES_EXP

LES_TABLE is LES_EXP built with fixed-hash-table.patch applied. See
baseline/README.md for LES_BASE_MEMSTATS. "memory" records the heap statistics
(3 rounds) and the times of 1,000,000 cells with a 60 s limit (3 rounds).
"repro" runs the known defects in les/repro 40 times in each mode.
"""
import collections, fcntl, json, os, subprocess, sys

HERE = os.path.dirname(os.path.abspath(__file__))


def controls():
    ns = {'__file__': os.path.join(HERE, 'run_controls.py')}
    src = open(ns['__file__']).read().replace('\nmain()\n', '\n')
    exec(compile(src, ns['__file__'], 'exec'), ns)
    return ns


def measure(ns, output, lock, args, variants, nosig, rounds, extra=None):
    """variants is a list of (label, binary, key mode); they alternate."""
    if lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
    dead = set()
    for i in range(rounds):
        k = i % len(variants)
        for label, binary, mode in variants[k:] + variants[:k]:
            if label in dead:
                continue
            r = ns['run_one'](binary, args, mode, nosig)
            r.update(mode=label, round=i, **(extra or {}))
            print(json.dumps(r), file=output, flush=True)
            if r['status'] != 'ok':
                dead.add(label)
    if lock:
        fcntl.flock(lock, fcntl.LOCK_UN)


def hashmemo(ns, exp, table, output, lock):
    ns['TIMEOUT'] = 60  # node keys on the longest chain take about half a minute
    variants = [('flat', exp, 'flat'), ('node', exp, 'node'), ('node-table', table, 'node'),
                ('cached', exp, 'cached'), ('cached-table', table, 'cached')]
    for shape, n, rounds in (('double', 18, 7), ('double', 100, 7), ('fib', 26, 7),
                             ('horner', 200, 7), ('horner', 600, 3), ('horner', 1500, 3)):
        live = variants if n != 100 else variants[1:]
        measure(ns, output, lock, ['memo_expr.les', shape, str(n), 'tree'], live, '1', rounds)
    for n, rounds in ((60, 7), (100, 3)):
        measure(ns, output, lock, ['lcs.les', str(n), 'tree'], variants, '1', rounds)


def lazy(ns, exp, output, lock):
    for shape, n in (('double', 18), ('fib', 20), ('fib', 26), ('horner', 200),
                     ('horner', 600), ('horner', 1500), ('small', 2000)):
        dead_none = (shape, n) in (('double', 18), ('fib', 26))
        for args, label, mode in (
                (['lazy_expr.les', shape, str(n)], 'lazy', 'string'),
                (['memo_expr.les', shape, str(n), 'none'], 'none', 'string'),
                (['memo_expr.les', shape, str(n), 'id'], 'id', 'string'),
                (['memo_expr.les', shape, str(n), 'tree'], 'tree-cached', 'cached')):
            if not (label == 'none' and dead_none):
                measure(ns, output, lock, args, [(label, exp, mode)], '1', 7 if n != 1500 else 3)
    for n in ('600', '1500'):
        for mode in ('id', 'noid'):
            measure(ns, output, lock, ['build_cost.les', n, mode], [(mode, exp, 'string')], '1', 7)


def memory(ns, basemem, stats, base, exp, output, lock):
    for kind in ('tuple', 'struct', 'dict'):
        for n in ('3000', '100000', '1000000'):
            measure(ns, output, lock, ['tuples.les', kind, n],
                    [('base', basemem, 'string'), ('string', stats, 'string'), ('cached', stats, 'cached')],
                    '1', 3, {'kind': 'heap'})
    ns['TIMEOUT'] = 60
    for kind in ('tuple', 'struct', 'dict'):
        measure(ns, output, lock, ['tuples.les', kind, '1000000'],
                [('base', base, 'string'), ('string', exp, 'string'), ('cached', exp, 'cached')],
                '1', 3, {'kind': 'time'})


def repro(base, exp):
    d = os.path.join(HERE, 'les', 'repro')
    for name in sorted(os.listdir(d)):
        for mode in ('base', 'string', 'flat', 'node', 'cached'):
            seen = collections.Counter()
            for _ in range(40):
                p = subprocess.run([base if mode == 'base' else exp, name], cwd=d, capture_output=True,
                                   text=True, timeout=60,
                                   env=dict(os.environ, LES_DICT_KEY='string' if mode == 'base' else mode))
                text = p.stdout + p.stderr
                seen[' / '.join(l for l in text.splitlines() if not l.startswith('Type Warning'))] += 1
            print(name, mode, dict(seen))


def main():
    argv = sys.argv[1:]
    lock = None
    if '--lock' in argv:
        i = argv.index('--lock')
        lock = open(argv[i + 1], 'a')
        del argv[i:i + 2]
    command, *rest = argv
    if command == 'repro':
        return repro(*map(os.path.abspath, rest))
    ns = controls()
    *binaries, path = rest
    with open(path, 'a') as output:
        {'hashmemo': hashmemo, 'lazy': lazy, 'memory': memory}[command](ns, *binaries, output, lock)


main()
