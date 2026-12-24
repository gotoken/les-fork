"""Runs the control programs under limits and checks every answer against an
independently computed one.

usage: python3 -I run_controls.py judge  LES_EXP   OUT.jsonl [--lock FILE] --from COUNTS.jsonl
       python3 -I run_controls.py counts LES_STATS OUT.jsonl [--lock FILE]
       python3 -I run_controls.py time   LES_EXP   OUT.jsonl [--lock FILE] [--from COUNTS.jsonl]

LES_STATS is built with -tags 'dkexp dkstats' and records evaluation counts and
key counters once per combination. LES_EXP is built with -tags dkexp only and
gives the times: modes alternate, 7 rounds (3 when a run takes over 3 s).
"judge" runs, once and with the uninstrumented LES_EXP, every combination that
has no successful run in COUNTS.jsonl, to tell which of them are really out of
time (15 s) or out of memory.

Each run is limited to 15 s of wall time for the whole program and 4 GB of
virtual memory. After a mode has been cut
off, larger sizes of the same program are not run with it. With --lock, an
exclusive flock is held around each combination so other benchmarks on the same
machine do not overlap.
"""
import fcntl, json, os, re, shutil, signal, subprocess, sys, tempfile, threading, time

HERE = os.path.dirname(os.path.abspath(__file__))
M = 10**9 + 7
TIMEOUT, MEMORY = 15, 4 * 10**9


def expr(shape, n):
    if shape == 'double':
        return pow(2, n, M)
    if shape == 'fib':
        a = b = 1
        for _ in range(n):
            a, b = b, (a + b) % M
        return b
    if shape == 'horner':
        v = 1
        for i in range(n, 0, -1):
            v = (v * 3 + i) % M
        return v
    return sum((k * k + k) ** 2 for k in [(i % 8) + 1 for i in range(n)]) % M


