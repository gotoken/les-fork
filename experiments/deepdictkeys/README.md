# Deep dictionary key experiments

Benchmark and property-based test harness used to compare dictionary keys
before and after the change on this branch. It is not part of the fix.

- `RESULTS.md`: environment, commands and results (in Japanese). In its
  commands, `before` is a copy of the base commit, `after` a copy of the fixed
  tree and `harness` is `testdata/harness`.
- `testdata/harness`: test files in package `eval`. Copy them into `pkg/eval`
  of the tree under test. They live under `testdata` so that `go vet ./...`
  and `go test ./...` skip them here.

Raw output and the 20,000-line key digests are not included.
