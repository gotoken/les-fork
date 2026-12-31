# import の経路と反例

行番号は基点 `9b3e68a`。鍵の種類: **P** = import に書いたパス文字列、**A** = 別名、**N** = モジュール自身の名前（`module` 宣言、なければパスの末尾）、**F** = 正規化したファイル。

## 1. 経路

| 場所 | 何をするか | 鍵 |
|---|---|---|
| parser.go:235 `parseImportStmt` | `x` と `"x"` は同じ。`as` がなければ Alias = Path（空にはならない） | P, A |
| parser.go:125 | `module` 宣言を `Program.ModuleName` に入れる | N |
| parser.go:2371 | `::` の左は識別子だけ。`a/x::V` や `u::x::V` は書けない | — |
| types/infer.go:834 | 組み込みを最初から `inf.modules` に置く（import なしで使える） | N |
| types/infer.go:1052 `RegisterModule` | `modules[name]` と `registeredModules[name]=true` | N |
| types/infer.go:2849 import 文 | 登録済み(P) → 組み込み(P) → ローダー(P) の順に探し、A・P・N を `inf.modules` に上書きする。登録済みは A だけ | 探す: P、置く: A,P,N |
| 同上 | 登録済みの本体を `inf.modules[P]` から取るので、同名の別名で隠れていると別のモジュールになる（**不具合**） | — |
| types/infer.go:3687, 4256, 5313 | `m::X`、型名 `m::T`、型コンストラクタの判定。`inf.modules` は推論器に1つで、**スコープがない** | 名前 |
| types/infer.go:3844 `ParseTypeAnnotWithEnv` | 実行時の型名の解決。`inf.modules` を引き継ぐ | 名前 |
| types/loader.go:39 `Load` | キャッシュ・循環検出。パスは常に主プログラムのディレクトリから | P |
| types/loader.go:115, 131 | 構造体の同一性（正規化したファイル＋内容） | F |
| eval/eval.go:49-71 | 組み込みを `builtinsEnv` に登録。主プログラムとモジュールの両方の親 | N |
| eval/value.go:1712, 1716 | `RegisterModule` / `GetModule`。スコープごとの1つの表に A・P・N と登録モジュールが混ざる | 名前 |
| eval/eval.go:2459 import 文 | **最初に `env.GetModule(P)`**。名前の表を「読み込み済みか」の判定に使う（**本件の原因**）。なければ `env.Loader(P)`、A・P・N を今のスコープに置く | 探す: 名前、置く: A,P,N |
| eval/loader.go:41 `Load` | キャッシュ・循環検出・初期化。`modEnv` の親は `builtinsEnv` なので、主プログラムの名前は見えない | P |
| eval/loader.go:124, eval.go:7193 | interface の `ModuleName` に P を入れ、埋め込み先を**使う側の** `env.GetModule(P)` で探す（**同じ混同**） | P を名前として |
| eval/eval.go:2893 | `m::X`（値） | 名前 |
| eval/eval.go:3648, 3827 | 埋め込み構造体 `m::T`。構造体を宣言したスコープから探す | 名前 |
| eval/eval.go:6479, 6561, 6631, 7202 | `is` / `match` の `m::T`。`EvalCheckedProgram` の構造体は型検査の結果を使い、interface は名前で引く | 名前 |
| eval/eval.go:7216 | 埋め込み interface が見つからないとき、見える全モジュールから同名を探す（順序不定の推測） | 型名 |
| eval/eval.go:1594, 1632 | `EvalCheckedProgram` は新しいローダーを要求（`cache` が空）。`EvalProgram` は型検査の失敗を無視する | — |
| eval/eval.go:167, 172 | `SetModuleLoader`（利用者の関数、キャッシュは利用者しだい）/ `SetFileModuleLoader` | P |
| eval/capture.go:39 | 遅延する式は参照する変数を写すが、**モジュール名は写さない** | — |
| cmd/les/main.go:75, 97 | 型検査用と実行用に別のローダーを、同じ `baseDir` で作る | P |

