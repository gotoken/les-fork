"""Measurements that run_controls.py does not cover.

usage: python3 -I extras.py shallow  OUT.txt ROUNDS NAME=TESTBINARY[:MODE]... [--lock FILE]
       python3 -I extras.py memory   OUT.jsonl NAME=LES[:MODE]... [--lock FILE]
       python3 -I extras.py hashmemo OUT.jsonl NAME=LES[:MODE]... [--lock FILE]
       python3 -I extras.py idcost   OUT.jsonl LES_EXP [--lock FILE]
       python3 -I extras.py repro    LES_BASE LES_EXP

"shallow" alternates the Go benchmarks of several test binaries. "memory" runs
tuples.les with binaries that print heap statistics (see baseline/README.md), 3
rounds each. "hashmemo" times the programs that hash the most with several
builds. "idcost" times building the input with and without IDs. "repro" runs the
known defects in les/repro 40 times in each mode.
"""
import collections, fcntl, json, os, subprocess, sys

HERE = os.path.dirname(os.path.abspath(__file__))


def controls():
    ns = {'__file__': os.path.join(HERE, 'run_controls.py')}
    src = open(ns['__file__']).read().replace('\nmain()\n', '\n')
    exec(compile(src, ns['__file__'], 'exec'), ns)
    return ns


class Lock:
    def __init__(self, path):
        self.file = open(path, 'a') if path else None

    def __enter__(self):
        if self.file:
            fcntl.flock(self.file, fcntl.LOCK_EX)

    def __exit__(self, *_):
        if self.file:
            fcntl.flock(self.file, fcntl.LOCK_UN)


def variants(specs):
    """NAME=PATH[:MODE] to (name, path, mode)."""
    for spec in specs:
        name, _, rest = spec.partition('=')
        path, _, mode = rest.partition(':')
        yield name, os.path.abspath(path), mode or 'final'


def measure(ns, output, lock, args, builds, nosig, rounds, extra=None):
    """The builds alternate; one that fails is not run again."""
    dead = set()
    with lock:
        for i in range(rounds):
            k = i % len(builds)
            for name, binary, mode in builds[k:] + builds[:k]:
                if name in dead:
                    continue
                r = ns['run_one'](binary, args, mode, nosig)
                r.update(mode=name, round=i, **(extra or {}))
                print(json.dumps(r), file=output, flush=True)
                if r['status'] != 'ok':
                    dead.add(name)


def shallow(lock, path, rounds, *specs):
    builds = list(variants(specs))
    with open(path, 'a') as output:
        for i in range(int(rounds)):
            k = i % len(builds)
            for name, binary, mode in builds[k:] + builds[:k]:
                with lock:
                    p = subprocess.run([binary, '-test.run=^$', '-test.bench=DictSharing', '-test.benchtime=0.2s',
                                        '-test.benchmem'], capture_output=True, text=True, check=True, timeout=300,
                                       env=dict(os.environ, LES_DICT_KEY=mode))
                output.write(f'MODE {name}\n{p.stdout}')
                output.flush()


def memory(lock, path, *specs):
    ns = controls()
    builds = list(variants(specs))
    with open(path, 'a') as output:
        for kind in ('tuple', 'struct', 'dict'):
            for n, limit in (('100000', 15), ('1000000', 60)):
                ns['TIMEOUT'] = limit
                measure(ns, output, lock, ['tuples.les', kind, n], builds, '1', 3)


def hashmemo(lock, path, *specs):
    ns = controls()
    ns['TIMEOUT'] = 60
    builds = list(variants(specs))
    with open(path, 'a') as output:
        for shape, n, rounds in (('double', 18, 7), ('double', 100, 7), ('fib', 26, 7),
                                 ('horner', 600, 3), ('horner', 1500, 3)):
            measure(ns, output, lock, ['memo_expr.les', shape, str(n), 'tree'], builds, '1', rounds)
        measure(ns, output, lock, ['lcs.les', '100', 'tree'], builds, '1', 3)


def idcost(lock, path, exp):
    ns = controls()
    with open(path, 'a') as output:
        for n in ('600', '1500'):
            for i in range(7):
                for mode in ('id', 'noid') if i % 2 == 0 else ('noid', 'id'):
                    with lock:
                        r = ns['run_one'](os.path.abspath(exp), ['build_cost.les', n, mode], 'final', '1')
                    r.update(mode=mode, round=i)
                    print(json.dumps(r), file=output, flush=True)


def repro(lock, base, exp):
    base, exp = os.path.abspath(base), os.path.abspath(exp)
    d = os.path.join(HERE, 'les', 'repro')
    for name in sorted(os.listdir(d)):
        for mode in ('base', 'final', 'node', 'cached'):
            seen = collections.Counter()
            for _ in range(40):
                p = subprocess.run([base if mode == 'base' else exp, name], cwd=d, capture_output=True,
                                   text=True, timeout=60,
                                   env=dict(os.environ, LES_DICT_KEY='final' if mode == 'base' else mode))
                text = p.stdout + p.stderr
                seen[' / '.join(l for l in text.splitlines() if not l.startswith('Type Warning'))] += 1
            print(name, mode, dict(seen))


def main():
    argv = sys.argv[1:]
    path = None
    if '--lock' in argv:
        i = argv.index('--lock')
        path = argv[i + 1]
        del argv[i:i + 2]
    command, *rest = argv
    {'shallow': shallow, 'memory': memory, 'hashmemo': hashmemo, 'idcost': idcost,
     'repro': repro}[command](Lock(path), *rest)


main()
