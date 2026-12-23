#!/bin/sh
# usage: bench3.sh pattern benchtime rounds out   (interleaves the three trees)
ulimit -v 4000000
i=0; : > "$4"
while [ $i -lt $3 ]; do
  for t in base prev final; do timeout -k 5 500 ./$t.test -test.run '^$' -test.bench "$1" -test.benchtime "$2" >> "$4" || echo "FAILED $t round $i" >> "$4"; done
  i=$((i+1))
done