評価器のスコープは、関数・ラムダ・メソッド・`else` ハンドラ・束縛のある `match` の case ごと。`if`・`for`・束縛のない case は外側と同じ。型検査器の変数のスコープは `if`・`case` にもある。

公開 Go API: `Evaluator.globalEnv` は非公開なので、外部の利用者が評価器へモジュールを渡す道は、`SetModuleLoader` と、`Environment.RegisterModule` した環境を `FileModuleLoader.SetParentEnv` に渡す道。型検査器は `Inferencer.RegisterModule`。

## 2. 反例

各プログラムは `cases/<反例>/main.les`（`python3 -I cases/gen.py run <les>...` で再実行）。`[init x]` はモジュール本体が動いた印。**×** は期待と違う。
分類: i = この Issue、ii = 仕様の判断が要る（期待欄は推奨案での値）、iii = 別の不具合。ii で × のものは design.md の1章。

| 反例 | 分類 | 期待 | 基点 | 採用案 | 案 b を足した場合 |
|---|---|---|---|---|---|
| order-ax-x | i | `[init a/x][init x]1 s` | **×** `[init a/x]1 1` | `[init a/x][init x]1 s` | `[init a/x][init x]1 s` |
| order-x-ax | i | `[init x][init a/x]1 s` | `[init x][init a/x]1 s` | `[init x][init a/x]1 s` | `[init x][init a/x]1 s` |
| order-ax-bx | i | `[init a/x][init b/x]1 2.5` | `[init a/x][init b/x]1 2.5` | `[init a/x][init b/x]1 2.5` | `[init a/x][init b/x]1 2.5` |
| order-ax-bx-x | i | `[init a/x][init b/x][init x]1 2.5 s` | **×** `[init a/x][init b/x]1 2.5 2.5` | `[init a/x][init b/x][init x]1 2.5 s` | `[init a/x][init b/x][init x]1 2.5 s` |
| typed-ax-then-x | i | `[init a/x][init x]s` | **×** `[init a/x]1` | `[init a/x][init x]s` | `[init a/x][init x]s` |
| noalias-ax-x | i | `[init a/x][init x]s` | **×** `[init a/x]1` | `[init a/x][init x]s` | `[init a/x][init x]s` |
| noalias-ax-only | i | `[init a/x]1` | `[init a/x]1` | `[init a/x]1` | `[init a/x]1` |
| alias-is-other-name | i | `1` | **×** `s` | `1` | `1` |
| alias-is-other-path | ii | `[init b/x][init x]2.5 s` | **×** `[init b/x]2.5 2.5` | **×** `[init b/x][init x]s s` | `[init b/x][init x]2.5 s` |
| module-decl-name | i | `1 s` | **×** `1 1` | `1 s` | `1 s` |
| same-decl-name | i | `1 s` | `1 s` | `1 s` | `1 s` |
| path-hides-alias | ii | `s` | `s` | **×** `1` | `s` |
| twice | i | `[init x]s` | `[init x]s` | `[init x]s` | `[init x]s` |
| twice-aliases | i | `[init x]ss` | `[init x]ss` | `[init x]ss` | `[init x]ss` |
| dot-then-plain | i | `[init x]ss` | `[init x]ss` | `[init x]ss` | `[init x]ss` |
| plain-then-dot | i | `[init x]ss` | **×** `[init x][init x]ss` | `[init x]ss` | `[init x]ss` |
| dotdot-then-plain | i | `[init x]ss` | `[init x]ss` | `[init x]ss` | `[init x]ss` |
| plain-then-dotdot | i | `[init x]ss` | **×** `[init x][init x]ss` | `[init x]ss` | `[init x]ss` |
| symlink | i | `[init x]sss` | **×** `[init x][init x]sss` | `[init x]sss` | `[init x]sss` |
| symlink-type | i | `truetrue` | `truetrue` | `truetrue` | `truetrue` |
| dir-module | i | `[init d]11` | **×** `[init d][init d]11` | `[init d]11` | `[init d]11` |
| func-import | i | `[init a/x][init x]1ss` | **×** `[init a/x]111` | `[init a/x][init x]1ss` | `[init a/x][init x]1ss` |
| func-import-alias | i | `1` | **×** `s` | `1` | `1` |
| repl-lz | i | `1s` | **×** `ss` | `1s` | `1s` |
| func-shadows-global | i | `[init x][init a/x]s1s` | **×** 型検査で拒否: main.les:5: type mismatch for variable 'n': expected String, got Int at co | `[init x][init a/x]s1s` | `[init x][init a/x]s1s` |
| func-ownname-leak | i | `[init x][init a/x]s1s` | **×** 型検査で拒否: main.les:5: type mismatch for variable 'n': expected String, got Int at co | `[init x][init a/x]s1s` | `[init x][init a/x]s1s` |
| func-out-of-scope | iii | `ERR` | `ERR [init a/x]1 Runtime Error: main.les:5: module 'm' not found or not imported at col 7` | `ERR [init a/x]1 Runtime Error: main.les:5: module 'm' not found or not imported at col 7` | `ERR [init a/x]1 Runtime Error: main.les:5: module 'm' not found or not imported at col 7` |
| lambda-import | i | `[init x][init a/x]s1` | **×** 型検査で拒否: main.les:5: type mismatch for variable 'n': expected String, got Int at co | `[init x][init a/x]s1` | `[init x][init a/x]s1` |
| method-import | i | `[init x][init a/x]s1` | **×** 型検査で拒否: main.les:7: type mismatch for variable 'n': expected String, got Int at co | `[init x][init a/x]s1` | `[init x][init a/x]s1` |
| if-import | i | `[init a/x]1` | `[init a/x]1` | `[init a/x]1` | `[init a/x]1` |
| if-both | ii | `[init x]s` | `[init x]s` | `[init x]s` | `[init x]s` |
| for-import | i | `[init a/x][init x]1s1s1s` | **×** `[init a/x]111111` | `[init a/x][init x]1s1s1s` | `[init a/x][init x]1s1s1s` |
| match-import | i | `[init a/x][init x]s1` | **×** `[init a/x]11` | `[init a/x][init x]s1` | `[init a/x][init x]s1` |
| trans-main-ax | i | `[init a/x][init x]1s` | `[init a/x][init x]1s` | `[init a/x][init x]1s` | `[init a/x][init x]1s` |
| trans-u-first | i | `[init x][init a/x]1s` | `[init x][init a/x]1s` | `[init x][init a/x]1s` | `[init x][init a/x]1s` |
| trans-inside | i | `[init a/x][init x]1s` | **×** `ERR [init a/x] Runtime Error: u.les:3: unsupported binary operation 1 + 1 at col 20` | `[init a/x][init x]1s` | `[init a/x][init x]1s` |
| trans-no-leak | i | `ERR` | 型検査で拒否: main.les:2: module 'x' not found or not imported at col 7 | 型検査で拒否: main.les:2: module 'x' not found or not imported at col 7 | 型検査で拒否: main.les:2: module 'x' not found or not imported at col 7 |
| trans-once | i | `[init x]sss` | **×** `[init x][init x][init x]sss` | `[init x]sss` | `[init x]sss` |
| trans-func | i | `[init x]s[init a/x]s` | `[init x]s[init a/x]s` | `[init x]s[init a/x]s` | `[init x]s[init a/x]s` |
| rel-from-module | i | `[init x]s` | `[init x]s` | `[init x]s` | `[init x]s` |
| json-after-ajson | i | `1[1]` | **×** `ERR  Runtime Error: main.les:3: member 'Stringify' not exported by module 'json' at col 15` | `1[1]` | `1[1]` |
| json-before-ajson | ii | `1[1]` | **×** 型検査で拒否: main.les:3: undefined member 'Stringify' in module 'json' at col 15 | **×** 型検査で拒否: main.les:3: undefined member 'Stringify' in module 'json' at col 15 | `1[1]` |
| json-file-same-name | i | `[1]` | `[1]` | `[1]` | `[1]` |
| json-dot-file | i | `7` | `7` | `7` | `7` |
| alias-json | ii | `[init a/x]1[1]` | **×** 型検査で拒否: main.les:3: undefined member 'V' in module 'json' at col 7 | **×** 型検査で拒否: main.les:3: undefined member 'V' in module 'json' at col 7 | `[init a/x]1[1]` |
| alias-json-only | i | `[init a/x]1` | `[init a/x]1` | `[init a/x]1` | `[init a/x]1` |
| builtin-under-other | i | `[1]` | **×** `ERR  Runtime Error: main.les:3: member 'Stringify' not exported by module 'j' at col 7` | `[1]` | `[1]` |
| builtin-no-import | i | `[1]` | `[1]` | `[1]` | `[1]` |
| builtin-alias-func | i | `[1]` | **×** `ERR  Runtime Error: main.les:4: member 'Stringify' not exported by module 'json' at col 5` | `[1]` | `[1]` |
| module-sees-builtin | i | `[init a/x][1]1` | `[init a/x][1]1` | `[init a/x][1]1` | `[init a/x][1]1` |
| implicit-own-name | ii | `[init a/x]1` | `[init a/x]1` | `[init a/x]1` | `[init a/x]1` |
| ownname-hides-x | ii | `[init x][init a/x]s` | **×** 型検査で拒否: main.les:3: type mismatch for variable 'n': expected String, got Int at co | **×** 型検査で拒否: main.les:3: type mismatch for variable 'n': expected String, got Int at co | `[init x][init a/x]s` |
| ownname-hides-x-lazy | ii | `[init x][init a/x]s` | **×** `[init x][init a/x]1` | **×** `[init x][init a/x]1` | `[init x][init a/x]s` |
| ownname-hides-x-closure | ii | `[init x][init a/x]s` | **×** `[init x][init a/x]1` | **×** `[init x][init a/x]1` | `[init x][init a/x]s` |
| rebind-lazy | ii | `[init x][init a/x]s1` | **×** `[init x][init a/x]11` | **×** `[init x][init a/x]11` | **×** `[init x][init a/x]11` |
| rebind-closure | ii | `[init x][init a/x]s1` | **×** `[init x][init a/x]11` | **×** `[init x][init a/x]11` | **×** `[init x][init a/x]11` |
| rebind-alias | ii | `[init a/x]1[init b/x]2.5` | `[init a/x]1[init b/x]2.5` | `[init a/x]1[init b/x]2.5` | `[init a/x]1[init b/x]2.5` |
| shadow-after-use | ii | `[init x][init a/x]s` | **×** `[init x][init a/x]1` | **×** `[init x][init a/x]1` | **×** `[init x][init a/x]1` |
| var-same-name | i | `[init x]5s` | `[init x]5s` | `[init x]5s` | `[init x]5s` |
| type-is | i | `truefalsefalsetrue` | **×** `falsetruefalsetrue` | `truefalsefalsetrue` | `truefalsefalsetrue` |
| type-annot | i | `1` | `1` | `1` | `1` |
| type-match | i | `xm` | **×** `mm` | `xm` | `xm` |
| type-embed | i | `3` | `3` | `3` | `3` |
| type-same-two-aliases | i | `truetruetrue` | `truetruetrue` | `truetruetrue` | `truetruetrue` |
| type-generic | i | `truefalse` | **×** `falsetrue` | `truefalse` | `truefalse` |
| iface-embed | i | `truefalse` | **×** `falsefalse` | `truefalse` | `truefalse` |
| iface-embed-rev | i | `false` | `false` | `false` | `false` |
| iface-embed-alias | i | `truefalse` | **×** `falsefalse` | `truefalse` | `truefalse` |
| iface-embed-func | i | `true` | **×** `false` | `true` | `true` |
| iface-embed-qualified | i | `true` | **×** `false` | `true` | `true` |
| iface-embed-qualified-other | i | `true` | **×** `false` | `true` | `true` |
| iface-embed-private | i | `true` | **×** `false` | `true` | `true` |
| func-type-used-outside | i | `1` | `1` | `1` | `1` |
| func-hides-builtin | i | `[init a/x]1[1]` | **×** 型検査で拒否: main.les:4: undefined member 'Stringify' in module 'json' at col 12 | `[init a/x]1[1]` | `[init a/x]1[1]` |
| generic-local-shadow | i | `q1` | `q1` | `q1` | `q1` |
| nested-func | i | `[init x][init a/x]2s` | **×** `ERR [init x][init a/x] Runtime Error: main.les:9: unsupported binary operation \x01 + 1 at` | `[init x][init a/x]2s` | `[init x][init a/x]2s` |
| cycle | i | `ERR` | 型検査で拒否: type error in module 'p': type error in module 'q': q.les:1: circular impo | 型検査で拒否: type error in module 'p': type error in module 'q': q.les:1: circular impo | 型検査で拒否: type error in module 'p': type error in module 'q': q.les:1: circular impo |
| cycle-spelling | i | `ERR` | 型検査で拒否: type error in module 'p': type error in module 'p': p.les:1: circular impo | 型検査で拒否: type error in module 'p': type error in module 'p': p.les:1: circular impo | 型検査で拒否: type error in module 'p': type error in module 'p': p.les:1: circular impo |
| missing | i | `ERR` | 型検査で拒否: main.les:2: module file not found: 'nox.les' or 'nox/module.les' at col 1 | 型検査で拒否: main.les:2: module file not found: 'nox.les' or 'nox/module.les' at col 1 | 型検査で拒否: main.les:2: module file not found: 'nox.les' or 'nox/module.les' at col 1 |
| missing-x-after-ax | i | `ERR` | 型検査で拒否: main.les:2: module file not found: 'x.les' or 'x/module.les' at col 1 | 型検査で拒否: main.les:2: module file not found: 'x.les' or 'x/module.les' at col 1 | 型検査で拒否: main.les:2: module file not found: 'x.les' or 'x/module.les' at col 1 |
| case | i | `[init x]s7` | `[init x]s7` | `[init x]s7` | `[init x]s7` |
| reexport-no | i | `ERR` | 型検査で拒否: : main.les:2: expected module identifier before '::' at col 11 | 型検査で拒否: : main.les:2: expected module identifier before '::' at col 11 | 型検査で拒否: : main.les:2: expected module identifier before '::' at col 11 |

## 3. 読み取れること

- 基点の食い違いは4種類: (1) 名前の表で「読み込み済み」を判定、(2) 同じファイルの初期化が書き方と順で1〜3回に変わる、(3) 型検査器のモジュール名にスコープがなく、関数の中の import が外に漏れる、(4) モジュールの interface の埋め込み先を使う側の名前で探す。
- (1) だけ直すと、`"./x"` の後の `x` が今の1回から2回初期化に**悪化する**（今は N = `x` で偶然見つかっている）。(2) と一緒に直す必要がある。
- Issue 本文の表の「`x` → `a/x` は正しい」は、別名 `k` を使った場合だけ。`import x` の後に `import "a/x" as m` とすると、`x::V()` は `a/x` を指す（ownname-hides-x*）。
- モジュールの中の import のパスは、型検査・実行とも主プログラムのディレクトリから探す。食い違いはなく、変えない。
