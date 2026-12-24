# usage: python3 -I programs.py <output dir>
# Writes Les programs whose key is wrapped in 1 or 150 tuples. NEST is replaced
# by zz_probe_test.go (KIND=file) with the number of nested key constructions.
import os,sys
out=sys.argv[1]
os.makedirs(out,exist_ok=True)

def wrap(expr,levels):
    return '('*levels+expr+', 0)'*levels

# An element is a 400-level expression that constructs the next key.
expr='(0 + '*400+'(g(f(n - 1)))'+')'*400
# An element is a 27-level shared tuple, so its text has 2^27 leaves.
for levels in (1,150):
    open(f'{out}/expr{levels}.les','w').write(f'''def g(b: Bool) -> Int:
    if b:
        1
    else:
        0
def f(n: Int) -> Bool:
    if n == 0:
        false
    else:
        d = {{}}
        d.Has({wrap(expr,levels)})
print f(NEST)
''')
    open(f'{out}/shared{levels}.les','w').write(f'''def s(n: Int, a):
    if n == 0:
        a
    else:
        s(n - 1, (a, a)!)!
d = {{}}
print d.Has({wrap('s(NEST, 0)',levels)})
''')
