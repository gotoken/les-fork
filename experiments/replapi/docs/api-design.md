# REPL と les fmt のための API 設計の比較

基点 `9b3e68a`。**未採用の提案**。判断は独立査読の後に行う。
根拠は `RESULTS.md`（処理系を変えない試作）、`code-analysis-audit.md`（既存ブランチの監査）、`experiment/repl-api-core` の
`experiments/session/`（処理系への最小変更の試作）にある。以下の「実測」はこれらの試作で観測したもの、「判断」は設計者の意見。

## 1. 何を決める必要があるか

実験から、REPL と fmt が要求するものは重ならない部分が大きいことが分かった。

| 機能 | REPL | les fmt | 現行 API |
| --- | --- | --- | --- |
| トークンの原文範囲、コメント | — | 必須 | なし |
| 構文診断の位置と種類 | 必須 | 必須 | 文字列だけ |
| 不完全な入力と不正な入力の区別 | 必須 | 入力途中なら整形しないために使う | なし |
| ノードの範囲、括弧 | 式の原文表示 | 範囲整形から | 開始位置だけ |
| 位置を無視する AST の比較 | — | 必須（安全網） | なし |
| 入力をまたぐ型環境と巻き戻し | 必須 | — | なし |
| 検査済み評価の継続 | 必須 | — | 拒否される |
| Force しない値の表示 | 必須 | — | 部分的 |
| 中断 | 必須 | — | signal だけ |

共有するのは構文の層だけである。評価を含む1つの大きなスナップショットに両者を載せる理由はない（判断）。

## 2. 比較した案

### 案1: 現行 API に最小限の機能を足す

既存の型に、派生（`Next`）、継続評価（`EvalNext`）、構文診断、Force しない表示を足す。手順の組み立ては利用者が行う。

```go
// REPL
base := types.NewInferencer()
base.EnableTypeEvidence()
base.EnableStatementSnapshots()
base.SetModuleLoader(types.NewFileModuleLoader(dir).Load)
last, done := (*types.Inferencer)(nil), 0 // 最後に実行した入力と、完了した文の数
ev := eval.NewEvaluator()
ev.SetFileModuleLoader(eval.NewFileModuleLoader(dir))
for n := 1; ; n++ {
    p := parser.NewParser(lexer.NewLexer(readInput()))
    p.SetFilename(fmt.Sprintf("<repl:%d>", n))
    prog := p.ParseProgram()
    if p.Incomplete() { continue /* 続きを読む */ }
    if len(p.Diagnostics()) > 0 { report(p.Diagnostics()); continue }
    inf := base
    if last != nil {
        inf = last.NextAfter(done) // Next() では、実行されなかった文の宣言が残る
    }
    if err := inf.InferProgram(prog); err != nil {
        report(err)
        if last == nil { base = newBase() } // 失敗した推論器は使い回せない
        continue
    }
    res, err := ev.EvalNext(prog, inf)
    if last != nil { last.Compact() } // 忘れるとメモリが入力数の2乗で増える。早すぎると派生できない
    last, done = inf, res.Executed
    ...
}
```

```go
// les fmt
l := lexer.NewLexerWithOptions(src, lexer.Options{Comments: true, Tokens: true})
p := parser.NewParser(l)
prog := p.ParseProgram()
out := format(l.Tokens(), l.Comments()) // fmt 側の実装
if !astequal.Equal(prog, parse(out)) { return errChanged }
```

- 長所: 変更が小さく、1つずつ提出できる。既存の利用者に影響しない。
- 短所: 正しい手順が利用者の責任になる。上の REPL の例の注意書きは、試作か査読で実際に踏んだ失敗である。

### 案2: 既存の Code Analysis API を発展させる

`analysis.Snapshot` を中心に据え、前のスナップショットを渡せるようにし、評価へつなぐ。

```go
// REPL（仮のコード。この形の試作はしていない）
var prev *analysis.Snapshot
for n := 1; ; n++ {
    snap := analysis.Analyze(ctx, analysis.Input{
        URI: fmt.Sprintf("repl:%d", n), Source: readInput(), Previous: prev,
    })
    if snap.Incomplete() { continue }
    if snap.HasErrors() { report(snap.Diagnostics()); continue }
    res, err := ev.EvalSnapshot(snap)
    prev = snap.After(res.Executed)
}
```