def lcs(n):
    f = lambda m: [(i * m + i // 3) % 4 for i in range(n)][::-1]
    a, b = f(7), f(5)
    p = [0] * (n + 1)
    for x in a:
        q = [0]
        for j, y in enumerate(b):
            q.append(p[j] + 1 if x == y else max(p[j + 1], q[j]))
        p = q
    return p[n]


def jug(ca, cb, g):
    s = {(0, 0)}
    f = [(0, 0)]
    d = 0
    while f:
        if any(a == g for a, _ in f):
            return d, len(s)
        nx = []
        for a, b in f:
            p = min(a, cb - b)
            q = min(b, ca - a)
            for t in ((ca, b), (a, cb), (0, b), (a, 0), (a - p, b + p), (a + q, b - q)):
                if t not in s:
                    s.add(t)
                    nx.append(t)
        f = nx
        d += 1
    return -1, len(s)


def correct(args, out):
    name = args[0]
    if name in ('memo_expr.les', 'lazy_expr.les'):
        w = expr(args[1], int(args[2]))
        return out.startswith(f'values {w} {w} {w}\n')
    if name == 'lcs.les':
        return out.startswith(f'lcs {lcs(int(args[1]))} ')
    if name == 'search.les':
        return out.startswith('steps %d visited %d\n' % jug(*map(int, args[1:4])))
    if name == 'tuples.les':
        return out.startswith(f'cells {args[2]}\n')
    if name == 'build_cost.les':
        return out.startswith('built +\n')
    return out.startswith('true true true false\n')


def configurations():
    """(args, modes) in order of growing size within each family."""
    all_modes = ['string', 'flat', 'node', 'cached']
    out = []
    for shape, sizes in (('double', (4, 10, 14, 18, 22)), ('fib', (10, 20, 26, 30)),
                         ('horner', (50, 200, 600, 1500)), ('small', (500, 2000))):
        for n in sizes:
            for key in ('none', 'tree', 'id'):
                if key == 'none' and n > 2000:
                    continue
                out.append((['memo_expr.les', shape, str(n), key],
                            ['string'] if key == 'none' else all_modes))
    for n in (40, 100):
        out.append((['memo_expr.les', 'double', str(n), 'tree'], ['node', 'cached']))
    for n in (8, 20, 60, 100):
        for key in ('none', 'tree', 'id'):
            out.append((['lcs.les', str(n), key], ['string'] if key == 'none' else all_modes))
    for jugs in (('5', '3', '4'), ('31', '17', '20'), ('101', '57', '50')):
        for key in ('dict', 'tuple', 'string'):
            out.append((['search.les', *jugs, key], all_modes))
    for n in (8, 12, 16, 18):
        out.append((['unshared.les', str(n)], all_modes))
    for args in (['memo_expr.les', 'double', '10', 'tree'], ['memo_expr.les', 'double', '14', 'tree'],
                 ['memo_expr.les', 'double', '18', 'tree'], ['memo_expr.les', 'fib', '20', 'tree'],
                 ['memo_expr.les', 'horner', '200', 'tree'], ['memo_expr.les', 'horner', '600', 'tree'],
                 ['memo_expr.les', 'small', '2000', 'tree'], ['lcs.les', '60', 'tree'],
                 ['search.les', '101', '57', '50', 'dict']):
        out.append((args, ['node:64', 'node:1024', 'cached:64', 'cached:1024']))
    for kind in ('tuple', 'struct', 'dict'):
        for n in (3000, 100000, 1000000):
            out.append((['tuples.les', kind, str(n)], ['base', 'string', 'cached']))
    return out


def family(args):
    return tuple(a for i, a in enumerate(args) if not (a.isdigit() and i <= 2 and args[0] != 'search.les'))


def run_one(binary, args, mode, nosig):
    key, _, limit = mode.partition(':')
    env = dict(os.environ, LES_DICT_NOSIG=nosig, LES_DICT_KEY=key, LES_DICT_L=limit or '256')
    cmd = [shutil.which('prlimit'), f'--as={MEMORY}', binary, os.path.join(HERE, 'les', args[0]), *args[1:]]
    with tempfile.TemporaryFile('w+') as out, tempfile.TemporaryFile('w+') as err:
        start = time.time()
        p = subprocess.Popen(cmd, stdin=subprocess.DEVNULL, stdout=out, stderr=err, env=env)
        killed = []
        timer = threading.Timer(TIMEOUT, lambda: (killed.append(1), os.kill(p.pid, signal.SIGKILL)))
        timer.start()
        _, status, usage = os.wait4(p.pid, 0)
        timer.cancel()
        p.returncode = os.waitstatus_to_exitcode(status)
        wall = time.time() - start
        out.seek(0)
        err.seek(0)
        stdout, stderr = out.read(), err.read(20000)
    r = {'args': args, 'mode': mode, 'nosig': nosig, 'wall': wall, 'maxrss_kb': usage.ru_maxrss}
    if killed:
        r['status'] = 'timeout'
    elif 'out of memory' in stderr or 'cannot allocate memory' in stderr:
        r['status'] = 'memory'
    elif p.returncode != 0:
        lines = [l for l in stderr.splitlines() if not l.startswith('Type Warning')]
        first = next((l for l in lines if 'fatal' in l or 'Error' in l or 'panic' in l), lines[0] if lines else '')
        r['status'] = 'failed rc=%d: %s' % (p.returncode, first[:120])
    elif not correct(args, stdout):
        r['status'] = 'WRONG: ' + stdout[:120]
    else:
        r['status'] = 'ok'
    for line in stdout.splitlines():
        if line.startswith('us '):
            r['us'] = {k: int(v) for k, v in re.findall(r'(\w+)=(\d+)', line)}
        elif line.startswith(('first', 'lcs')):
            m = re.search(r'evals=(\d+) hits=(\d+) entries=(\d+)', line)
            r['evals'], r['hits'], r['entries'] = map(int, m.groups())
    m = re.search(r'DKSTATS (.*)', stderr)
    if m:
        r['stats'] = dict(x.split('=') for x in m[1].split())
    return r


def main():
    argv = sys.argv[1:]
    opts = {}
    for name in ('--lock', '--from'):
        if name in argv:
            i = argv.index(name)
            opts[name] = argv[i + 1]
            del argv[i:i + 2]
    phase, binary, path = argv
    base = os.environ.get('LES_BASE')  # baseline build, for the 'base' mode
    lock = open(opts['--lock'], 'a') if '--lock' in opts else None
    known = {}
    if '--from' in opts:
        for l in open(opts['--from']):
            r = json.loads(l)
            known[tuple(r['args']), r['mode'], r['nosig']] = r
    cut = set()
    with open(path, 'a') as output:
        for args, modes in configurations():
            for nosig in ('0', '1'):
                live = [m for m in modes if (family(args), m, nosig) not in cut]
                if phase == 'time':
                    live = [m for m in live if known.get((tuple(args), m, nosig), {}).get('status') == 'ok']
                    slowest = max((known[tuple(args), m, nosig]['wall'] for m in live), default=0)
                    rounds = 3 if slowest > 3 else 7
                elif phase == 'judge':
                    live = [m for m in live if known.get((tuple(args), m, nosig), {}).get('status') != 'ok']
                    rounds = 1
                else:
                    rounds = 1
                if not live:
                    continue
                if lock:
                    fcntl.flock(lock, fcntl.LOCK_EX)
                for i in range(rounds):
                    for mode in live[i % len(live):] + live[:i % len(live)]:
                        if (family(args), mode, nosig) in cut:
                            continue
                        exe = base if mode == 'base' else binary
                        r = run_one(exe, args, 'string' if mode == 'base' else mode, nosig)
                        r['mode'], r['round'] = mode, i
                        print(json.dumps(r), file=output, flush=True)
                        if r['status'] != 'ok':
                            cut.add((family(args), mode, nosig))
                if lock:
                    fcntl.flock(lock, fcntl.LOCK_UN)
                    time.sleep(0.2)


main()
