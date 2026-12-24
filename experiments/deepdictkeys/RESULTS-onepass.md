# 1回の走査で書くエンコードの計測と照合

三版:

- `base` = 9b3e68a (修正前)
- `prev` = 910fa68 (最初の修正)
- `final` = この文書を書いた時点の提出候補 (6f02da14915086b58446b233081255461fea8a1f)。後の版は `RESULTS-reentry.md`。1回の走査で書き、入れ子の長さと64バイト以上の型引数は最後の複写で差し込む。

環境: Go 1.27.5 linux/amd64、2コア・約7GiB。生の出力は含めていない。

## 照合と性質テスト

- `TestDiffRandom` (`DIFF_N=30000`): prev と 67,923 回、base と 50,786 回 (浅い値 43,852、61〜100段 6,934) 比較し不一致 0。
  比較対象はキーと Type、エラー文面、panic、Force と `String()` の順序、`TypeArgs`、thunk の状態。
  prev との比較のうち101段超 15,697 回、4085〜4105段 120 回。`TestDiffPrefixWidths` も成功。
- `TestDiffGeneric` (`DIFF_GENERIC_N=20000`、ジェネリック構造体の鎖): prev と 40,000 回、base と 26,666 回で不一致 0。
  64バイト以上の型引数を持つ値は 2,813 回。
- 感度: 長さの桁の誤り、先行 Force、上限の1段ずれ、型引数の長さの加算漏れ、型引数の添字の誤り、共有を循環と誤認、の6変異をすべて検出。
- P1〜P7 (シード 20261223): final は失敗 0。base は P2 1,650、P6mutation 21、P7 508 (いずれも深い値のみ)。
  P5 の出力 20,000 行は base と final で一致 (SHA-256 161e9d54…)。

## コミットするテストの変異検査

53変異のうち52件でテストが失敗する。生き残る1件は `out.Grow` で差し込む分の長さを足さないもの。
これは複写前に確保する容量を変えるだけで、`strings.Builder` が不足分を伸ばすため、キーは変わらない (等価変異)。

内訳: 上限 4、循環の判定と記号 4、子のエラーの握りつぶし 5、panic 値 1、評価器の8経路 16、旧条件への部分的な戻し 3、
長さの桁と記録の位置 15 (上の等価変異を含む)、型引数の差し込み 5。

## 三版の時間と割り当て

三版を交互に実行。浅い入力は n=14 (50ms)、深い入力は n=5 (60ms)。
開始時の load average は約3で、ns/op の振れは大きい。版の間の比を見ること。B/op と allocs/op は負荷の影響をほぼ受けない。
base の102段以上は切り詰めた誤ったキーを作る時間なので、同じ条件の比較ではない。

| case | variant | ns/op median (min..max) | B/op | allocs | key len | n |
|---|---|--:|--:|--:|--:|--:|
| Int | base | 34 (30..50) | 8 | 1 | 6 | 14 |
| String | base | 17 (16..21) | 0 | 0 | 12 | 14 |
| Tuple2 | base | 226 (190..334) | 56 | 3 | 20 | 14 |
| Dict | base | 636 (529..1,051) | 384 | 8 | 40 | 14 |
| Struct | base | 465 (359..623) | 128 | 5 | 42 | 14 |
| TupleOfStructs | base | 1,282 (1,001..1,698) | 472 | 14 | 107 | 14 |
| Chain0002 | base | 536 (409..811) | 176 | 7 | 36 | 14 |
| Chain0003 | base | 896 (667..1,456) | 344 | 11 | 55 | 14 |
| Chain0005 | base | 1,426 (1,077..2,054) | 568 | 17 | 93 | 14 |
| Chain0010 | base | 4,316 (3,051..6,557) | 2,456 | 41 | 192 | 14 |
| Int | prev | 38 (32..66) | 8 | 1 | 6 | 14 |
| String | prev | 18 (17..30) | 0 | 0 | 12 | 14 |
| Tuple2 | prev | 207 (197..344) | 56 | 3 | 20 | 14 |
| Dict | prev | 567 (531..1,075) | 384 | 8 | 40 | 14 |
| Struct | prev | 387 (362..604) | 128 | 5 | 42 | 14 |
| TupleOfStructs | prev | 1,072 (1,008..1,642) | 472 | 14 | 107 | 14 |
| Chain0002 | prev | 427 (404..702) | 176 | 7 | 36 | 14 |
| Chain0003 | prev | 697 (646..1,151) | 344 | 11 | 55 | 14 |
| Chain0005 | prev | 1,147 (1,066..1,612) | 568 | 17 | 93 | 14 |
| Chain0010 | prev | 3,456 (3,012..5,758) | 2,456 | 41 | 192 | 14 |
| Int | final | 26 (21..40) | 8 | 1 | 6 | 14 |
| String | final | 5 (5..6) | 0 | 0 | 12 | 14 |
| Tuple2 | final | 192 (168..240) | 56 | 3 | 20 | 14 |
| Dict | final | 644 (504..832) | 384 | 8 | 40 | 14 |
| Struct | final | 400 (345..510) | 128 | 5 | 42 | 14 |
| TupleOfStructs | final | 1,048 (885..1,312) | 424 | 10 | 107 | 14 |
| Chain0002 | final | 443 (382..772) | 184 | 6 | 36 | 14 |
| Chain0003 | final | 571 (505..922) | 232 | 7 | 55 | 14 |
| Chain0005 | final | 966 (827..1,520) | 456 | 9 | 93 | 14 |
| Chain0010 | final | 2,494 (2,118..3,959) | 1,664 | 19 | 192 | 14 |

