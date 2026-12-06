# #36: module declaration catalog experiment

Predecessor: `22bcd1e6f337fb523e6740dfd21c000d80477fc2` on
`experiment/issue-36-type-evidence` (baseline `89f4885`).
This is a local follow-up prototype; #2, inference rules and legacy runtime
predicates remain unchanged.

## Internal API and lifetime

```go
catalog := elab.NewCatalog()
tloader := types.NewFileModuleLoader(baseDir)
tloader.SetInferenceObserver(catalog.RegisterModule)
inf := types.NewInferencer()
inf.EnableTypeEvidence()
inf.SetModuleLoader(tloader.Load)
if err := inf.InferProgram(prog); err != nil { /* handle */ }
info := catalog.Elaborate(filename, sourceBytes, inf)
ev.SetInferencer(inf)
ev.SetElaboration(info)
vloader := eval.NewFileModuleLoader(baseDir)
vloader.SetTypeCatalog(catalog)
ev.SetFileModuleLoader(vloader)
// Evaluate exactly the parsed program, in this session.
```

The static loader calls a read-only observer on successful inference, before
publishing exports. It does not depend on `elab`. The evaluation loader still
parses and infers separately, but uses the same observer on its own static
loader. It attaches its own `elab.Info` to the module environment, with an
empty type-binding frame. Failed inference still does not prevent execution
under the existing contract; no Info is attached for the failed snapshot.

`Catalog` maps each (canonical absolute path, SHA-256 of exact source bytes)
to an opaque globally unique process-local unit, allocated per catalog. It
maps each observed original struct/type-parameter object to a declaration ID
(unit, line, column). Different parses of the same file/revision in one
catalog get the same IDs. Aliases have no role. Distinct files, positions,
source revisions and catalogs differ. Anonymous roots get a fresh unit.
The maps retain inference objects for the catalog's lifetime, but neither
`Info` nor `typerep.Rep` retains them. The catalog is not thread-safe and
requires exact source provenance and installation before loading modules.
The revision choice is provisional, not a definition of reload semantics.

`elab.Plan` is renamed `elab.Info`; the evaluator hook becomes
`SetElaboration`. The caller resolves type arguments against its Info and
bindings, while the callee uses its own Info and immutable binding frame.
The constructor's definition stores its declaration ID; `StructInstance.typeRep`
can combine it with observed type arguments to compare with static thunk
evidence. This is an internal observation, not an assertion of dynamic type
soundness and not consulted by `is` or `match`.

## New finding: instantiation cache loses lexical origin

A generic `Box[T]` used in both `Wrap[T]` and `Delay[T]` may return the same
cached `StructType`: `instCacheKey` prints the type parameter's name, not its
lexical origin. In the first module experiment the `Box(val: x)` expression
in `Delay` contained Wrap's parameter object (line 6 rather than line 8).
The later lambda call could not resolve that ID and produced no type evidence.

An opt-in `Inferencer.StructTypeArgs` map records constructor arguments before
`InstantiateStruct` (and explicit struct type application before the cache).
Elaboration prefers that record to the cached `TypeArgs`. A complete vector
is copied; omitted explicit/defaulted arguments are conservatively unavailable
in this trial. No change to `InstantiateStruct`, `Equals`, cache keys, type
inference choices, or legacy runtime checks. This does not reconstruct every
loss of provenance in compound types, return types, defaulted or indirect
applications; a more complete inference contract or cache fix may be needed.

## Tests

- `TestCatalogSourceIdentity`: same path and symlink, different source file,
  source revision, catalog, and separate local declarations with the same name.
- `TestTypeInfoAcrossModules`: five modules and main, no import of Item in
  boxes; 4 direct Item instances and 12 boxed results. Compare each thunk's
  static evidence to identity assembled from the runtime definition and its
  arguments. Cover direct/alias imports, same-name types from main and two
  modules, cross-module function chain, explicit/inferred arguments,
  module-private import alias, receiver method, delayed closure returned
  from a generic function (two separate invocations, plus explicit application),
  direct constructor, nested generic argument, and deferred payload effect.
- `TestTypeInfoUncheckedModule`: failed inference leaves no new identity
  evidence and preserves the existing loader's unchecked execution behavior.
- Disable only allocation of StructTypeArgs (mutation): the delayed closure
  cases h, i, l fail. Re-enable: all pass.
- Go 1.26.0 linux/amd64, offline vendor kit; `unshare -Urn -- ../go-offline
  test -count=1 -timeout=120s ./...` and `build -o ../les-module-proto ./cmd/les`
  succeed; CLI output `42`. CLI does not opt into the new metadata.

## Limits

The catalog does not unify the module loaders or their existing cache/loading
semantics. The evaluator's legacy module inference still has its old
DeclModule behavior. The identity mapping does not fix the old inferencer's
same-name or union coalescing; precision is limited by available evidence.
Builtin/dynamically defined types, interface/function identity, Self, defaults,
all embedding/copy paths, full union canonicalization, module mutation races,
REPL/reload, catalog memory costs and independent review remain to investigate.
No upstream submission or GitHub branch update is part of this experiment.
