// Command minirepl is the smallest driver for the persistent session: it reads
// lines from stdin and submits them at an empty line or at EOF. It has no line
// editing, history or terminal handling.
//
// The program's stdin is the same buffered reader as the REPL's, so a demanded
// gets() consumes the lines that follow the submitting empty line. Nothing is
// read until the value is demanded, which can be several inputs later; the
// prompt therefore does not tell whether the next line goes to the REPL or to
// the program.
//
// Display of the last value never forces it. Note that evaluating a bare name
// is itself a demand in Les, so typing "x" evaluates x (and calls it if it is a
// function).
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"les/pkg/ast"
	"replapi"
)

func main() {
	in := bufio.NewReader(os.Stdin)
	s := replapi.NewPersistent(replapi.Options{Input: in})
	var buf strings.Builder
	for n := 1; ; {
		if buf.Len() == 0 {
			fmt.Printf("%d> ", n)
		} else {
			fmt.Print(".. ")
		}
		line, err := in.ReadString('\n')
		if err != nil && err != io.EOF {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		blank := strings.TrimSpace(line) == ""
		if !blank {
			buf.WriteString(strings.TrimRight(line, "\r\n") + "\n")
		}
		if (blank || err == io.EOF) && buf.Len() > 0 {
			submit(s, buf.String())
			buf.Reset()
			n++
		}
		if err == io.EOF {
			return
		}
	}
}

func submit(s *replapi.Persistent, src string) {
	res := s.Eval(src)
	for _, w := range res.Warnings {
		fmt.Println("warning:", w)
	}
	fmt.Print(res.Output)
	if res.Output != "" && !strings.HasSuffix(res.Output, "\n") {
		fmt.Println()
	}
	if res.Err != nil {
		fmt.Printf("%s: %v\n", res.Stage, res.Err)
		return
	}
	prog, _ := replapi.Parse(src, "")
	if n := len(prog.Body); n > 0 {
		if _, ok := prog.Body[n-1].(*ast.ExprStmt); ok {
			if v := replapi.Display(res.Value, replapi.Limits{}); v != "()" {
				fmt.Println("=>", v)
			}
		}
	}
}