```go
// les fmt（仮のコード）
snap := analysis.Analyze(ctx, analysis.Input{URI: uri, Source: src, SyntaxOnly: true})
out := format(snap.File(), snap.Tokens(), snap.Comments())
```

- 長所: 解析ツール、エディタ、REPL の入口が1つになる。位置とコメントの資産を使える。
- 短所: 「1ファイルを1回解析する」前提と、連続する入力が合わない。スナップショットは不変を約束するが、型検査器は AST を書き換え、サンクは AST を保持し続ける。参照の記録を入力ごとに替えると、誤った宣言に結びつく（実測）。REPL も fmt も使わない機能を先に公開することになる。

### 案3: 構文解析・型検査・評価・セッションを新しい型で完全に分ける

```go
// REPL（仮のコード）
env := check.NewEnv(check.Options{Loader: loader}) // 不変
rt := run.NewRuntime(run.Options{Stdin: in, Stdout: out, Loader: loader})
for n := 1; ; n++ {
    file := syntax.Parse(name(n), readInput(), syntax.Default)
    if file.Status == syntax.Incomplete { continue }
    unit, diags := env.Check(file) // env は変わらない
    if diags.HasErrors() { report(diags); continue }
    res := rt.Exec(unit)
    env = unit.EnvAfter(res.Executed)
}
```

```go
// les fmt（仮のコード）
file := syntax.Parse(name, src, syntax.Tokens|syntax.Comments)
out, err := format.File(file, format.Options{})
```

- 長所: 境界が型に現れる。環境が不変なら、巻き戻しは「使わない」だけで済む。
- 短所: 現行の型オブジェクトは不変ではない（ジェネリック型のキャッシュ、推論の途中の型）。本当に不変にするには型検査器の内部を大きく変える必要があり、6千行の推論器と評価器に並行する新しい型の体系を、利用者が1人もいない段階で維持することになる。

### 案4（推奨）: 案3の境界を、案1の部品で作る

- 構文の層: `parser.ParseFile` と診断・完了状態。fmt はここまでと字句のオプションだけに依存し、型検査と評価には依存しない。
- 検査と評価の層: 案1の部品（`Next`、`EvalNext` など）を**内部の部品**として既存のパッケージに置く。
- セッションの層: 手順を1か所に閉じ込めた薄い `session` パッケージ。REPL と CLI が使う。
- 新しい型の体系は作らない。案3へ進む必要が出たら、`session` の内側だけを置き換えられる。

```go
// REPL（試作の cmd/minirepl を短くしたもの。元のコードは台本入力のテストで動作を確認した）
r := bufio.NewReader(in) // プログラムの gets() と共有する
s := session.New(session.Config{Stdin: r, Stdout: out, Stderr: errOut})
var src strings.Builder
for n := 1; ; {
    line, readErr := r.ReadString('\n')
    src.WriteString(line)
    f := parser.ParseFile(fmt.Sprintf("<repl:%d>", n), src.String())
    more := f.Status() == parser.Incomplete || f.Status() == parser.Open
    if more && strings.TrimSpace(line) != "" && readErr == nil {
        continue // 続きを読む。空行で確定する規則は REPL 側が決める
    }
    n++
    switch o := s.Eval(f); o.Stage {
    case session.Syntax:
        report(f.Diagnostics)
    case session.Type, session.Runtime:
        fmt.Fprintln(errOut, o.Err)
    case session.Exit:
        return
    case session.OK:
        fmt.Fprintln(out, eval.PeekString(o.Value, eval.PeekOptions{}))
    }
    src.Reset()
    if readErr != nil { return }
}
```

```go
// les fmt（experiment/code-analysis-port の exp/fmtuse を短くしたもの。examples 11件で冪等・AST 一致を確認した。
// Format・SameParse・Comments は試作で、内部で字句のオプションを使う。公開する名前と置き場所は未定）
out := tokfmtlib.Format(src, true)
if d := corpus.SameParse(src, out); d != "" {
    return src, fmt.Errorf("result: %s", d) // 元のまま返す
}
if !slices.Equal(tokfmtlib.Comments(src), tokfmtlib.Comments(out)) {
    return src, errors.New("result: comments differ")
}
return out, nil
```

## 3. 比較表