| case | variant | ns/op median (min..max) | B/op | allocs | key len | n |
|---|---|--:|--:|--:|--:|--:|
| Tuple1x1MiB | base | 460,755 (222,126..642,916) | 1,056,832 | 5 | 1,048,601 | 5 |
| Chain0050 | base | 37,167 (25,091..63,863) | 36,648 | 212 | 992 | 5 |
| Chain0100 | base | 128,739 (88,301..154,016) | 129,984 | 418 | 2,041 | 5 |
| Chain0200 | base | 124,038 (84,204..151,950) | 130,617 | 419 | 2,068 | 5 |
| Chain0500 | base | 132,152 (82,538..164,370) | 130,617 | 419 | 2,068 | 5 |
| Chain1000 | base | 128,670 (82,154..155,061) | 130,617 | 419 | 2,068 | 5 |
| Chain2000 | base | 122,936 (81,155..158,511) | 130,617 | 419 | 2,068 | 5 |
| Chain4096 | base | 127,178 (77,648..149,038) | 130,617 | 419 | 2,068 | 5 |
| Chain1000_64KiB | base | 117,861 (87,996..139,278) | 130,617 | 419 | 2,068 | 5 |
| Shared10 | base | 442,793 (333,145..573,343) | 344,064 | 3,837 | 19,719 | 5 |
| Shared15 | base | 15,989,863 (11,341,117..18,269,341) | 16,036,078 | 122,879 | 631,851 | 5 |
| Chain150_Shared15 | base | 137,291 (86,253..155,342) | 130,617 | 419 | 2,068 | 5 |
| Generic100_first | base | 902,191 (586,674..1,080,105) | 1,330,429 | 2,159 | 28,952 | 5 |
| Generic100_again | base | 1,001,125 (524,179..1,487,330) | 1,179,087 | 860 | 28,952 | 5 |
| Generic400_first | base | 6,238,361 (3,853,608..8,392,845) | 10,299,598 | 6,033 | 180,725 | 5 |
| Generic400_again | base | 5,102,850 (2,951,112..7,130,213) | 9,369,198 | 827 | 180,725 | 5 |
| Tuple1x1MiB | prev | 418,158 (228,435..624,083) | 1,056,832 | 5 | 1,048,601 | 5 |
| Chain0050 | prev | 37,799 (27,889..46,605) | 36,648 | 212 | 992 | 5 |
| Chain0100 | prev | 114,984 (92,494..188,469) | 129,984 | 418 | 2,041 | 5 |
| Chain0200 | prev | 473,374 (294,535..629,967) | 480,209 | 822 | 4,141 | 5 |
| Chain0500 | prev | 2,434,945 (1,512,672..2,840,851) | 2,918,278 | 2,033 | 10,462 | 5 |
| Chain1000 | prev | 6,960,222 (4,996,209..8,627,167) | 11,350,323 | 4,038 | 21,462 | 5 |
| Chain2000 | prev | 32,738,596 (20,042,878..38,498,060) | 47,172,392 | 8,050 | 43,462 | 5 |
| Chain4096 | prev | 123,288,461 (70,101,082..145,598,009) | 195,391,832 | 16,453 | 89,574 | 5 |
| Chain1000_64KiB | prev | 56,207,742 (27,129,605..61,740,122) | 81,206,301 | 4,021 | 87,537 | 5 |
| Shared10 | prev | 501,772 (341,318..640,726) | 344,064 | 3,837 | 19,719 | 5 |
| Shared15 | prev | 15,971,485 (11,882,430..19,302,447) | 16,036,078 | 122,879 | 631,851 | 5 |
| Chain150_Shared15 | prev | 74,827,194 (40,622,686..92,334,514) | 111,899,272 | 123,485 | 635,301 | 5 |
| Generic100_first | prev | 911,738 (663,953..1,048,913) | 1,330,338 | 2,159 | 28,952 | 5 |
| Generic100_again | prev | 1,234,793 (560,055..1,337,969) | 1,179,102 | 860 | 28,952 | 5 |
| Generic400_first | prev | 29,844,242 (19,357,672..35,611,856) | 59,589,986 | 8,517 | 416,509 | 5 |
| Generic400_again | prev | 21,789,083 (17,236,826..32,207,263) | 58,659,669 | 3,311 | 416,509 | 5 |
| Tuple1x1MiB | final | 238,870 (230,950..636,360) | 1,056,832 | 5 | 1,048,601 | 5 |
| Chain0050 | final | 10,814 (10,485..14,796) | 8,320 | 67 | 992 | 5 |
| Chain0100 | final | 23,811 (21,638..37,685) | 18,536 | 122 | 2,041 | 5 |
| Chain0200 | final | 45,701 (43,354..71,384) | 39,576 | 227 | 4,141 | 5 |
| Chain0500 | final | 120,747 (115,310..204,525) | 117,672 | 535 | 10,462 | 5 |
| Chain1000 | final | 278,857 (252,178..392,342) | 248,552 | 1,044 | 21,462 | 5 |
| Chain2000 | final | 591,568 (546,043..1,006,731) | 551,512 | 2,058 | 43,462 | 5 |
| Chain4096 | final | 1,269,167 (1,116,132..1,802,825) | 1,092,424 | 4,175 | 89,574 | 5 |
| Chain1000_64KiB | final | 331,228 (312,226..592,845) | 460,953 | 1,050 | 87,537 | 5 |
| Shared10 | final | 172,209 (154,709..227,798) | 135,160 | 287 | 19,719 | 5 |
| Shared15 | final | 5,658,641 (5,475,366..8,748,521) | 5,865,369 | 8,250 | 631,851 | 5 |
| Chain150_Shared15 | final | 5,784,988 (5,711,891..9,304,135) | 5,878,442 | 8,406 | 635,301 | 5 |
| Generic100_first | final | 180,429 (173,728..229,838) | 217,518 | 1,613 | 28,952 | 5 |
| Generic100_again | final | 53,838 (49,787..78,672) | 66,526 | 316 | 28,952 | 5 |
| Generic400_first | final | 847,459 (834,521..1,577,367) | 1,490,727 | 6,427 | 416,509 | 5 |
| Generic400_again | final | 272,992 (266,086..511,840) | 565,238 | 1,229 | 416,509 | 5 |

