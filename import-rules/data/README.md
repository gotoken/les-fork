# データと再実行

- `tools/` 使い捨てのスクリプト。`cases/cases.py` 判定例の定義（ソースは `cases/<id>/`）。
- `classification/static.jsonl` 静的な分類（1行＝1つの文字列・ファイル・コードブロック）。`runtime.jsonl` は全テスト実行時にパーサーへ渡った入力と import（`runtime-events.jsonl` は分類前）。`corpus-f2.txt` は既存入力への両案の判定、`tokcheck.txt` はトークン数との照合。
- `out/results.jsonl`・`results.txt` 判定例の実測（`base*`＝9b3e68a、`trial*`＝b8cd5b7。`-t` は型検査だけ、`-api` は `EvalProgram`）と予測 `a`・`b`、`check`/`model` は `f2check` の判定。`t`・`check_tail` は「パスの末尾だけ」の案の予測と判定。予測 `!version`・`!missing` は実行時に決まるもの。ファイルを書く例があるため、毎回コピーした場所で実行する。

ROOT は `i65/`。GOTOOLCHAIN=local GOFLAGS=-buildvcs=false。

1. `base/`・`trial/`・`rec/` に 9b3e68a・b8cd5b7・9b3e68a を `git archive` で展開。
2. `tools/{impscan,scanstatic,scanrec,f2check,tokcheck,apirun}` を `base/zz/` に、`apirun` を `trial/zz/` にもコピー。
3. 静的: `cd base && go run ./zz/scanstatic . > ../data/classification/static.jsonl`、集計は `tools/summ_static.py`。
4. 実行時: `python3 -I data/tools/recorder/apply.py rec`、`cd rec && LES_REC=<events.jsonl> go test -p 1 -count=1 ./...`、`cd base && go run ./zz/scanrec <events> > runtime.jsonl`、集計は `tools/summ_runtime.py runtime.jsonl static.jsonl`。
5. 判定例: `les-base`・`les-trial`（`./cmd/les`）、`api-base`・`api-trial`（`./zz/apirun`）、`f2check` を ROOT に作り、`python3 -I data/cases/cases.py run . > data/out/results.jsonl`、`tools/show.py`。
6. 既存入力の判定: `f2check [-names current|tail] -corpus data/classification/runtime.jsonl`。
7. 原稿: `tools/report.src.md` を直し、`python3 -I data/tools/build_report.py .` で `report.md` を作り直す。公開前の点検は `python3 -I data/tools/lint.py report.md`。
