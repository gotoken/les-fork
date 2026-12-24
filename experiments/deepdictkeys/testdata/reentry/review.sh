#!/bin/sh
# usage: sh review.sh <directory with les-<tree> and <tree>.test> <tree>...
# The two nested-construction inputs under an 8 MiB Go stack.
HERE=$(cd "$(dirname "$0")" && pwd)
cd "$1" || exit 1; shift
ulimit -v 4000000
for levels in 150 100; do
  key="f(n - 1)"; i=0
  while [ $i -lt $levels ]; do key="($key, 0)"; i=$((i+1)); done
  for n in 1 120; do
    printf 'def f(n: Int) -> Bool:\n    if n == 0:\n        false\n    else:\n        d = {}\n        d.Has(%s)\nprint f(%s)\n' "$key" $n > review.les
    for t in "$@"; do
      o=$(timeout -k 5 60 ./les-$t review.les 2>&1); rc=$?
      echo "les $t levels=$levels f($n): rc=$rc $(echo "$o" | grep -E '^(true|false)$|fatal error' | head -1)"
    done
  done
done
here=$HERE
for n in 1 10; do for t in "$@"; do sh "$here/probe.sh" $t go 4000 $n 8; done; done
