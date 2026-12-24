#!/bin/sh
# usage (in the directory with the test binaries):
#   sh probe.sh <tree> <go|les|file> <depth> <nest> <stack MiB, 0 = default> [virtual memory KB]
# For KIND=file, FILE names the program. T is the time limit in seconds.
ulimit -v ${6:-4000000}
o=$(KIND=$2 DEPTH=$3 NEST=$4 STACK=$5 timeout -k 5 ${T:-120} ./$1.test -test.run '^TestProbe$' -test.v 2>&1); rc=$?
printf '%-5s ' $1
echo "$o" | grep -E "^PROBE" || echo "$2 depth=$3 nest=$4: rc=$rc $(echo "$o" | grep -E 'fatal error|cannot allocate' | head -2 | tr '\n' ' ')"
