package eval

import (
	"fmt"
	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
	"strings"
	"testing"
)

func runCheckedLesCode(code string) (string, error) {
	p := parser.NewParser(lexer.NewLexer(code))
	prog := p.ParseProgram()
	if len(p.Errors()) != 0 {
		return "", fmt.Errorf("%s", p.Errors()[0])
	}
	inf := types.NewInferencer()
	inf.EnableTypeEvidence()
	if err := inf.InferProgram(prog); err != nil {
		return "", err
	}
	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)
	_, err := ev.EvalCheckedProgram(prog, inf)
	return strings.TrimSpace(out.String()), err
}

// These workloads include parsing/inference/evaluation, as in CLI execution.
func BenchmarkTypeEvidenceWorkloads(b *testing.B) {
	for _, tc := range []struct{ name, code, want string }{
		{"fib", `def fib(n: Int) -> Int:
    if n < 2:
        n
    else:
        fib(n-1) + fib(n-2)
print fib(27), "\n"
`, "196418"},
		{"is", `struct Box[T]:
    val: T
b = Box(val: 42)
i = 0
count = 0
for i < 200000:
    if b is Box[Int]:
        count = count + 1
    i = i + 1
print count, "\n"
`, "200000"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				got, err := runCheckedLesCode(tc.code)
				if err != nil || got != tc.want {
					b.Fatalf("got %q (%v), want %q", got, err, tc.want)
				}
			}
		})
	}
}
