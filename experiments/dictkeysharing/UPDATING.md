# Moving to the final version of the deep-key fix

Notes for rebasing this experiment. They are based on the fix as it stood when
this was written; check them against the final code.

- `writeStructDefKey` no longer writes the contents of the type arguments (only
  the definition and their number); its callers write them. The `node` and
  `flat` builders must add the same writes, or keys for `Box[Int]` and
  `Box[String]` can collide. Add a test for this pair first.
- `makeDictKey`, `makeDictKeyWithVisited` and `dictKeyDepthError` are gone
  (replaced by `TryMakeDictKey`, `ErrDictKeyTooDeep` and `dictKeyWriter`). The
  mode switch and the `flat` builder have to be rewritten on the new writer.
- The new version builds long keys without copying at every level. `string`
  then only serves as the old version for reference; the main comparison is the
  final version against `node` and `cached`.
- Rerun `check_examples.py`, the property tests with `-dictfull` and all
  measurements; do not mix old and new numbers in one table.
