#!/bin/sh
# usage: sh maxstack.sh <throwaway copy of a tree> <output binary>
# Builds the les command with debug.SetMaxStack(8 MiB) added at startup.
set -e
cat > "$1/cmd/les/zz_maxstack.go" <<'GO'
package main

import "runtime/debug"

func init() { debug.SetMaxStack(8 << 20) }
GO
out=$(realpath -m "$2")
cd "$1" && go build -o "$out" ./cmd/les
