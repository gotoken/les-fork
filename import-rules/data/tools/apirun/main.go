// apirun evaluates the given files one after another with Evaluator.EvalProgram
// (no checked inference) on ONE evaluator. Public API only.
//
//	-loader file   FileModuleLoader on the directory of the first input
//	-loader path   custom loader: every path is a module with V = the path string; calls are counted
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"les/pkg/eval"
	"les/pkg/lexer"
	"les/pkg/parser"
)

func main() {
	kind := flag.String("loader", "file", "")
	host := flag.Bool("host", false, "register a host module named host with V = \"host\"")
	flag.Parse()
	ev := eval.NewEvaluator()
	var calls []string
	switch *kind {
	case "file":
		l := eval.NewFileModuleLoader(filepath.Dir(flag.Arg(0)))
		if *host {
			env := eval.NewEnvironment(nil)
			env.RegisterModule(&eval.ModuleValue{Name: "host", Exports: map[string]eval.Value{"V": eval.StringValue("host")}})
			l.SetParentEnv(env)
			ev.SetModuleLoader(l.Load)
		} else {
			ev.SetFileModuleLoader(l)
		}
	case "path":
		ev.SetModuleLoader(func(p string) (*eval.ModuleValue, error) {
			calls = append(calls, p)
			return &eval.ModuleValue{Name: filepath.Base(p), Exports: map[string]eval.Value{"V": eval.StringValue(p)}}, nil
		})
	}
	code := 0
	for i, f := range flag.Args() {
		b, err := os.ReadFile(f)
		if err != nil {
			panic(err)
		}
		p := parser.NewParser(lexer.NewLexer(string(b)))
		p.SetFilename(filepath.Base(f))
		prog := p.ParseProgram()
		if len(p.Errors()) > 0 {
			fmt.Println("syntax", p.Errors())
			code = 2
			continue
		}
		if _, err := ev.EvalProgram(prog); err != nil {
			fmt.Printf("<input %d error: %v>", i+1, err)
			code = 1
		}
	}
	if *kind == "path" {
		fmt.Printf(" <loader calls: %q>", calls)
	}
	os.Exit(code)
}
