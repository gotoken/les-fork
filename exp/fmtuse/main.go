// Command fmtuse formats a program from standard input using only what a user
// of the packages has. The result is written only if it parses to the same tree
// and keeps the comments; otherwise the input is written unchanged and the exit
// status is 1.
package main

import (
	"fmt"
	"io"
	"os"
	"slices"

	"les/exp/corpus"
	"les/exp/tokfmtlib"
)

// format returns the formatted source, or src and the reason for keeping it.
func format(src string) (out string, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = src, fmt.Errorf("formatter failed: %v", r)
		}
	}()
	// Comparing src with itself reports its syntax errors.
	if d := corpus.SameParse(src, src); d != "" {
		return src, fmt.Errorf("input: %s", d)
	}
	out = tokfmtlib.Format(src, true)
	if d := corpus.SameParse(src, out); d != "" {
		return src, fmt.Errorf("result: %s", d)
	}
	if !slices.Equal(tokfmtlib.Comments(src), tokfmtlib.Comments(out)) {
		return src, fmt.Errorf("result: comments differ")
	}
	return out, nil
}

func main() {
	src, err := io.ReadAll(os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fmtuse:", err)
		os.Exit(1)
	}
	out, err := format(string(src))
	io.WriteString(os.Stdout, out)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fmtuse:", err)
		os.Exit(1)
	}
}