| 観点 | 案1 部品だけ | 案2 Snapshot を発展 | 案3 全面的に分離 | 案4 部品＋薄いセッション |
| --- | --- | --- | --- | --- |
| 構文木と原文の所有権・寿命 | 利用者が持つ。サンクが AST を保持 | Snapshot が持つ。サンクと寿命が食い違う | File が持つ | File が持つ。クロージャとサンクが生きている間、その入力の AST も残る |
| コメント・括弧・範囲 | 字句のオプション | 最も揃っている | 作り直しか移植 | 必要になった順に既存ブランチから移す |
| 不完全と不正の区別 | 追加する | 追加する | 追加する | 追加する（`Status`） |
| 型環境と実行環境の整合 | 利用者が手順を守れば保てる | 新設計が必要 | 型で保証 | `session` が保証 |
| 検査済み入力の実行経路 | `EvalNext` | 新設 | `Exec(unit)` | `Session.Eval` だけ |
| 未検査実行 | 残る | 残る | なくせる | REPL には出さない。既存の `EvalProgram` は残す |
| 失敗時の状態 | 利用者の責任 | 未定 | 不変の環境 | 型エラーは全部取り消し、実行時エラーは完了した文まで確定 |
| Force しない表示 | `PeekString` | `PeekString` | `PeekString` | `PeekString`。Force するかどうかは REPL の操作にする |
| 長時間利用のメモリ | `Compact` を忘れると2乗 | スナップショットの連鎖が残る | 設計次第 | `session` が整理する。生きている入力の分だけ増える |
| CLI との共有 | 部品単位 | 解析だけ | 全面移行が必要 | CLI を `Session` の1入力として動かし、1,403件すべてで stdout・stderr・終了コードが一致（実測）。不足は5節 |
| 言語仕様の変更への追随 | 既存の検査器・評価器のまま | 副表の記録漏れが静かに起きる | 二重の型を直す | 既存の検査器・評価器のまま |
| 公開 API の保守負担 | 中（低水準の部品が公開になる） | 大 | 大 | 小〜中（利用者向けは `ParseFile`、`Session`、`PeekString`。`Next` などの部品も別パッケージから使うので、`internal/` に置かない限り公開になる） |
| 変更規模 | 小 | 大 | 最大 | 小〜中 |

案2と案3は試作していない。この2列は、ソースと案4の試作からの推定を含む。

## 4. 推奨案の要点

### 失敗と状態
- 構文エラー: 何も変わらない。
- 型エラー: その入力は1文も実行せず、型環境も元に戻す。1入力の中では一括実行と同じ規則になる。
- 実行時エラー: 完了した最上位の文まで、型と値の両方を残す。出力や書き込みは取り消せないので、起きた効果と残る束縛を合わせるため。
- 失敗した文の途中で起きた、既存の束縛への再代入と出力は残る。その文が新しく作った名前と、モジュール表の変更は取り消す。新しい名前を残すと、次の `q = gets()` が再代入とみなされて即時に評価され、入力を読む時点が変わる（査読で見つかった。`experiments/session/RESULTS.md`）。消した名前を捕まえていたクロージャは、呼ぶと `undefined identifier` になる。

### 表示
- 式だけの入力は、一括実行と同じ範囲まで評価する。`1 + 2` や `f(1)` は値になるが、`x = (1, 1 / 0)` の後の `x[0]` と `x[1]`、構造体の `p.a` は `<thunk>` のままになる。どこまで要求するかは仕様の判断が要る（7節）。
- 既定の表示は Force しない。出力全体の量にも上限を設ける。上限がないと、共有したタプルを7段重ねた小さな値の表示に25秒かかった。`String()` と `InspectValue` は、計算、出力、入力待ち、エラー、無限の計算を起こし得る。
- 値を見たいときは、利用者が `x!` や `print` で要求する。REPL が要求を代行する操作を足す場合も、別の明示的な操作にする。
- 名前だけの入力は、現行の評価規則では値を要求し、0引数の関数なら呼び出す。REPL が表示のために名前を調べるときは、評価ではなく `Session.Lookup` を使う。

### 過去の入力
- 入力ごとに推論結果・証拠（型検査器が、実行時の型の判定のために残す情報）・ファイル名を持ち、束縛表は共有する。過去の関数は自分の入力の名前で診断される。
- 診断に原文の行を添えるには、利用者が `File` を保持する。処理系は原文を抱え込まない。

