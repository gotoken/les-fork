# Experiments on the code analysis port

This branch carries an unmerged code analysis API over to a newer base, as one
commit, to find out which parts still fit. It is not a proposed change.

- `corpus`: collects sources and compares syntax trees ignoring positions
- `deep`, `probe`, `prefix`: node ranges, single inputs, diagnostics of prefixes
- `ops`, `tokfmt`, `tokfmtlib`, `fmtuse`: token-based formatting
- `rec`, `mut`, `uri`: name resolution across inputs, syntax tree mutation, URIs

Run each with `go run ./exp/<name>` from the repository root.

`mut/block_test.go.txt` is not run here. To see the type checker write inferred
types into the syntax tree, copy it to `pkg/analysis/block_test.go` and run
`go test -run Block -v ./pkg/analysis`.
