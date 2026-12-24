# 観測結果

基点 9b3e68a、Go 1.27.5、linux/amd64。型検査ありの CLI（`cmd/les`）で実行。
全出力は `expected/<mode>.txt`。モードの定義は `README.md`。行番号は基点のもの。
表の「期待」は「元の値は不変、値の型は静的な型と矛盾しない」を置いた場合で、仕様に明記された値ではない。

## 1. 型引数の書き込みと参照（基点）

### 書き込み

| 場所 | 経路 | 対象 | TypeArgs | typeArgsRep |
| --- | --- | --- | --- | --- |
| eval.go:3228-3251, 1197 | 構築呼び出し | StructDefValue の複製 | 静的型から特殊化 | 定義側は変えず、3256 で別に取得 |
| eval.go:3523-3533 | コピー更新 | 新しい外側 | `sDef.TypeArgs`、無ければ base の値、無ければ推論 | `reps` |
| eval.go:3555 | コピー更新 | **base と共有する埋め込み** | 直接上書き | 更新なし |
| eval.go:3618-3697 | 通常構築の自動生成 | 新しい埋め込み | 特殊化した定義から（3731）。外側が未確定なら引数名が入りうる（コード読解） | nil（3323 経由） |
| eval.go:3729-3736 | 通常構築 | 新しい外側 | 定義から、または推論 | `reps` |
| eval.go:3759 | 通常構築 | **渡された値**または自動生成した埋め込み | 直接上書き | 更新なし |
| eval.go:3803-3862 | init の自動生成 | 新しい埋め込み | 同上 | nil |
| eval.go:3873-3875 | init | 初期化中の外側 | `sDef.TypeArgs` | `reps` |
| eval.go:4020-4021 | init 完了後 | 外側 | 推論 | — |
| eval.go:4044 | init 完了後 | **self.Inner に入っている任意の値** | 直接上書き | 更新なし |
| eval.go:1130 | 遅延推論 | TypeArgs が空のインスタンス | 埋める | — |
| eval.go:2295-2325 | init 中の `self.x =` | Fields / Embedded の付け替え | — | — |

遅延推論の呼び出し元: eval.go:774（`Type()` 等の型名）、6505（`is`/match の文字列判定）、value.go:720（辞書キー）、1004・1062・1118（メソッド束縛）。

### 参照

| 参照 | TypeArgs（文字列） | typeArgsRep |
| --- | --- | --- |
| `Type()`、型名 | eval.go:773-777 | — |
| 辞書キー | value.go:719-725 | — |
| `is`/`case` | eval.go:6504-6540（共変の文字列判定。rep が使えないとき） | type_pattern.go:121 → value.go:933-936 |
| メソッド内の `T`、`Self` | value.go:1006、eval.go:883-894, 1154, 1443, 6147, 6586 | value.go:1000 |
| メソッド値の型 | value.go:1064-1071, 1120-1127 | — |

上書きは TypeArgs だけなので、基点でも上書き後の値は `Type()` が `Inner[Int | String]`、`is Inner[Int]` が true、メソッド内の `T` が `Int` になる。

## 2. 静的な型と実行時の型（`o = Outer(Inner: i, w: "s")`, `i = Inner(v: 1)`）

| 式 | 静的な型 | base | a | akeep | b |
| --- | --- | --- | --- | --- | --- |
| `i`（`o` 評価後） | `Inner[Int]` | **`Inner[Int \| String]`** | `Inner[Int]` | `Inner[Int]` | `Inner[Int]` |
| `o` | `Outer[Int \| String]` | 同じ | 同じ | 同じ | 同じ |
| `o.Inner` | `Inner[Int \| String]` | 同じ | 同じ | 同じ | **`Inner[Int]`** |
| `o.other`（通常フィールド、16） | `Inner[Int \| String]` | 上書きの巻き添え | `Inner[Int]` | `Inner[Int]` | `Inner[Int]` |
| `o.Mid.Inner`（2段、20） | `Inner[Int \| String]` | `Inner[Int]` | `Inner[Int]` | `Inner[Int]` | `Inner[Int]` |
| `t.Outer`（08） | `Outer[Int \| String]` | 同じ | 同じ | 同じ | **`Outer[Int]`** |
| 埋め込みなしの `h.item`（26） | `Inner[Int \| String]` | `Inner[Int]` | `Inner[Int]` | `Inner[Int]` | `Inner[Int]` |

