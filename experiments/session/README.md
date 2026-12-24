# Session experiment

Experimental use of `les/pkg/session`. Nothing here is a supported interface.

- `adapter.go`, `scenarios_test.go`: the same input sequences as an earlier persistent-session experiment, with recorded observations in `testdata/`. `observed-P.txt` was recorded with that earlier session, which is not included.
- `cmd/minirepl`: a minimal read-eval-print loop.
- `headless/`: a host without a terminal, which observes values between inputs.
- `OBSERVE-RESULTS.md`: findings about observation, pending expressions and failed values (Japanese).
- `RESULTS.md`, `CORE-RESULTS.md`: findings (Japanese).

```
go test ./...
go test -run Scenarios -update .     # rewrite testdata/observed-recommended.txt
printf 'x = 1\nx + 2\n' | go run ./cmd/minirepl
```

This is a separate module that uses the repository through a `replace` directive.
