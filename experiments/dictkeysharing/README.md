# Dictionary key sharing: an experiment

A comparison of ways to build dictionary keys, starting from the commit that
keeps deeply nested keys distinct.

## Modes

`LES_DICT_KEY` (only in binaries built with `-tags dkexp`; the default build
behaves as before):

| value | key |
|---|---|
| `final` (default) | one string per key, as `TryMakeDictKey` builds it |
| `node` | keys over `L` bytes are trees of nodes, shared within one key |
| `cached` | as `node`, and nodes are memoized on tuples, dicts and structs |

Also `LES_DICT_L` (default 256), `LES_DICT_HASH=const|low|deep|alt`, and
`LES_DICT_NOSIG=1`, which skips the walk over all entries that every dict
method reference does.

In `node` and `cached`, a key starts as a string, written by the same
`writeContainer` as in `final`. When it grows beyond `L` bytes, or reaches a
memoized node, the unfinished traversal is handed over to the node builder
(`dictKeyWriter.handOver`); nothing is read a second time. Short keys therefore
allocate as in `final`. The node builder runs the same iterative traversal
(`dictKeyWriter.begin` and `nextElement`), with its frames on the heap. So it
forces the same elements in the same order, has the same depth limit and error,
keeps the slices a container had when it was entered, and writes type arguments
where the string form does. The hash of a node is memoized per low byte of the
incoming hash; the memo only grows and is safe for concurrent use
(`dict_key_hashmemo.go`).

## The embedding defect

`node` and `cached` are equivalent to `final` only on a tree where embedding a
value no longer writes type arguments into it. Without that fix, the rule that
keeps generic structs from being shared does not cover structs without type
parameters (`les/repro/emb_nongeneric_*.les`,
`TestDictSharingKnownEmbeddingDifference`, which passes on both trees).

The fix copies a `StructInstance` as a whole. With the memo field this fails
`go vet` (the field is an atomic); the copy has to list the fields instead, so
that a memoized node is not carried to it.

## Limitations

- Reading a node key through `DictKey` (for example with `ForEach`) expands it
  and panics if the string would exceed 2 GiB.
- Values are assumed not to change. Go code that assigns to exported fields such
  as `TupleValue.Elements` after a value was used as a key leaves a stale node.
- If Go code changes a value while a key containing it twice is being built,
  both node modes may reuse the first reading, while `final` reads it again.
- The `dkstats` counters are not safe for concurrent use.

## Files

- `RESULTS.md`: measurements (Japanese)
- `EVALUATION.md`: evaluation and recommendation (Japanese)
- `les/`: example and control programs; `les/repro/`: known defects
- `check_examples.py`, `run_controls.py`, `extras.py`, `summarize.py`: scripts
- `fixed_build.py`: builds with one mode fixed, without the run-time switch
- `baseline/`: heap statistics for binaries without the experiment
- `out/`: summaries of the raw results (`repro.txt` is the output of `extras.py repro`)
- tests and benchmarks: `pkg/eval/dict_sharing_*_test.go`

## Running

```sh
# les-base: the starting commit; les-old: the commit before the deep-key fix
go build -tags dkexp -o les-exp ./cmd/les
go build -tags 'dkexp dkstats' -o les-stats ./cmd/les
python3 -I check_examples.py les-base les-exp

for m in final node cached; do python3 -I fixed_build.py <tree> fix-$m $m; done
# in each: go build ./cmd/les; go test -c ./pkg/eval

L=bench.lock    # any lock file; serializes the timed runs
python3 -I extras.py shallow bench.txt 12 base=... exp-node=...:node fix-node=... --lock $L
LES_BASE=$PWD/les-base LES_OLD=$PWD/les-old \
    python3 -I run_controls.py time les-exp time.jsonl --lock $L
python3 -I run_controls.py counts les-stats counts.jsonl --lock $L
python3 -I extras.py hashmemo hashmemo.jsonl node=les-exp:node cached=les-exp:cached --lock $L
python3 -I extras.py memory mem.jsonl base=... cached=... --lock $L   # see baseline/
python3 -I extras.py idcost idcost.jsonl les-exp --lock $L
python3 -I extras.py repro les-base les-exp
# the directory holds those files under these names
python3 -I summarize.py <directory>

go test ./...
go test -tags dkexp ./pkg/eval -run DictSharing -dictfull   # full property tests
LES_DICT_KEY=node go test -tags dkexp ./pkg/eval
LES_DICT_KEY=cached go test -tags dkexp ./pkg/eval
go test -race ./pkg/eval -run 'DictSharing|DictDeepKey'
```

With an artificial hash, `TestDictHAMTStructuralSharing` fails because it
checks the shape of the tree.