## 3. 比較項目（太字は期待との食い違い）

| # | 観測 | 期待 | base | a | akeep | b |
| --- | --- | --- | --- | --- | --- | --- |
| 01 | `o` の後の `d.Has(i)`, `i.Type()` | true, `Inner[Int]` | **false, `Inner[Int \| String]`** | 期待通り | 期待通り | 期待通り |
| 02 | `o.Inner.Type()` / `is Inner[Int]` / `is Inner[Int \| String]` | 3つが整合 | **union / true / true** | union / false / true | **union / true / true** | Int / true / true |
| 02 | `match o.Inner`（`Inner[Int]`, `Inner[Int \| String]` の順） | — | Int の腕 | union の腕 | Int の腕 | Int の腕 |
| 02 | `o.Inner.Is("s")`、昇格した `o.Is("s")`（`case T`） | 静的には `T = Int \| String` | **not T** | T | **not T** | **not T** |
| 13 | `o.Inner.Wrap("s")` の `Type()` / `v.Type()` / `is Box[Int]` | 値と型が整合 | **union / String / true** | union / String / false | **union / String / true** | **Int / String / true** |
| 13 | `o.Inner.Make("s").Type()` | — | `Inner[Int \| String]` | 同左 | 同左 | **`Inner[Int]`（v は String）** |
| 11 | `x: Inner[Int \| String] = o.Inner` の受理 | 受理 | 受理 | 受理 | 受理 | 受理（`x.Type()` は `Inner[Int]`） |
| 12, 21 | `use(x: Inner[Int])` に `o.Inner`、`{i: …}.Has(o.Inner)` | — | 静的エラー | 同左 | 同左 | 同左（実行時は `Inner[Int]`） |
| 14 | `{Inner[Int\|String](1): "union", Inner(1): "int"}` を `o.Inner` で引く | union（静的な型） | union | union | union | **int** |
| 14 | 同じ辞書を `i` で引く | int | **union** | int | int | int |
| 14 | `{i: "x"}.Set(o.Inner, "y")` の件数 | — | 1（上書き） | 2 | 2 | 1（上書き） |
| 15 | `o.Inner == i` | 変更なし | 実行時エラー（未定義の演算） | 同左 | 同左 | 同左 |
| 16 | `Outer(Inner: i, other: i)` の2フィールド | 同じ型 | 同じ | **異なる** | **異なる** | 同じ |
| 16 | init 中に `self.early = self.Inner` | 同じ型 | 同じ | **異なる**（複製は init 後） | **異なる** | 同じ |
| 05 | 明示 init に `i` を渡した後の `i.Type()` | `Inner[Int]` | **union** | `Inner[Int]` | `Inner[Int]` | `Inner[Int]` |
| 03 | `a` の後に別の `b`, `c` を作る。`a.Inner` | 変化しない | **毎回変化** | 不変 | 不変 | 不変（常に `Inner[Int]`） |
| 23 | 共用体へのコピー更新後の元の `a.Inner` | `Inner[Int]` | **union** | `Inner[Int]` | `Inner[Int]` | `Inner[Int]` |
| 08 | `Top(Outer: m, …)` の後の `m.Type()` | `Outer[Int]` | **`Outer[Int \| String]`**（`m.Inner` は `Inner[Int]` のまま） | 期待通り | 期待通り | 期待通り |
| 20 | `o.Mid` と `o.Mid.Inner`（2段） | 整合 | **union と Int** | **union と Int** | **union と Int** | Int と Int |
| 09 | モジュール越し `o.Inner is lib::Inner[Int]` / `i.Type()` | — / `Inner[Int]` | true / **union** | false / Int | true / Int | true / Int |
| 19 | 型引数が `lib::P`、外側が `P \| lib::P`。`o.Inner is lib::Inner[lib::P]` | — | true | **false** | true | true |
| 10, 25 | 未推論の phantom 型引数を持つ値を渡す。`o.Inner.Type()`（元の値） | 外側で解決 | `Inner[String]`（**元も変化**） | `Inner[String]`（元は `Inner`） | 同左 | 同左（bstrict は `Inner` のままで `is Inner[String]` も false） |
| 10 | `Inner[Unknown]` の値を渡す | 外側で解決 | `Inner[Int]`（**元も変化**） | `o` 側だけ Int | 同左 | 同左 |
| 24, 27 | `Inner[T: Int]` を `Outer(w: "s")` に埋め込む | 制約を守る | **`Inner[Int \| String]`** | **`o` 側が違反** | **`o` 側が違反** | 守る |
| 07 | 初期化中の `self` を `wrap[Int \| String]` へ渡す。初期化後の `i.Type()` / 後の代入が埋め込み側に見えるか | `Inner[Int]` / — | **union** / 見える | Int / 見える（Fields 共有） | Int / 見える | Int / 見える |

