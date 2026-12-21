# Same-line block body experiments

Not part of any upstream submission. These tests check the same-line body
parsing (`if c: stmt`, `else: stmt`, `for c: stmt`, `case T: stmt`) by
comparing it with the indented spelling, by damaging valid programs, and with
Go's native fuzzer.

The harness uses only the public parser API (`parser.NewParser`, `ParseProgram`,
`Errors`) and the AST, so it builds against any commit of the parser. The
experiments are skipped unless `INLINEFUZZ=1` is set.

## Files

| File | Purpose |
|---|---|
| `gen.go` | Random statement trees (`if`, `else`, `for`, `match`/`case`, `def`, simple statements, `break`/`continue`/`return` where valid, Error `else`, line continuation) and the renderer. A body is written expanded, same-line, or with `+;` ... `-;`. Noise: trailing comments, blank lines, `;`-joined statements. |
| `dump.go`, `pair.go` | Source-position-free AST dump, comparison of two renderings, outcome classes. |
| `shrink.go` | Greedy minimization of a failing tree. |
| `diff_test.go` | Differential test: two renderings of one tree must be accepted and give identical ASTs. Pairs that are rejected in both are counted separately, never as equal. |
| `recovery_test.go` | Error recovery: a stray token inserted into valid programs (10000 cases), and stray text after a same-line case body (10000 cases). Checks termination, panics, diagnostic count, kept clauses, kept final statement. |
| `fuzz_test.go` | `FuzzParse`: Go native fuzz target. Reports a panic, a parse longer than 5 s, or more than 256 MiB allocated. |
| `known_test.go` | Fixed pairs from the reports and reviews, and replay of saved minimized failures. |
| `corpus_test.go`, `growth_test.go` | Cost of replayed fuzz corpus entries; parse time against input length. |
| `results/` | Summaries, minimized failures, logs. File names carry the commit that was tested. |

## Commands

```sh
export GOTOOLCHAIN=local   # Go 1.27.5 linux/amd64 was used
cd experiments/inlinefuzz

# 50000 non-trivial pairs (pairs whose two renderings write every body the
# same way are not counted), seed 20261222
INLINEFUZZ=1 go test -count=1 -run TestDifferential -v . -args -n=50000 -seed=20261222 -out=results -label=<label>

# 10000 + 10000 recovery cases (seeds 20261223 and 20261224)
INLINEFUZZ=1 go test -count=1 -run TestRecovery -v . -args -recn=10000 -out=results -label=<label>

# Replay saved minimized failures and the known pairs
INLINEFUZZ_LABEL=<label> INLINEFUZZ_REPLAY=$PWD/results/differential-head-e57b488-failures.json go test -count=1 -run 'TestReplayFailures|TestKnownPairs' -v .

# Native fuzz, 30 minutes, one worker; the corpus is kept in the Go fuzz cache
go test -run '^$' -fuzz '^FuzzParse$' -fuzztime 30m -parallel 1 .
```

`-seed`, `-n`, `-recn` and `-recstart` (resume after a hang) are test flags and
go after `-args`.
