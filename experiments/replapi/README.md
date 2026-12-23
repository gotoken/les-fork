# replapi: an external REPL experiment

A minimal persistent REPL session for Les built only on the public Go API. The
implementation itself is not modified. This is a separate module, so the
repository's `go test ./...` and `go vet ./...` do not include it.

- `session.go`: persistent (P), checked (C) and replay (R) sessions
- `complete.go`: two input completeness judges (neither has a deadline and may
  not return on input whose parse time explodes)
- `display.go`: a printer that forces nothing and runs no user code
- `split.go`: cuts a program into top-level statements
- `cmd/minirepl`: a line-based driver (submit with an empty line or EOF)
- `RESULTS.md`: observations (in Japanese)

```sh
cd experiments/replapi
go test ./...                              # default, about 45 s
REPLAPI_FULL=1 go test -timeout 20m ./...  # all cut points, 10,000 inputs
GORACE=atexit_sleep_ms=0 go test -race     # race detector
go run ./cmd/minirepl
```

Tests named `gap_...` and comments marked `gap` pin current behavior that is
undesirable for a REPL; they are not endorsements of it.
