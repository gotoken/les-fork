# 実装担当への指示

1. 基点 `9b3e68a5c51376b4d4f9fa7a0170ef50724b723a` の作業ツリーに `min.patch` を当てる。広い版（`wide.patch`）の変更は残さない。`option-rebind.diff` は当てない。
2. 規則は `min-design.md` の1章。コードを変える必要が出たら、変える前に報告する。
3. 下の回帰テストを足す。`wide.patch` の `pkg/eval/module_identity_test.go` の補助関数（`writeModules`、`runIn`、`checkedAndUnchecked`）は使ってよい。`import_names_test.go` は使わない（`Names` がない）。
4. `gofmt`（変更した行）、`go vet ./...`、`go test ./...` を Go 1.27.5 と 1.26 で通す。
5. Issue 番号、URL、ローカルのパスをコードに書かない。

## テスト

特に書いていないものは、型検査ありとなしの両方で動かす。

### 順序と名前（最上位・関数内・モジュール内のそれぞれ）
- `a/x as m` → `"x" as k`、その逆
- `a/x as m` → `x`、`x` → `a/x as m`
- 別名なしの `a/x` → `x`、`x` → `a/x`
- `import x; n: String = x::V()` の後に `a/x as m`、または別名なしの `a/x`。n は文字列のまま
- `module` 宣言の名前が他のパスと同じ、別名が他のパスと同じ
- 別名なしの `import "a/x"` だけで `x::V()` が使える
- `a/json` と組み込みの `json` の両順序。`import json as j` の後の `json::`

### `as` は別名だけ（エラー文も確認）
- `a/x as m` の後の `x::V()`、`x as m` の後の `x::V()`、`module y` を宣言した `q as m`・`q as q` の後の `y::V()`

### 先に使ってから import
- `import "a/x"; n: Int = x::V(); import x; s: String = x::V()` で `1` と `s`。関数経由も
- 外側が `a/x` で、関数内で使った後に `import x`
- `import "a/x"` → 使用 → `import "b/x"` → 使用。ループ内で2周する場合も
- 同じ Evaluator で2つのプログラムを続けて動かす（1つ目 `import "a/x"\n\nimport x\n`、2つ目 `print x::V()`）。2つ目は `x`

### 型検査器のスコープ
- 関数・ラムダ・メソッド内の `import "a/x" as x` が、外の `x::V()` の型を変えない。外で `n: Int = x::V()` は型エラー
- `if`・`for`・束縛のない `case` の import は後でも使える。束縛のある `case` の import は外に出ない
- 関数内だけで import した型を、外の注釈に使える
- 関数内の `import x` の後、最上位の `import "a/x"` で `x::V()` は `a/x`

### 初期化1回
- 同じモジュールを2つの別名と別名なしで import、関数を2回呼ぶ
- `./x` → `x`、`x` → `./x`、`a/../x`、`/x`、`d/module`（`module d` を宣言）→ `d`、ファイルとディレクトリのシンボリックリンク、別のモジュール経由
- リンク経由の2つの名前で、構造体の型が同じ（`moduleFileID` と型検査器の同一性がずれないことの確認）

### interface
- 名前が同じ interface を持つ `i`・`o/i` を別名で import
- `b::Base` を埋め込むモジュールの interface（主プログラムが `import b as q`、`import "o/b" as b`、b を import しない）
- 自分と同じ名前の別モジュールを import しているモジュールの interface（`v.les` が `import "o/i" as v`）
- 非公開の interface の埋め込み、ジェネリックな interface

### Go API（型検査なし）
- キャッシュのないローダーを呼ぶ回数: `x`、`x as y`、関数内の `x` で1回。`p/foo` の後の `foo` で2回
- 登録した `host` と `import "a/x" as host` の後の `import host as h`（型検査器の側も）
