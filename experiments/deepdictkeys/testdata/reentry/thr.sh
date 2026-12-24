#!/bin/sh
# usage: sh thr.sh <tree> <kind> <depth> <stack MiB> <lo> <hi> [virtual memory KB]
# Largest nest without a fatal exit, by bisection to about 2%. lo must succeed
# and hi must fail.
here=$(dirname "$0")
t=$1 k=$2 d=$3 s=$4 lo=$5 hi=$6 v=${7:-4000000}
last=
while [ $((hi-lo)) -gt $((lo/50+1)) ]; do
  m=$(((lo+hi)/2)); o=$(sh $here/probe.sh $t $k $d $m $s $v)
  if echo "$o" | grep -q '^[a-z0-9]* *PROBE'; then lo=$m; else hi=$m; last=$o; fi
done
echo "$t $k depth=$d stack=${s}MiB: ok up to $lo, dies at $hi: $(echo "$last" | sed 's/.*: rc=/rc=/' | cut -c1-80)"
