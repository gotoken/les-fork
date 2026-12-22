#!/bin/sh
# Run from the exp directory. Alternates the two binaries to spread out drift.
ulimit -v 6000000
for i in 1 2 3 4 5 6; do
  for t in before after; do
    ./bin/$t.test -test.run '^$' -test.bench '^BenchmarkExp' -test.benchmem -test.count 1 -test.timeout 500s >> raw/bench_$t.txt 2>&1 || echo "FAILED round $i $t" >> raw/bench_errors.txt
  done
  echo "round $i done" >> raw/bench_progress.txt
done
echo end >> raw/bench_progress.txt