## 大きな入力 (別プロセス、すべて仮想メモリ制限 `ulimit -v 4000000` あり)

各1回 (共有20段は3回)。RSS は `VmHWM`。`stack` は測定中の `StackSys` の差。
`v3` の行は型引数の差し込みを後回しにする前の版で、比較のために残した。

```
base  generic n=400 leaf=0 time=3.57ms alloc=10.3MB rss_peak=13136 kB stack=0.1MB keylen=180725 
prev  generic n=400 leaf=0 time=23.73ms alloc=59.6MB rss_peak=14400 kB stack=0.1MB keylen=416509 
v3    generic n=400 leaf=0 time=1.34ms alloc=3.4MB rss_peak=12380 kB stack=1.6MB keylen=416509 
final generic n=400 leaf=0 time=1.09ms alloc=1.5MB rss_peak=10328 kB stack=1.0MB keylen=416509 
base  generic n=4096 leaf=0 time=53.83ms alloc=155.9MB rss_peak=114488 kB stack=1.0MB keylen=2047418 
prev  generic n=4096 leaf=0 time=15.89453s alloc=57764.3MB rss_peak=389012 kB stack=0.1MB keylen=42124300 
v3    generic n=4096 leaf=0 time=121.01ms alloc=308.6MB rss_peak=234448 kB stack=2.1MB keylen=42124300 
final generic n=4096 leaf=0 time=37.14ms alloc=93.4MB rss_peak=103560 kB stack=2.1MB keylen=42124300 
base  generic n=15000 leaf=0 time=373.44ms alloc=1158.0MB rss_peak=974272 kB stack=8.4MB keylen=7553977 
prev  generic n=15000 leaf=0 time=329.3ms alloc=1047.0MB rss_peak=935208 kB stack=8.4MB keylen=0 panic: dictionary key nesting depth exceeded (4096)
v3    generic n=15000 leaf=0 time=693.71ms alloc=2208.8MB rss_peak=1746992 kB stack=4.2MB keylen=0 panic: dictionary key nesting depth exceeded (4096)
final generic n=15000 leaf=0 time=238.29ms alloc=766.4MB rss_peak=757976 kB stack=16.8MB keylen=0 panic: dictionary key nesting depth exceeded (4096)
base  generic n=20000 leaf=0 time=654.12ms alloc=2212.0MB rss_peak=1844668 kB stack=8.4MB keylen=10078980 
prev  generic n=20000 leaf=0 time=589.47ms alloc=2072.7MB rss_peak=1733620 kB stack=8.4MB keylen=0 panic: dictionary key nesting depth exceeded (4096)
v3    runtime: out of memory: cannot allocate 234881024-byte block (2461696000 in use)
fatal error: out of memory
  (generic n=20000 leaf=0: exit 2)
final generic n=20000 leaf=0 time=469.92ms alloc=1689.2MB rss_peak=1551176 kB stack=16.8MB keylen=0 panic: dictionary key nesting depth exceeded (4096)
prev  chain n=1 leaf=50000000 time=48ms alloc=50.0MB rss_peak=105308 kB stack=0.0MB keylen=50000026 
final chain n=1 leaf=50000000 time=41.9ms alloc=50.0MB rss_peak=105588 kB stack=0.0MB keylen=50000026 
prev  chain n=2 leaf=50000000 time=77.89ms alloc=100.0MB rss_peak=154080 kB stack=0.0MB keylen=50000051 
final chain n=2 leaf=50000000 time=78.51ms alloc=100.0MB rss_peak=154328 kB stack=0.0MB keylen=50000051 
prev  chain n=20 leaf=50000000 time=275.12ms alloc=1000.1MB rss_peak=203272 kB stack=0.0MB keylen=50000501 
final chain n=20 leaf=50000000 time=79.68ms alloc=100.0MB rss_peak=154376 kB stack=0.0MB keylen=50000501 
prev  chain n=4096 leaf=0 time=81.08ms alloc=195.4MB rss_peak=18800 kB stack=0.1MB keylen=89574 
prev  chain n=4096 leaf=1000000 time=1.35397s alloc=4320.0MB rss_peak=37172 kB stack=0.2MB keylen=1098305 
final chain n=4096 leaf=0 time=1.82ms alloc=1.1MB rss_peak=11768 kB stack=2.1MB keylen=89574 
final chain n=4096 leaf=1000000 time=4.52ms alloc=4.3MB rss_peak=15692 kB stack=2.1MB keylen=1098305 
prev  shared n=20 leaf=0 time=377.03ms alloc=687.9MB rss_peak=91572 kB stack=0.0MB keylen=20220163 
prev  shared n=20 leaf=0 time=380.89ms alloc=687.9MB rss_peak=90448 kB stack=0.1MB keylen=20220163 
prev  shared n=20 leaf=0 time=385.85ms alloc=687.9MB rss_peak=91840 kB stack=0.0MB keylen=20220163 
final shared n=20 leaf=0 time=207.52ms alloc=211.8MB rss_peak=120612 kB stack=0.0MB keylen=20220163 
final shared n=20 leaf=0 time=205.12ms alloc=211.8MB rss_peak=120784 kB stack=0.0MB keylen=20220163 
final shared n=20 leaf=0 time=204.8ms alloc=211.8MB rss_peak=131328 kB stack=0.0MB keylen=20220163 
prev  shared n=22 leaf=0 time=1.49445s alloc=3030.0MB rss_peak=345092 kB stack=0.0MB keylen=80880751 
prev  shared n=24 leaf=0 time=6.39212s alloc=13233.5MB rss_peak=1374996 kB stack=0.0MB keylen=323523105 
final shared n=22 leaf=0 time=821.54ms alloc=816.0MB rss_peak=481184 kB stack=0.0MB keylen=80880751 
final shared n=24 leaf=0 time=3.13863s alloc=3456.7MB rss_peak=1671924 kB stack=0.0MB keylen=323523105 
```