### 内部の不変条件（試作で破れたもの）
- 型オブジェクトは入力間で共有され、書き換わる。ジェネリック型のキャッシュは、interface を名前だけで区別していた。
- 他のモジュールや入力で書かれた式と型名を、使う側の環境で解決する経路が2つある。どちらも現行の CLI でモジュール越しに起きる。
  - `init` の引数の既定値。
  - interface のメソッド署名の型名。`main` に無関係な `struct T` があるだけで、`m::Make() is m::I` が `true` から `false` に変わる。
- 型用と実行用のモジュールのキャッシュが食い違う。試作では、実行されなかったモジュールを型用のキャッシュから捨てて防いだ。
- これらは、`session` を作る前に個別の修正として直すべきものである。

### 変更前後の比較（実測。詳細は `experiments/session/RESULTS.md`）

| 項目 | 公開 API だけの試作 | 推奨案の試作 |
| --- | --- | --- |
| 同名構造体の区別 | 一括と違う | 一括と一致 |
| 型エラーの後 | 宣言が残り、失敗した `struct` を直せない | 残らない。直した定義が通る |
| 実行時エラーの後 | 未実行の宣言が型環境に残る | 完了した文だけが残る |
| 失敗したサンクの2回目 | 循環参照と誤報告 | 同じエラー。ただし失敗前の副作用は繰り返す |
| 過去の関数のエラー位置 | 実行中の入力の名前 | 定義した入力の名前 |
| import 後の型エラーとファイル書き換え | `Int` の変数に `String` が入る | 型エラーとして拒否 |
| 無限ループの中断 | 自プロセスへの SIGINT だけ | `Interrupt()` で止まる |
| `gets()` 待ちの中断 | できない | できない |

## 5. 推奨案の弱点

- ジェネリック型のキャッシュの修正で、組み込みのジェネリック interface をキャッシュしなくなる。多用する合成プログラムの型検査が 4.3〜6.5 ms から 5.7〜8.5 ms に増えた（実測）。CLI にもかかる費用である。
- `Next` の費用は最上位の束縛数に比例する。束縛10,000個で1入力あたり約2〜3ms増える（実測）。対話では問題にならないが、自動生成の入力列には向かない。
- 「入力ごとに証拠を分ける」正しさは、別の入力の AST を評価する経路を1つずつ押さえることに依存する。新しい構文が増えたときに漏れる可能性がある。
- `session` は利用者がまだ1人もいない抽象である。CLI を最初の利用者にしないと、使われないまま古びる。
- 実行済みのモジュールは再読み込みできない。関数本体の import を、型検査の後にファイルが書き換わってから実行すると、型と値が食い違う。
- 実行が始まる前の `Interrupt()` は捨てられる。
- CLI を移すには、`ProgramName`・`scriptName`・`Args` の指定、検査だけの実行（`-t`）、実行前の警告の受け取りが足りない。
- `gets()` の待ちは中断できない。中断と `exit(130)` も区別できない。
- 入力完了の判定は、行末で切った接頭辞13,889件では誤判定がなかったが、行の途中を含む107,811件では2.4%を「直らない」と誤った。改行ごとに判定する REPL では問題にならない。
- 案3より境界の保証が弱い。`eval` と `types` の低水準の部品を直接使えば、手順を破れる。

## 6. 現行方式を維持する選択

現行のまま、REPL を作らず `les fmt` だけを進める選択も成り立つ。

- Les は遅延評価で、対話の途中経過はプログラムの意味と食い違いやすい。スクリプト処理系としては、`les -e` と短いファイルの実行で足りるという立場は合理的である。
- 1プログラム限りの検査済み評価は、証拠の取り違えが起きない最も単純な設計である。複数入力へ広げたとたんに、型の取り違え、拒否した入力の影響の漏れ、評価順序の変化が見つかった。これは、現行の判断の正しさを裏付けている。
- この場合でも、構文診断の構造化、閉じていない文字列の検出、字句のオプション、比較器は fmt のために必要であり、下の実装順序の前半は無駄にならない。

## 7. 仕様の判断が必要な事項