型引数の調整が起きないケース（04 の同じ型のコピー更新、05・06 の自動生成、20 後半の総称関数内の自動生成）は全モードで出力が同じ。

## 4. サンク、評価順、エラー

- 17: フィールドの副作用は全モードで1回。`Type()` だけではサンクを評価しない。出力は全モード同一。
- 18: 最初のエラー（`key not found in dict: v`）と、その前の出力は全モード同一。
- 追加コードは `PeekEvaluated` しか使わず、Force を足さない（コード上の確認）。
- `Fields[短い名前]`、`Fields[修飾名]`、`Embedded[修飾名]` は全モード・通常／init／自動生成／コピー更新で同じインスタンス（`pkg/eval/embed_experiment_test.go`）。型検査なしの経路で確認。

## 5. 既存テスト（`go test -count=1 ./...`）

| モード | 結果 |
| --- | --- |
| base, a, akeep, b | 全て成功 |
| bstrict | `TestSelfPseudoTypePass6Eval` が失敗（`Tag[Self]` の phantom 型引数が `Container[Int]` にならず空のまま） |

## 6. 外れた仮説・注意

- 「B は渡された値に一切触れなければよい」は外れ。型引数が未確定の値は外側で埋める必要があり、既存テストがそれを要求する。
- `b` の穴埋めは位置ごとに文字列 `Unknown` を見るだけ。`(Unknown, Int)` のような入れ子の未確定は扱わない。
- A の複製で正しい `typeArgsRep` を作る方法は試していない（捨てるか残すかの2通りのみ）。
- 16・20 の静的な型は型エラーの表示で調べた。

## 7. 別の不具合の候補（基点で再現）

1. 27: 埋め込まれる構造体の制約が検査されない。`struct C[T: Int]` を `struct D[T]: C[T]; w: T` に埋め込むと `D(w: "s")` が通り、`C[String]` ができる。
2. 28: 総称構造体の init で、自分自身の型のフィールドへ代入すると `struct 'Node' has no field 'saved'`。非総称では通る。
3. 26: 埋め込みなしでも、`Inner[Int]` を `Inner[Int | String]` の引数へ渡して `x.Wrap("s")` を呼ぶと、`Box[Int]` が String を持つ。共変な代入と実行時型引数の組み合わせ。
4. 20: 型引数の調整は直接の埋め込み1段だけで、2段目は追従しない（本件の修正範囲に入るかは要判断）。
5. 22（設計の可能性あり）: `Plain[Int | String](p, b: 3)`（`p: Plain[Int]`）のコピー更新が `expected Int | String, got Plain[Int]` で静的に拒否される。
6. `nondeterministic_type_arg.les`: 同じプログラムの出力が実行ごとに `Outer[Int]`/`Inner[Int]` と `Outer[String]`/`Inner[String]` に変わる（基点で 200 回中 173 対 27）。原因は未確認。`inferStructInstanceTypeArgs` が `st.Fields`（Go の map）を走査して型引数を束縛する点が候補（仮説）。
