# Dictionary key sharing: an experiment

A comparison of ways to build dictionary keys. It is not a proposal to adopt
any of them.

**Provisional.** Everything is measured against commit `910fa68` (deep keys no
longer collide, strings are still copied level by level). A follow-up of that
fix is still being worked on; once it is final the baseline should be updated
and the comparison rerun.

## Modes

`LES_DICT_KEY` (only in binaries built with `-tags dkexp`; the default build
behaves as before):

| value | key |
|---|---|
| `string` | one string per key (the baseline) |
| `flat` | the same string, built in one traversal |
| `node` | keys over `L` bytes are trees of nodes, shared within one key |
| `cached` | as `node`, and nodes are memoized on tuples, dicts and structs |

Also `LES_DICT_L` (default 256), `LES_DICT_HASH=const|low|deep|alt`, and
`LES_DICT_NOSIG=1`, which skips the walk over all entries that every dict
method reference does.

## Files

- `RESULTS.md`: measurements (Japanese)
- `EVALUATION.md`: background on evaluation order and the options (Japanese)
- `les/`: example and control programs; `les/repro/`: known defects
- `check_examples.py`, `run_controls.py`, `extras.py`, `summarize.py`: scripts
- `fixed-hash-table.patch`: a single-goroutine variant measured for comparison
- `baseline/`: how to measure the baseline's memory and benchmarks
- `UPDATING.md`: what to watch for when the baseline moves
- `out/`: summaries of the raw results
- tests and benchmarks: `pkg/eval/dict_sharing_*_test.go`

## Known difference

Until the embedding defect is fixed, `node` and `cached` are not strictly
equivalent to `string`: embedding writes type arguments into structs whose
definition has none, which the sharing exclusion does not cover. See
`les/repro/emb_nongeneric_*.les` and `TestDictSharingKnownEmbeddingDifference`.
The code does not work around it.

## Limitations

- Reading a node key through `DictKey` (for example with `ForEach`) expands it
  and panics if the string would exceed 2 GiB.
- The `dkstats` counters are not safe for concurrent use.

## Running

```sh
go build -o les-base ./cmd/les            # at the baseline commit
go build -tags dkexp -o les-exp ./cmd/les
go build -tags 'dkexp dkstats' -o les-stats ./cmd/les
L=bench.lock                              # any lock file; serializes timing
python3 -I check_examples.py les-base les-exp
LES_BASE=$PWD/les-base python3 -I run_controls.py counts les-stats counts.jsonl --lock $L
LES_BASE=$PWD/les-base python3 -I run_controls.py time les-exp time.jsonl --from counts.jsonl --lock $L
LES_BASE=$PWD/les-base python3 -I run_controls.py judge les-exp judge.jsonl --from counts.jsonl --lock $L
# les-tab: les-exp built with fixed-hash-table.patch; les-basemem: see baseline/
python3 -I extras.py hashmemo les-exp les-tab hashmemo.jsonl --lock $L
python3 -I extras.py lazy les-exp lazy.jsonl --lock $L
python3 -I extras.py memory les-basemem les-stats les-base les-exp mem.jsonl --lock $L  # includes 1,000,000 cells, 60 s limit
python3 -I extras.py repro les-base les-exp     # 40 runs each
# bench.txt: the benchmarks of both builds, alternating the modes, each block
# preceded by a line "MODE <name>"
python3 -I summarize.py counts.jsonl time.jsonl bench.txt mem.jsonl \
    --judge judge.jsonl --hashmemo hashmemo.jsonl --lazy lazy.jsonl
go test ./...
go test -tags dkexp ./pkg/eval -run DictSharing -dictfull   # full property tests
LES_DICT_KEY=cached go test -tags dkexp ./pkg/eval
```

The property tests run at a reduced size by default so that they add only about
ten seconds to `pkg/eval`.

With an artificial hash, `TestDictHAMTStructuralSharing` fails because it
checks the shape of the tree.