| # | 論点 | 現行 | 選択肢と、設計者の暫定案 |
| --- | --- | --- | --- |
| 1 | 失敗したサンクの再評価 | 循環参照と報告する | 再試行（副作用を繰り返す）か、エラーを記憶（後から直せない）。暫定案は再試行。現行の CLI でも挙動が変わる（自作 Writer の中の実行時エラーが `Error` 値になって続く場合） |
| 2 | 入力をまたぐ再定義 | 一括と同じ規則なら、型の変更・`struct` の再定義は型エラー | 同じ規則を保つか、REPL だけ新しいスコープで隠すか。暫定案は同じ規則 |
| 3 | 実行時エラーの後に残る束縛 | 規定なし | 完了した文まで残すか、入力全体を戻すか。暫定案は前者 |
| 4 | 入力の終わりの自動 flush と、`signal::Catch` の解除 | プログラムの終わりに起きる | 入力ごとか、セッションの終わりか。暫定案は未定 |
| 5 | 閉じていない文字列 | 受理する | エラーにするか。暫定案はエラー |
| 6 | 本体のない `def f():` など | 受理する | REPL では続きを待つ。`if`・`for` の空の本体と合わせて、言語として受理を続けるかを判断 |
| 7 | `init` の既定値と、interface の署名の型名のスコープ | 使う側 | 定義側で解決するか。暫定案は定義側（関数の既定値と同じ） |
| 8 | 型検査器が AST を書き換えること | ブロック引数に型を書き込む | 副表に移すか。暫定案は移す |
| 9 | 式だけの入力と表示 | 一括実行の規則では `x[0]` は未評価のまま | REPL で最も外側だけ要求するか、要求しないか。表示は要求しない。暫定案は一括と同じ規則にし、`x[0]!` で要求する |
| 10 | 整形と改行コード | 規定なし | CRLF を保つか LF にそろえるか。整形の試作は LF に変える |
| 11 | `if` の本体での束縛 | 型検査は内側のスコープ、評価器は外側と同じスコープとして扱い、食い違う | 外側への再代入に合わせるか、内側だけの束縛にするか。暫定案は前者 |
| 12 | Go API の位置付け | `module les` で外部から直接は取得できない | 公開 API として互換性を約束するか、当面は実験的とするか。暫定案は後者 |

## 8. 実装順序と PR の単位

```mermaid
flowchart TD
  subgraph 不具合の修正
    B1["B1 init の既定値と interface 署名のスコープ"]
    B2["B2 閉じていない文字列"]
    B3["B3 失敗したサンクの誤診断"]
    B4["B4 ブロック引数の型を AST に書かない"]
    B5["B5 ジェネリック型のキャッシュの区別"]
    B6["B6 自己参照する interface の停止性"]
    B7["B7 if の本体のスコープ"]
  end
  subgraph 共用の構文層
    S1["S1 構文診断の構造化と完了状態"]
    S2["S2 字句のトークン範囲とコメント"]
  end
  subgraph fmt
    F1["F1 AST 比較器と、トークン列による les fmt"]
    F2["F2 ノード範囲と括弧、範囲整形"]
  end
  subgraph REPL
    R1["R1 Force しない表示"]
    R2["R2 入力ごとの検査済み評価と session、CLI の移行"]
    R3["R3 中断"]
    R4["R4 端末の REPL"]
  end
  B2 --> S1
  S2 --> F1 --> F2
  B2 --> F1
  S1 --> F1
  B1 & B3 & B5 & B6 & B7 --> R2
  S1 --> R2
  B4 --> R2
  R1 & R2 & R3 --> R4
```

- B1〜B7 は、REPL を作らなくても意味のある独立した修正。B1、B3、B5、B6、B7 は、現行の CLI で症状を再現した。B6 を直さないと、1つの入力で REPL のプロセスごと落ちる。B1 は2つの PR に分ける。
- 判断を待たずに始められるのは、B5、B6、S2、R1。B1 は判断7、B2 は判断5、B3 は判断1、B4 は判断8、B7 は判断11、S1 は判断5と6を待つ。F1 は判断10、R2 は判断1〜4と9を待つ。
- S1 と S2 は互いに独立。S1 は CLI のエラー出力を変えない。
- F1 は型検査と評価に触れない。REPL の判断を待たずに進められる。
- R2 が最も大きい。CLI を `session` に移すところまでを1つの単位にし、差分検査を添える。
