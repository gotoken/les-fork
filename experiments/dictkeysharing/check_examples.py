"""Compares the observable behaviour of the example programs across key modes.

usage: python3 -I check_examples.py BASELINE_LES EXPERIMENT_LES

BASELINE_LES is built from the commit the experiment starts from, EXPERIMENT_LES
with -tags dkexp. ptr_order.les is left out: its output differs between runs of
the baseline itself.
"""
import os, re, subprocess, sys

base, exp = sys.argv[1], sys.argv[2]
here = os.path.dirname(os.path.abspath(__file__))
les = os.path.join(here, 'les')
ARGS = {'memo_expr.les': ['fib', '12', 'tree'], 'lcs.les': ['12', 'tree'],
        'search.les': ['5', '3', '4', 'dict'], 'tuples.les': ['dict', '3000'],
        'unshared.les': ['8'], 'lazy_expr.les': ['fib', '12'], 'build_cost.les': ['20', 'id']}
MODES = ['string', 'flat', 'node', 'cached']
HASHES = ['', 'const', 'low', 'deep', 'alt']


def run(binary, name, env):
    p = subprocess.run([binary, name, *ARGS.get(name, [])], cwd=les, input='1\n2\n3\n4\n5\n6\n',
                       capture_output=True, text=True, timeout=60, env={**os.environ, **env})
    drop = lambda s: ''.join(l for l in s.splitlines(True)
                             if not l.startswith(('us ', 'Type Warning')))
    return p.returncode, drop(p.stdout), drop(p.stderr)


names = sorted(n for n in os.listdir(les) if n.endswith('.les') and n != 'ptr_order.les')
runs = bad = 0
hash_dependent = set()
for name in names:
    baseline = run(base, name, {})
    for limit in ['256', '0']:
        for h in HASHES:
            want = run(exp, name, {'LES_DICT_HASH': h, 'LES_DICT_L': limit})
            if h == '' and want != baseline:
                bad += 1
                print('DIFF from baseline:', name, 'string L=' + limit)
            if want != baseline:
                hash_dependent.add((name, h))
            for mode in MODES[1:]:
                runs += 1
                got = run(exp, name, {'LES_DICT_HASH': h, 'LES_DICT_L': limit, 'LES_DICT_KEY': mode})
                if got != want:
                    bad += 1
                    print('DIFF:', name, mode, 'hash=' + (h or 'current'), 'L=' + limit)
print('programs=%d comparisons=%d differences=%d' % (len(names), runs, bad))
print('differs from the current hash:', sorted(hash_dependent))
sys.exit(1 if bad else 0)
