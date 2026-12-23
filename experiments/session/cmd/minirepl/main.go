// Command minirepl is a minimal read-eval-print loop over pkg/session. A line
// that needs more input, or leaves a block open, is continued; an empty line
// ends the input. There are no commands of its own.
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"les/pkg/eval"
	"les/pkg/parser"
	"les/pkg/session"
)

// run reads inputs from in until it ends and returns the exit code. The program
// reads from the same buffered reader, so that it does not take later inputs.
func run(in io.Reader, out, errOut io.Writer) int {
	r := bufio.NewReader(in)
	s := session.New(session.Config{Stdin: r, Stdout: out, Stderr: errOut})
	var src strings.Builder
	for n := 1; ; {
		prompt := "> "
		if src.Len() > 0 {
			prompt = ". "
		}
		fmt.Fprint(errOut, prompt)
		line, readErr := r.ReadString('\n')
		src.WriteString(line)
		blank := strings.TrimSpace(line) == ""
		f := parser.ParseFile(fmt.Sprintf("<repl:%d>", n), src.String())
		more := f.Status() == parser.Incomplete || f.Status() == parser.Open
		if more && !blank && readErr == nil {
			continue
		}
		if strings.TrimSpace(src.String()) != "" {
			n++
			o := s.Eval(f)
			for _, w := range o.Warnings {
				fmt.Fprintln(errOut, "Type Warning:", w)
			}
			switch o.Stage {
			case session.Syntax:
				for _, d := range f.Diagnostics {
					fmt.Fprintf(errOut, "Syntax Error: %s:%d: %s at col %d\n", f.Name, d.Pos.Line, d.Message, d.Pos.Col)
				}
			case session.Type:
				fmt.Fprintln(errOut, "Type Error:", o.Err)
			case session.Runtime:
				fmt.Fprintln(errOut, "Runtime Error:", o.Err)
			case session.Exit:
				return o.Err.(*eval.ExitError).Code
			case session.OK:
				if v := eval.PeekString(o.Value, eval.PeekOptions{}); v != "()" {
					fmt.Fprintln(out, v)
				}
			}
		}
		src.Reset()
		if readErr != nil {
			return 0
		}
	}
}

func main() { os.Exit(run(os.Stdin, os.Stdout, os.Stderr)) }
