### Problem

Importing two modules whose paths end in the same name could silently use one for the other:

```python
import "a/x" as m      # V() -> Int
import "x" as k        # V() -> String
print m::V(), " ", k::V(), "\n"   # printed "1 1"
```

The evaluator used the names usable before `::` to decide whether a module was already loaded, and `a/x` was also entered there as `x`. The type checker had read `x.les`, so a `String` variable could end up holding an `Int` with no error.

### Fix

- Loaded modules are looked up by import path, separately from the names in scope.
- With `as`, an import provides the alias only.
- Within a scope, a module's own name does not replace a name written in an import, and an expression is not affected by a later import unless both wrote the name.

Three related changes are needed, because separating the two lookups alone would make things worse:

- **Canonical files.** `./x` then `x` found the module by its name before; by path alone its body would run twice.
- **Scopes in the type checker.** An import in a function changed what the name meant outside it, so the checker and the evaluator still disagreed.
- **Module interfaces.** An embedded `b::Base` was looked up with the importer's names, which no longer include unwritten ones.

### Changes in behavior

| Before | Now | To keep the old meaning |
| --- | --- | --- |
| `import "a/x" as m`, then `x::V()` | type error | write `m::V()`, or also `import "a/x"` |
| `import "a/json" as m`, then `json::V()` meant a/json | built-in `json` | `m::V()` |
| `import x` and `import "a/x"`: `x::V()` could mean a/x | `x` | `import "a/x" as m` |
| an import in a function or in another branch changed the type of a name | it does not | fix the annotation |
| one file imported by two spellings could run twice | runs once | |
| `is` on a public interface embedding a private one was false | true | |

A custom module loader is now asked for a path even if another module already goes by that name.

### Limitations

- Binding one name explicitly to two modules behaves as before, and in one case worse: after `import "a/x" as x`, a use of `x::V()`, then `import x`, the earlier use now means `x` too.
- After a branch or loop that does not run, its imports still count for the type checker. `if false: import x`, then `import "a/x"` and `n: Int = x::V()` ran before and is now a type error. Conversely, in a loop whose turns take different branches, a written name from an earlier turn stays bound, so `x::V()` after `import "a/x"` in the other branch can have a value of the wrong type. An alias avoids both.
- A module imported only in a function is still accepted by the checker outside it. A use there fails at run time, or silently takes the value of a later import; a struct that embeds its type loses the embedded part.
- A delayed `is` or `match` with an interface name uses the latest import; with `EvalProgram` without type checking, this also happens with a struct name.
- With repeated `EvalProgram` calls on one evaluator, an expression of an earlier program can resolve differently depending on line numbers; before, it did not change.

### Tests

Import order, aliases, use before a later import, scopes and branches, embedded names, one initialization per file, module interfaces, and host modules and loaders; most both checked and unchecked.
