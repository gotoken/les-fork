# Type identity and runtime type evidence

Status: lexical-identity proposal, built on the module/name fix. This is not an accepted language decision.

## Problem and proposed scope

The checker previously treated a main-program struct as having unknown module
identity, and the evaluator transported generic arguments as printable type
names. Consequently an imported struct and a main-program struct of the same
name could be confused, even inside generic arguments. A checked call could
then fail at runtime because the object has a different field set.

Separate declaration provenance from the language's nominal identity rule.
The underlying fix preserves module/name identity (including a distinct main
program). This proposal additionally adopts lexical declaration identity.
The latter is a separate language decision; there is no user-facing mode
switch. Both alternatives use the same evidence transport.

## Provenance, identity and representation

- An independent inference input gets a fresh opaque unit token. For a module
  loaded from bytes, a canonical path and content digest define its unit, so
  independent parsers and import aliases agree. A declaration ID is the unit
  and the declaration position. Repeated execution of one declaration does
  not create a new type. A module name/path is distinct from the unit token.
  Anonymous inputs share a module identity for the lifetime of an inferencer,
  while each input receives its own declaration unit.
- The semantic key of a named type is selected in `typeid.Identity`. In the
  module/name stage, distinct local declarations can have the same key; in
  the lexical stage, the key is the declaration ID. Generic parameter bindings
  and static instantiation caches keep declaration provenance in either stage.
- Static equality and runtime nominal matching use the same semantic key.
  Interning uses the key and the keys of child descriptors; descriptor pointer
  equality is meaningful within a single registry, not across registries.
  Assignability and overlap remain separate from exact identity. Synthetic
  or unavailable types retain the existing fallback rules.
- `elab.Info` projects inference results without solving constraints. It keeps
  AST-specific type expressions, pattern resolutions and call arguments.
  Type expressions can contain lexical parameter IDs. Binding frames capture
  these IDs, and specialization must not force a value. Closed expressions are
  prepared once, while open expressions are resolved when needed. The registry
  and definition metadata are shared for one checked evaluation.

## Evaluator contract

The existing `EvalProgram` entry point is best-effort unchecked execution:
without a supplied inferencer, it performs the original internal inference and
ignores inference errors. Violations of the import rules are not ignored: the
program is rejected before it runs, and all inputs given to one evaluator count
as one file. `SetInferencer` and `SetExprTypes` do not opt in to
new nominal matching. They retain the legacy evaluation path; externally
provided types can themselves reflect changed checker rules.

The CLI uses a successful checked inference snapshot of the exact AST:

```go
inf := types.NewInferencer()
inf.EnableTypeEvidence()
inf.SetModuleLoader(types.NewFileModuleLoader(baseDir).Load)
if err := inf.InferProgram(prog); err != nil {
    return err
}
ev := eval.NewEvaluator()
ev.SetFileModuleLoader(eval.NewFileModuleLoader(baseDir))
_, err := ev.EvalCheckedProgram(prog, inf)
```

`EvalCheckedProgram` manages the shared registry and module elaboration. It
rejects a failed, missing, unrelated, or multi-input snapshot. The caller must
not mutate the AST or inference maps after checking and must supply matching
module sources/loaders. A checked session is single-program and non-reusable;
module inputs must remain stable during the run. It checks modules again on
load and does not ignore module inference errors. The old entry point remains
available for callers relying on unchecked execution. Checked and unchecked
execution are deliberately not promised to have identical type predicates.

## Compatibility and alternatives

| Case | Previous behavior | Module/name stage | Lexical stage |
| --- | --- | --- | --- |
| Imported and main struct with same name, incorrect argument | Accepted, possible runtime failure | Rejected | Rejected |
| Checked unqualified pattern, imported vs main type | May match by name | Distinguishes modules | Distinguishes declarations |
| Same name in two local scopes, unqualified pattern | Matches | Matches | Does not match |
| Same-shaped local struct assignment or argument | Accepted | Accepted | Rejected |
| Different-shaped local struct passed to function | Accepted, fails at runtime | Existing limitation | Rejected |
| Local same-name return types in both branches, common field | Accepted | Accepted | Distinct union, common-member access currently unsupported |
| Local same-name types as generic arguments with different fields | Cache collision possible | Cache retains origins | Cache retains origins |
| Unchecked evaluator without supplied inference | Best effort | Best effort | Best effort |

The lexical proposal follows the notion of a named type declared at a lexical
site, familiar from Go. It improves type safety for distinct local structs but
also changes assignment, method signatures, interface satisfaction, generic
constraints, and union normalization. It is not just a refactoring. The module
stage preserves more existing programs but leaves a known type-safety hole.
Diagnostics for colliding lexical declarations include declaration positions
and the original diagnostic filename when available; canonical source identity
is independent of diagnostic display. Separate anonymous inputs at identical
positions may still have identical diagnostic labels. Ordinary type display is
unchanged. The union member-access limitation is a
separate language issue, not a requirement to implement general union access
in this proposal.

An alternative is transporting fully qualified strings. That does not capture
lexical parameter provenance and couples display to matching. Another is using
mutable inference types directly; that risks leaking inference caches and
substitution state into delayed evaluation. Runtime descriptors provide a small
immutable subset without a second solver.

## Tests and boundaries

The strict nominal pattern test checks each supported case takes the new
matching path, including default generic arguments, and that predicates do
not force a delayed payload. The optional fallback observer is test-only.
The contract and local-identity tests distinguish checked and unchecked
execution and the two proposed rules. Sequential-input and module-alias
coverage tests provenance independently of semantic equality.

Unresolved: compound types bound directly to a parameter in value patterns,
structural interface and builtin descriptors, unknown/synthetic types,
full capture-avoiding substitution, dynamic/custom loaders, source mutation
between checking and execution, reload and interactive reuse. No exhaustive
compatibility or concurrency guarantee is claimed. Registry lifetime is the
checked execution session; memory measurements should include allocations as
well as time. General union member access and a complete type-system redesign
are intentionally outside this review proposal.
