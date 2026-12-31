# 外した件と再現例

出力は、基点 `9b3e68a` の CLI と最小版の CLI で実際に動かしたもの。`x.les` の `V()` は `"s"`、`a/x.les` の `V()` は `1` を返し、読み込むと `[x]`、`[a/x]` を出力する。ファイルは `$WORK/min64/ex/`、再実行は `python3 fu.py`。

## 1. 同じ名前の付け直し（`#65`）

型検査は書いた位置、実行は最後の束縛を使う。F1c だけは最小版で悪くなる。`option-rebind.diff`（`min.patch` の上に当てる。4行減る）を当てると3つとも期待どおりになるが、`#65` の判断なので入れていない。

### F1a 同名の付け直し（遅延）

```python
import x
n: String = x::V()
import "a/x" as x
print n
```

期待: `s`。型は String

- 基点: 終了コード 0、出力 `[x][a/x]1` 
- 最小版: 終了コード 0、出力 `[x][a/x]1` 

### F1b 同名の付け直し（関数）

```python
import x
def f() -> String: x::V()
import "a/x" as x
n: String = f()
print n
```

期待: `s`

- 基点: 終了コード 0、出力 `[x][a/x]1` 
- 最小版: 終了コード 0、出力 `[x][a/x]1` 

### F1c 付け直しで、基点では偶然正しかったもの

```python
import "a/x" as x
n: Int = x::V()
import x
print n
```

期待: `1`

- 基点: 終了コード 0、出力 `[a/x]1` 
- 最小版: 終了コード 0、出力 `[a/x][x]s` 

## 2. 関数内だけで import したモジュールを外で使う

型検査器が、どのスコープにもない名前を、最後に import されたもので受け入れる。型の注釈だけに使う、今動くプログラムがあるので残した。

### F2a 関数内だけの import を外の値に使う

```python
def f() -> Int:
    import "a/x" as m
    m::V()
print f(), m::V()
```

期待: 型検査で拒否

- 基点: 終了コード 1、出力 `[a/x]` Runtime Error: fu3.les:4: module 'm' not found or not imported at col 12
- 最小版: 終了コード 1、出力 `[a/x]` Runtime Error: fu3.les:4: module 'm' not found or not imported at col 12

### F2b 同上。後の import で別のモジュールになる

```python
def f() -> String:
    import x
    x::V()
def g() -> String: x::V()
import "a/x"
n: String = g()
print n
```

期待: 型検査で拒否

- 基点: 終了コード 0、出力 `[a/x]1` 
- 最小版: 終了コード 0、出力 `[a/x]1` 

## 3. 遅延した `is`・`match` の interface 名

型名は文字列で引くので、位置を使えない。構造体は型検査の結果を使うので正しい。

### F3 遅延した `is` の interface 名

```python
import "o/i"
struct S:
    P: Int
    def Foo(self) -> Int: 1
    def Bar(self) -> Int: 2
def f(v): v is i::Sub
import i
print f(S(P: 1))
```

期待: `false`（書いた位置の i は o/i）

- 基点: 終了コード 0、出力 `false` Type Warning: fu5.les:6: Unknown type of parameter 'v' in function 'f' at col 7
- 最小版: 終了コード 0、出力 `true` Type Warning: fu5.les:6: Unknown type of parameter 'v' in function 'f' at col 7

## 4. Go API

- `RegisterModule` は、同じ環境で import が導入した名前を、後から置き換える。基点と同じ。`SetModuleLoader` で `import "a/x" as host` を動かした後に `host` を登録し、`GetModule("host")` を引くと、基点・最小版とも登録したほうが返る。
- `ImportStmt.Names` と `CanonicalModulePath` の公開は、必要になったときに別に決める。

## 5. ソースを読んだだけのもの（未実行）

- `pkg/eval/bufio_module.go` は、主プログラムで `io` という名前のモジュールを引く。`io` を別のモジュールに使うと、標準入出力の判定が外れる可能性がある。
- `pkg/eval/eval.go` の、埋め込み interface が見つからないときに全モジュールから同名を探す処理は、順序が決まらない。

# 切り離せず、最小版に入れたもの

依頼者が切り離せるか確認するよう求めた件のうち、次の2つは、動きの変化も含めて入っている。理由は `min-design.md` の2章。

### F4 公開 interface が非公開 interface を埋め込む

```python
import pv
struct S:
    P: Int
    def Foo(self) -> Int: 1
    def Bar(self) -> Int: 2
def g(z): z is pv::Sub
print g(S(P: 1))
```

期待: `true`

- 基点: 終了コード 0、出力 `false` Type Warning: fu6.les:6: Unknown type of parameter 'z' in function 'g' at col 7
- 最小版: 終了コード 0、出力 `true` Type Warning: fu6.les:6: Unknown type of parameter 'z' in function 'g' at col 7

### F5 シンボリックリンクで2回初期化

```python
import x as p
import y2 as q
print p::V(), q::V()
```

期待: `[x]ss`

- 基点: 終了コード 0、出力 `[x][x]ss` 
- 最小版: 終了コード 0、出力 `[x]ss` 