- ジェネリック20000段: `v3` は `fatal error: out of memory`。final は prev と同じく上限エラーになる。
- 共有の多い値の最大 RSS は final が prev より大きい (20段で約1.3倍、24段で約1.2倍)。

## Les のプログラムでの確認 (`ulimit -v 4000000`)

- 2000段の `Box` を10回重ねた値を `d.Has` に渡す: base は `false`、prev と final は上限エラー、`v3` は out of memory。
- 4000段のキーを作る途中で次のキー作成に入る再帰: 上限はキーごとに数えるので合算されない。
  200重では base と final (と `v3`) が成功し、prev は stack overflow。300重と1000重では base だけが成功し、ほかは stack overflow。
  base は101段より下を評価しないため再帰が起きない。

## 検証

- gofmt (変更・追加したファイル)、`go vet ./...`、`go test -count=1 ./...`: 1.27.5 と 1.26.12 で成功。
- `go test -race -count=1 ./...`: 1.27.5 で全パッケージ成功。1.26.12 の race は未実施。
- windows/amd64、darwin/amd64、darwin/arm64: build と vet が成功。実行はしていない。
- `GOOS=js GOARCH=wasm`: `pkg/eval/signal_module.go` の `syscall.SIGHUP` が未定義で失敗する (base と prev も同じ)。
