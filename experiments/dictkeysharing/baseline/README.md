The `base` rows of the memory table need the baseline interpreter to print its
heap statistics. In a checkout of the baseline commit, copy `memstats.go.txt`
to `cmd/les/memstats.go`, add

```go
defer reportMem(evaluator, prog)
```

after `evaluator.SetFileModuleLoader(evalLoader)` in `cmd/les/main.go`, and
build it as `les-basemem`.

To build the Go benchmarks there, copy `pkg/eval/dict_sharing_bench_test.go`
and replace `dictKey` with `DictKey`, `makeKey(` with `makeDictKey(`,
`.set(k, ` with `.Set(k, ` and `d.get(k)` with `d.Get(k)`.
