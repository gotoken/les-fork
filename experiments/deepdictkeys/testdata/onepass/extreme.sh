#!/bin/sh
# usage: extreme.sh tree kind n leafbytes
ulimit -v 4000000
printf '%-5s ' "$1"
out=$(KIND=$2 N=$3 LEAF=$4 timeout -k 5 90 ./$1.test -test.run '^TestExtreme$' -test.v 2>&1); rc=$?
echo "$out" | grep -E "^$2 n=|fatal error|out of memory|cannot allocate" | head -2
[ $rc -eq 0 ] || echo "  ($2 n=$3 leaf=$4: exit $rc)"
