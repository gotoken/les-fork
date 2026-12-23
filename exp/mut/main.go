package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"les/pkg/eval"
	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

func main() {
	fs, _ := filepath.Glob("examples/*.les")
	for _, f := range fs {
		if strings.Contains(f, "2048") {
			continue
		}
		b, _ := os.ReadFile(f)
		pa := parser.NewParser(lexer.NewLexer(string(b)))
		pr := pa.ParseProgram()
		pb := parser.NewParser(lexer.NewLexer(string(b)))
		q := pb.ParseProgram()
		inf := types.NewInferencer()
		inf.EnableTypeEvidence()
		inf.SetModuleLoader(types.NewFileModuleLoader("examples").Load)
		e1 := inf.InferProgram(pr)
		s1 := reflect.DeepEqual(pr, q)
		var e2 error
		if e1 == nil {
			ev := eval.NewEvaluator()
			ev.SetOutput(io.Discard)
			ev.SetInput(strings.NewReader("1\n"))
			ev.SetFileModuleLoader(eval.NewFileModuleLoader("examples"))
			_, e2 = ev.EvalCheckedProgram(pr, inf)
		}
		fmt.Println(f, "infer-unchanged", s1, "eval-unchanged", reflect.DeepEqual(pr, q), e1 != nil, e2 != nil)
	}
}
