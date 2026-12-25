"""Writes a copy of the source tree with one key mode fixed at compile time, to
separate the cost of the run-time switch from the cost of a representation.

usage: python3 -I fixed_build.py SRC OUT final|node|cached

SRC is the experiment tree. The switches become constants, and unless the mode
is cached, tuples, dicts and structs lose the field that memoizes a node. Build
OUT without tags. Of the tests only the benchmarks are kept.
"""
import os, re, shutil, sys

src, out, mode = sys.argv[1:]
os.makedirs(out)
for f in ('go.mod', 'go.sum'):
    shutil.copy(os.path.join(src, f), out)
for d in ('cmd', 'pkg'):
    shutil.copytree(os.path.join(src, d), os.path.join(out, d),
                    ignore=lambda _, names: [n for n in names if n.endswith('_test.go')
                                             and n != 'dict_sharing_bench_test.go'])
ev = os.path.join(out, 'pkg', 'eval')


def rewrite(name, old, new, count=1):
    path = os.path.join(ev, name)
    text, n = re.subn(old, new, open(path).read(), flags=re.S)
    assert n == count, (name, old, n)
    open(path, 'w').write(text)


constant = {'final': 'dictKeyFinal', 'node': 'dictKeyNodes', 'cached': 'dictKeyCached'}[mode]
rewrite('dict_key_mode.go', r'var \(\n\tdictKeyMode .*?\n\)\n\n// dictKey is',
        '''const (
	dictKeyMode       = %s
	dictKeyShortLimit = 256
	dictHashMode      = ""
	dictNoSig         = false

	dictKeyShareCyclic       = false
	dictKeyShareGeneric      = false
	dictKeyShareInitializing = false
	dictKeyCompareByValue    = false
)

// dictKey is''' % constant)
open(os.path.join(ev, 'dict_key_exp.go'), 'w').write('package eval\n')
if mode != 'cached':
    rewrite('value.go', r'\n\tkeyNode +keyMemoSlot // [^\n]*', '', 3)
    rewrite('dict_key_node.go', r'func keyMemo\(v Value\) \*keyMemoSlot \{.*?\n\}\n',
            'func keyMemo(Value) *keyMemoSlot { return nil }\n')
