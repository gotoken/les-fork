# Deep dictionary key experiments

Benchmark and property-based test harness used to compare dictionary keys
before and after the fix for deep keys. It is not part of the fix. The code on
this branch is that of the first fix, 910fa68. The version proposed for merging,
called `final` below (6f02da14915086b58446b233081255461fea8a1f), is on a separate branch.

- `RESULTS.md`: environment, commands and results (in Japanese). In its
  commands, `before` is a copy of the base commit, `after` a copy of the fixed
  tree and `harness` is `testdata/harness`.
- `testdata/harness`: test files in package `eval`. Copy them into `pkg/eval`
  of the tree under test. They live under `testdata` so that `go vet ./...`
  and `go test ./...` skip them here.

Raw output and the 20,000-line key digests are not included.

## One-pass encoding

`RESULTS-onepass.md` (in Japanese) compares the base commit 9b3e68a (`base`),
the first fix 910fa68 (`prev`) and `final` (6f02da14915086b58446b233081255461fea8a1f), which writes a key in one
traversal. The files are in `testdata/onepass`.
The commands below start in this directory and use throwaway copies of the
three trees in `$W/base`, `$W/prev` and `$W/final`.

- Comparison with both references (random values): copy `zz_diff_test.go` and
  `zz_refs_test.go` to `$W/final/pkg/eval`, then in `$W/final` run
  `DIFF_N=30000 DIFF_GENERIC_N=20000 go test -run TestDiff -v ./pkg/eval`.
- Sensitivity of the comparison: `python3 -I testdata/onepass/sens.py $W/final`.
- Mutation check of the committed tests:
  `python3 -I testdata/onepass/mutate.py $W/final $W/mutlog`. Of its 53
  mutations, 52 make the tests fail. The remaining one leaves the omitted
  text out of the size passed to `out.Grow`. It is equivalent: it changes only
  the reserved capacity, not the key.
- Benchmarks: copy `zz_bench_test.go` and `zz_extreme_test.go` into each tree,
  and add `pkg/eval/zz_only_test.go` declaring the tree's name (`base`, `prev`
  or `final`):

  ```go
  package eval

  var variants = []struct {
  	name string
  	f    func(Value) (DictKey, error)
  }{{"final", func(v Value) (DictKey, error) { return MakeDictKey(v), nil }}}
  ```

  Build `go test -c -o $W/<name>.test ./pkg/eval` in each tree. In `$W`, run
  `sh bench3.sh '<pattern>' 60ms 5 out.txt`, then `python3 -I sum.py out.txt`.
- One large input per process (in `$W`): `sh extreme.sh <name> <kind> <n> <leaf bytes>`
  with kind `chain`, `shared`, `generic` or `struct`. The script limits virtual
  memory to 4 GB.
- The property tests of `testdata/harness` (seed 20261223):
  `EXP_HASH_OUT=$W/p5.txt go test -run '^TestExp(P|Minimal)' -v ./pkg/eval`.
