# #36: opt-in type evidence experiment

Base: `89f488564f3995e8ec6fea5a41ebcf331afb7c99`. This branch is a
throwaway architecture prototype, not the fix for #2, and is not a candidate
for merging or submitting upstream without redesign and review.
It deliberately starts from the baseline, rather than stacking the earlier
`[]types.Type` sidecar trials or the separate loader-origin change.

## Internal contract

```go
inf := types.NewInferencer()
inf.EnableTypeEvidence() // optional, before inference
if err := inf.InferProgram(prog); err != nil { /* handle */ }
plan := elab.Elaborate(inf)
ev.SetInferencer(inf)
ev.SetTypePlan(plan) // optional; after SetInferencer
// Evaluate this exact AST with a fresh evaluator.
```

- Inference remains authoritative. The only additions in `pkg/types` record
  the AST type parameter associated with an already-created `TypeParamType`.
  Recording is opt-in and never consulted by inference, equality, constraints,
  union normalization or substitution. Provenance lost by inference is not
  guessed by elaboration.
- `elab.Plan` projects inference maps to immutable `typerep.Expr` (including
  symbolic parameter IDs) and call/constructor/application argument vectors.
  It does not resolve source names, call `types.Substitute`, or retain mutable
  `types.Type` references. Plan keys refer to the exact AST. Declaration IDs
  are scoped to the plan and use source positions; they are not cross-module
  or persistent IDs.
- `typerep.Resolve` substitutes a persistent `Bindings` frame and produces a
  comparable opaque `Rep`. `Concrete` permits composition with an existing
  runtime representation. `Identical` rejects missing evidence. The encoded
  key is length-framed, not the Les type syntax. No value or thunk is accepted
  by these APIs. This is a representation experiment, not an interned registry.
- A function call gets an optional vector of implicit type arguments (a
  shallow copy of the existing Closure carries the vector, just as legacy
  specialization carries string arguments). `invokeClosure` extends a fresh
  immutable binding frame keyed by declaration IDs. A missing binding masks
  an earlier binding of the same ID. Different declarations called T do not
  alias. Child/captured environments inherit frames without copying values.
- A constructor receives evidence before constructing the instance (including
  the init path) without changing its `StructDefValue` identity. Bound methods
  extend the receiver's type binding frame. `newCapturedThunk` records
  optional static evidence, distinct from the actual type of the eventual
  value. It resolves only metadata, not the payload.
- Existing `TypeArgs []string`, `Inferencer`, `InferredType`, `Force`, `is`,
  `match`, `Type()` and all existing evaluation decisions remain authoritative.
  No new evidence is used to decide acceptance or to skip forcing. Setting
  inference or expression types clears the attached plan. The supported API
  lifetime is one program/one fresh evaluator, not REPL/reload.

## Limits / remaining work

This is intentionally a local-program experiment. Imported declaration identity,
module plans, arbitrary dynamic named types, interface/function/Self identity,
complete union canonicalization, synthesized AST and automatically constructed
embedded structs, defaults and all indirect/safe call paths are not covered.
A missing or unsupported type expression returns unavailable evidence, not a
wildcard. A known static representation is not a proof that the dynamic value
has that type, particularly in the unchecked/partial inference paths (#22).
No new evidence is used by runtime predicates. The old compatibility semantics
and #2 are unchanged. The caller must not mix plans from different ASTs or use
this experimental API across REPL reloads. The representation is not yet a
complete semantic type registry; no assignability/structural interface checks,
performance measurement or independent review has been performed.

## Verification

The fixed-source offline kit (Go 1.26.0 linux/amd64, vendor) is used with
network namespace isolation. `go test -count=1 -timeout=120s ./...` and targeted
`TestTypePlanTransport`, `TestTypePlanDoesNotChangeObservableBehavior`, and
`TestEvidenceBindings` exercise the opt-in path, separate bindings and deferred
values, same-name parameter shadowing, method receiver binding, explicit and
inferred calls, missing metadata and static/dynamic composition. The existing
suite exercises the unchanged default path. These tests are not proof of
semantic equivalence for all programs.
