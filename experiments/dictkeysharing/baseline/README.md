The memory table needs binaries that print their heap statistics. In a checkout
of the starting commit, or in a copy made by `fixed_build.py`, copy
`memstats.go.txt` to `cmd/les/memstats.go`, add

```go
defer reportMem(evaluator, prog)
```

after `evaluator.SetFileModuleLoader(evalLoader)` in `cmd/les/main.go`, and
build.

To build the Go benchmarks at the starting commit, copy
`pkg/eval/dict_sharing_bench_test.go` there and replace `dictKey` with
`DictKey`, `makeKey(` with `TryMakeDictKey(`, `.set(k, ` with `.Set(k, ` and
`d.get(k)` with `d.Get(k)`.
