# Deep dictionary key experiments

Benchmark and property-based test harness used to compare dictionary keys
before and after the fix for deep keys. It is not part of the fix. The code on
this branch is that of the first fix, 910fa68. The version proposed for merging
(714e32e2961212056a52631742b49ed085104aa5) is on a separate branch; see "Nested key construction" below.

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

## Nested key construction

`final` above (6f02da14915086b58446b233081255461fea8a1f) traverses containers
recursively, so forcing an element that builds another key can overflow the Go
stack. `RESULTS-reentry.md` (in Japanese) compares the base commit (`base`),
that version (`old`) and `new`, which keeps the containers in a slice. The
earlier sections were measured with a previous candidate,
8f0f1373595f015fc38ab5b7157c9bbb801c4808. The last section covers the version
now proposed for merging (714e32e2961212056a52631742b49ed085104aa5): it reads each slice as a `range` loop
would, even if Go code replaces the slice while an element is forced. There,
`iter` is the previous candidate and `fix` the proposed version. The files are
in `testdata/reentry`.
In the commands below, which start in this directory, `$W` holds one throwaway
copy of each tree, `$W/base`, `$W/old` and `$W/new`, and `$W/bin` and `$W/prog`
hold the binaries and programs.

- Binaries: for each `<t>`, copy `testdata/reentry/zz_probe_test.go` and
  `testdata/onepass/zz_bench_test.go` to `$W/<t>/pkg/eval`, add
  `zz_only_test.go` as above with the name `<t>`, and in `$W/<t>` run
  `go test -c -o ../bin/<t>.test ./pkg/eval`.
- The `les` command with the Go stack limited to 8 MiB by
  `debug.SetMaxStack` at startup:
  `sh testdata/reentry/maxstack.sh $W/<t> $W/bin/les-<t>`.
- The two inputs that build keys inside keys:
  `sh testdata/reentry/review.sh $W/bin base old new`.
- One input per process (in `$W/bin`, giving the path of the script):
  `sh probe.sh <t> <go|les|file> <depth> <nest> <stack MiB>`, and the largest
  nest that survives with `sh thr.sh <t> <kind> <depth> <stack MiB> <lo> <hi>`.
- Programs that still end the process: `python3 -I testdata/reentry/programs.py
  $W/prog`, then in `$W/bin`
  `FILE=$W/prog/expr150.les sh probe.sh new file 0 4000 0` or
  `FILE=$W/prog/shared150.les sh probe.sh new file 0 27 0`.
- Benchmarks: run the three binaries in turn with
  `-test.run '^$' -test.bench <pattern> -test.benchtime <t>` and summarize the
  output with `testdata/onepass/sum.py`.
- Comparison, sensitivity and mutation checks: as above on a copy of `new`, but
  with `testdata/reentry/sens.py` and `testdata/reentry/mutate.py`. Of the 61
  mutations, 60 make the tests fail; the remaining one is the equivalent
  `out.Grow` mutation described above.

The probe and the scripts that run it limit virtual memory to 4 GB.
