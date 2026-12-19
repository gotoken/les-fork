package eval

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

func runLesCode(code string) (string, error) {
	l := lexer.NewLexer(code)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		return "", fmt.Errorf("%s", p.Errors()[0])
	}

	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)
	_, err := ev.EvalProgram(prog)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out.String()), nil
}

// MVP Test 1: Basic expressions & print driving demand
func TestMVP1_PrintAndExpressions(t *testing.T) {
	code := `x = 10 + 20
print x`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if out != "30" {
		t.Fatalf("expected '30', got %q", out)
	}
}

func TestEvalUnaryPlus(t *testing.T) {
	code := `x = +42
y = +(-10)
print x, " ", y`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if out != "42 -10" {
		t.Fatalf("expected '42 -10', got %q", out)
	}
}

func TestArgsAndProgramName(t *testing.T) {
	code := `print ProgramName, " ", scriptName, " ", Args.Len(), " ", Args[0], " ", Args[1]`
	l := lexer.NewLexer(code)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}

	ev := NewEvaluator()
	ev.SetProgramName("main.les")
	ev.SetScriptName("/path/to/main.les")
	ev.SetArgs([]string{"foo", "bar"})

	var out strings.Builder
	ev.SetOutput(&out)

	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("eval error: %v", err)
	}

	expected := "main.les /path/to/main.les 2 foo bar"
	if out.String() != expected {
		t.Fatalf("expected %q, got %q", expected, out.String())
	}
}

func TestScriptLine(t *testing.T) {
	code := `
line1 = scriptLine
def foo():
    scriptLine

line4 = foo()
print line1, " ", line4
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	expected := "2 4"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

// nonCompReader implements io.Reader with a value receiver and a slice field, making the struct non-comparable.
type nonCompReader struct {
	data  []byte
	pos   *int
	dummy []int // makes struct non-comparable
}

func (r nonCompReader) Read(p []byte) (int, error) {
	if *r.pos >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[*r.pos:])
	*r.pos += n
	return n, nil
}

type countingReader struct {
	readCount int
}

func (r *countingReader) Read(p []byte) (int, error) {
	r.readCount++
	return 0, io.EOF
}

type partialErrReader struct {
	data []byte
	err  error
}

func (r *partialErrReader) Read(p []byte) (int, error) {
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, r.err
}

func TestBuiltinGets(t *testing.T) {
	code := `
# Test gets deferred action (only reads when demanded)
l1 = gets()
l2 = gets()

# At this point, l1 and l2 are thunks.
# Demand l1 first, then l2:
print "Line1: ", l1, "\n"
print "Line2: ", l2, "\n"

# EOF test
l3 = gets()
print "Line3 is Nil: ", l3 is Nil, "\n"
`
	l := lexer.NewLexer(code)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}

	ev := NewEvaluator()
	fakeInput := strings.NewReader("hello\r\nworld\n")
	ev.SetInput(fakeInput)

	var out strings.Builder
	ev.SetOutput(&out)

	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("eval error: %v", err)
	}

	expected := "Line1: hello\nLine2: world\nLine3 is Nil: true\n"
	if out.String() != expected {
		t.Fatalf("expected %q, got %q", expected, out.String())
	}

	// Test standalone CR is preserved
	ev2 := NewEvaluator()
	ev2.SetInput(strings.NewReader("value\r\nstandalone\r"))
	var out2 strings.Builder
	ev2.SetOutput(&out2)
	code2 := `
l1 = gets()
l2 = gets()
print l1, "|", l2
`
	prog2 := parser.NewParser(lexer.NewLexer(code2)).ParseProgram()
	if _, err := ev2.EvalProgram(prog2); err != nil {
		t.Fatalf("eval error with standalone CR: %v", err)
	}
	expected2 := "value|standalone\r"
	if out2.String() != expected2 {
		t.Fatalf("expected %q, got %q", expected2, out2.String())
	}

	// Test non-comparable reader (struct containing slice, passed as value) does not panic
	pos := 0
	ncReader := nonCompReader{
		data:  []byte("line from non-comp reader\n"),
		pos:   &pos,
		dummy: []int{1, 2, 3},
	}
	evNonComp := NewEvaluator()
	evNonComp.SetInput(ncReader)
	var outNonComp strings.Builder
	evNonComp.SetOutput(&outNonComp)
	codeNonComp := `print gets()`
	progNonComp := parser.NewParser(lexer.NewLexer(codeNonComp)).ParseProgram()
	if _, err := evNonComp.EvalProgram(progNonComp); err != nil {
		t.Fatalf("unexpected error with non-comparable reader: %v", err)
	}
	if outNonComp.String() != "line from non-comp reader" {
		t.Fatalf("expected %q, got %q", "line from non-comp reader", outNonComp.String())
	}

	// Test unused gets() performs zero reads (lazy demand-driven)
	cr := &countingReader{}
	evLazy := NewEvaluator()
	evLazy.SetInput(cr)
	codeLazy := `
x = gets()
y = gets()
`
	progLazy := parser.NewParser(lexer.NewLexer(codeLazy)).ParseProgram()
	if _, err := evLazy.EvalProgram(progLazy); err != nil {
		t.Fatalf("unexpected error with unused gets: %v", err)
	}
	if cr.readCount != 0 {
		t.Fatalf("expected 0 reads for undemanded gets(), got %d", cr.readCount)
	}

	// Test non-EOF read error propagation even with partial data
	pr := &partialErrReader{
		data: []byte("partial"),
		err:  errors.New("i/o error"),
	}
	evErr := NewEvaluator()
	evErr.SetInput(pr)
	codeErr := `x = gets(); print x`
	progErr := parser.NewParser(lexer.NewLexer(codeErr)).ParseProgram()
	if _, err := evErr.EvalProgram(progErr); err == nil {
		t.Fatalf("expected error from gets() with partial error reader, got nil")
	} else if !strings.Contains(err.Error(), "i/o error") || strings.Contains(err.Error(), "Error: i/o error") {
		t.Fatalf("expected plain 'i/o error' without double Error prefix, got %v", err)
	}

	// Test shared buffer between gets() and io::Stdin.Read
	codeMixed := `import io
l = gets()
rest = io::Stdin.Read(5)
print l, "|", rest.String()
`
	evMixed := NewEvaluator()
	evMixed.SetInput(strings.NewReader("hello\nworld12345"))
	var outMixed strings.Builder
	evMixed.SetOutput(&outMixed)
	progMixed := parser.NewParser(lexer.NewLexer(codeMixed)).ParseProgram()
	if _, err := evMixed.EvalProgram(progMixed); err != nil {
		t.Fatalf("eval error mixed: %v", err)
	}
	expectedMixed := "hello|world"
	if outMixed.String() != expectedMixed {
		t.Fatalf("expected %q, got %q", expectedMixed, outMixed.String())
	}
}

func TestIOReaderInterface(t *testing.T) {
	code := `import io

stdin = io::Stdin
isReader = stdin is io::Reader
isCloser = stdin is io::Closer
isReadCloser = stdin is io::ReadCloser

print isReader, " ", isCloser, " ", isReadCloser
`
	l := lexer.NewLexer(code)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}

	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)

	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("eval error: %v", err)
	}

	expected := "true true true"
	if out.String() != expected {
		t.Fatalf("expected %q, got %q", expected, out.String())
	}
}

func TestForLoopAndBreak(t *testing.T) {
	code := `
sum = 0
# Test infinite for with break and continue
for:
    sum = sum + 1
    if sum == 2:
        continue
    if sum >= 5:
        break
    print sum, " "
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	// sum 1 is printed, sum 2 continued, sum 3 and 4 printed, sum 5 breaks
	expected := "1 3 4"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestForLoopWithCondition(t *testing.T) {
	code := `
i = 0
for i < 3:
    print i, " "
    i = i + 1
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	expected := "0 1 2"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestForLoopEcho(t *testing.T) {
	code := `
for:
    line = gets()
    if line is Nil:
        break
    print line, "\n"
`
	l := lexer.NewLexer(code)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}

	ev := NewEvaluator()
	ev.SetInput(strings.NewReader("line 1\nline 2\nline 3\n"))
	var out strings.Builder
	ev.SetOutput(&out)

	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("eval error: %v", err)
	}

	expected := "line 1\nline 2\nline 3\n"
	if out.String() != expected {
		t.Fatalf("expected %q, got %q", expected, out.String())
	}
}

// MVP Test 2: Lazy Fibonacci stream and take n elements
func TestMVP2_LazyFibonacciStream(t *testing.T) {
	code := `def fib(a, b):
    (a, fib(b, a + b))

def take(n, s):
    n <= 0 ? () : (s[0], take(n - 1, s[1]))

print take(5, fib(0, 1))`

	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	// Expected: (0, (1, (1, (2, (3, ())))))
	expected := "(0, (1, (1, (2, (3, ())))))"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

// MVP Test 3: Lazy parameter evaluation (unused divergent/error arguments are never computed)
func TestMVP3_LazyUnusedArguments(t *testing.T) {
	code := `def choose(first, second):
    first

# 1 / 0 is a division by zero error if evaluated.
# Because second is unused, it must NOT evaluate or panic.
print choose(42, 1 / 0)`

	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if out != "42" {
		t.Fatalf("expected '42', got %q", out)
	}
}

func TestModuleAccessEvaluation(t *testing.T) {
	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)

	// Register dummy module 'math' with public Add and private sub
	mathMod := &ModuleValue{
		Name: "math",
		Exports: map[string]Value{
			"Add": &BuiltinFunc{
				Name: "Add",
				Fn: func(args []Value) (Value, error) {
					a := Force(args[0]).(IntValue)
					b := Force(args[1]).(IntValue)
					return a.Add(b), nil
				},
			},
			"sub": &BuiltinFunc{
				Name: "sub",
				Fn: func(args []Value) (Value, error) {
					return NewIntValue(0), nil
				},
			},
		},
	}
	ev.globalEnv.RegisterModule(mathMod)

	// 1. Access public member math::Add
	code := `print math::Add(10, 20)`
	l := lexer.NewLexer(code)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("eval public module member failed: %v", err)
	}
	if strings.TrimSpace(out.String()) != "30" {
		t.Fatalf("expected 30, got %q", out.String())
	}

	// 2. Access private member math::sub should fail with error
	codeErr := `print math::sub(10, 20)`
	l2 := lexer.NewLexer(codeErr)
	p2 := parser.NewParser(l2)
	prog2 := p2.ParseProgram()
	_, err2 := ev.EvalProgram(prog2)
	if err2 == nil {
		t.Fatalf("expected error accessing private member math::sub, got nil")
	}
}

func TestEvalIsExpr(t *testing.T) {
	code := `
x = 42
y = "hello"
r1 = (x is Int) ? 1 : 0
r2 = (y is Int) ? 1 : 0
r3 = (x is Int | String) ? 1 : 0
print r1, r2, r3
`
	var out strings.Builder
	ev := NewEvaluator()
	ev.SetOutput(&out)

	l := lexer.NewLexer(code)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("eval is expr failed: %v", err)
	}
	expected := "101"
	if strings.TrimSpace(out.String()) != expected {
		t.Fatalf("expected %q, got %q", expected, out.String())
	}
}

func TestEvalMatchExpr(t *testing.T) {
	code := `
def classify(v):
    match v:
        case Int:
            print "number:", v
            print "\n"
        case String:
            print "string:", v
            print "\n"
        case _:
            print "other"
            print "\n"

classify 100
classify "les"
classify true
`
	var out strings.Builder
	ev := NewEvaluator()
	ev.SetOutput(&out)

	l := lexer.NewLexer(code)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("eval match expr failed: %v", err)
	}
	expected := "number:100\nstring:les\nother"
	if strings.TrimSpace(out.String()) != expected {
		t.Fatalf("expected %q, got %q", expected, out.String())
	}
}

func TestEvalNil(t *testing.T) {
	code := `
x = nil
print x is Nil, 42 is Nil
print "\n"

match x:
    case nil:
        print "got nil"
        print "\n"
    case _:
        print "other"
        print "\n"
`
	var out strings.Builder
	ev := NewEvaluator()
	ev.SetOutput(&out)

	l := lexer.NewLexer(code)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("eval nil failed: %v", err)
	}
	expected := "truefalse\ngot nil"
	if strings.TrimSpace(out.String()) != expected {
		t.Fatalf("expected %q, got %q", expected, out.String())
	}
}

func TestEvalVariadicFunction(t *testing.T) {
	code := `
def my_print(prefix: String, *args):
    print prefix, args
    print "\n"

my_print "zero:"
my_print "two:", 1, 2
`
	var out strings.Builder
	ev := NewEvaluator()
	ev.SetOutput(&out)

	l := lexer.NewLexer(code)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("eval variadic func failed: %v", err)
	}
	expected := "zero:()\ntwo:(1, 2)"
	if strings.TrimSpace(out.String()) != expected {
		t.Fatalf("expected %q, got %q", expected, out.String())
	}
}

func TestEvalTuplePatternMatching(t *testing.T) {
	code := `
def fib(a: Int, b: Int):
    (a, fib(b, a + b))

s = fib(0, 1)

match s:
    case (first, rest):
        print "first:", first
        print "\n"
        match rest:
            case (second, rest2):
                print "second:", second
                print "\n"
                match rest2:
                    case (third, _):
                        print "third:", third
                        print "\n"

nums = (10, 20, 30, 40)
match nums:
    case (h, second, ...tail):
        print "head:", h, "second:", second, "tail:", tail
        print "\n"
`
	var out strings.Builder
	ev := NewEvaluator()
	ev.SetOutput(&out)

	l := lexer.NewLexer(code)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("eval tuple pattern matching failed: %v", err)
	}
	expected := "first:0\nsecond:1\nthird:1\nhead:10second:20tail:(30, 40)"
	if strings.TrimSpace(out.String()) != expected {
		t.Fatalf("expected %q, got %q", expected, out.String())
	}
}

func TestEvalUnpackAssignment(t *testing.T) {
	code := `
def fib(a: Int, b: Int):
    (a, fib(b, a + b))

s = fib(0, 1)

# Paren unpacked assignment on stream
(f0, s1) = s
(f1, s2) = s1
(f2, _) = s2
print "fibs:", f0, f1, f2
print "\n"

# Splat unpack assignment without parens
h, ...tail = (100, 200, 300)
print "splat:", h, tail
print "\n"
`
	var out strings.Builder
	ev := NewEvaluator()
	ev.SetOutput(&out)

	l := lexer.NewLexer(code)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("eval unpack assignment failed: %v", err)
	}
	expected := "fibs:011\nsplat:100(200, 300)"
	if strings.TrimSpace(out.String()) != expected {
		t.Fatalf("expected %q, got %q", expected, out.String())
	}
}

func TestEvalTypeMethod(t *testing.T) {
	code := `
print (42).Type()
print "\n"
print (1,).Type()
print "\n"
print (1, 2).Type()
print "\n"
print "les".Type()
print "\n"
print true.Type()
print "\n"
print nil.Type()
print "\n"
print ().Type()
print "\n"
`
	var out strings.Builder
	ev := NewEvaluator()
	ev.SetOutput(&out)

	l := lexer.NewLexer(code)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("eval type method failed: %v", err)
	}
	expected := "Int\n(Int)\n(Int, Int)\nString\nBool\nNil\n()"
	if strings.TrimSpace(out.String()) != expected {
		t.Fatalf("expected %q, got %q", expected, out.String())
	}

	// Non-forcing tuple type tests:
	codeNonForcing := `
def get_val(x):
    x

t1 = (1, 1 / 0)
print t1.Type()
print "\n"
t2 = (get_val(42),)
print t2.Type()
print "\n"
_ = t2[0]!
print t2.Type()
`
	var out2 strings.Builder
	ev2 := NewEvaluator()
	ev2.SetOutput(&out2)
	l2 := lexer.NewLexer(codeNonForcing)
	p2 := parser.NewParser(l2)
	prog2 := p2.ParseProgram()
	if len(p2.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p2.Errors())
	}
	_, err = ev2.EvalProgram(prog2)
	if err != nil {
		t.Fatalf("eval non-forcing tuple type failed: %v", err)
	}
	expected2 := "(Int, Int)\n(Unknown)\n(Int)"
	if strings.TrimSpace(out2.String()) != expected2 {
		t.Fatalf("expected %q, got %q", expected2, out2.String())
	}

	// Dict type tests:
	codeDictType := `
print ({}).Type()
print "\n"
print ({"key": "value"}).Type()
print "\n"
print ({1: 10, 2: 20}).Type()
print "\n"
print ({"a": 1, 2: "b"}).Type()
print "\n"
d_lazy = {"k": 1 / 0}
print d_lazy.Type()
print "\n"
def get_dyn(x):
    x
d_unk = {"a": get_dyn(10)}
print d_unk.Type()
print "\n"
_ = d_unk["a"]!
print d_unk.Type()
`
	var out3 strings.Builder
	ev3 := NewEvaluator()
	ev3.SetOutput(&out3)
	l3 := lexer.NewLexer(codeDictType)
	p3 := parser.NewParser(l3)
	prog3 := p3.ParseProgram()
	if len(p3.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p3.Errors())
	}
	_, err = ev3.EvalProgram(prog3)
	if err != nil {
		t.Fatalf("eval dict type failed: %v", err)
	}
	expected3 := "{Unknown: Unknown}\n{String: String}\n{Int: Int}\n{Int | String: Int | String}\n{String: Int}\n{String: Unknown}\n{String: Int}"
	if strings.TrimSpace(out3.String()) != expected3 {
		t.Fatalf("expected %q, got %q", expected3, out3.String())
	}

	// Direct argument nested dict and tuple type inference:
	codeDirectNested := `
print ({"outer": {"inner": 1}}).Type()
print "\n"
print (((1 / 0), (2 > 1) ? 1 : "a")).Type()
`
	var out4 strings.Builder
	ev4 := NewEvaluator()
	ev4.SetOutput(&out4)
	l4 := lexer.NewLexer(codeDirectNested)
	p4 := parser.NewParser(l4)
	prog4 := p4.ParseProgram()
	if len(p4.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p4.Errors())
	}
	_, err = ev4.EvalProgram(prog4)
	if err != nil {
		t.Fatalf("eval direct nested failed: %v", err)
	}
	expected4 := "{String: {String: Int}}\n(Int, Int | String)"
	if strings.TrimSpace(out4.String()) != expected4 {
		t.Fatalf("expected %q, got %q", expected4, out4.String())
	}
}

func TestPutsFunction(t *testing.T) {
	code := `
def puts_each(items):
    (head, ...tail) = items
    print head
    if head is String && head.Len() > 0 && head[-1] == "\n":
        ()
    else:
        print "\n"
    if tail.Len() > 0:
        puts_each(tail)

def puts(*args):
    if args.Len() == 0:
        print "\n"
    else:
        puts_each(args)

puts()
puts
puts "hello"
puts "already\n"
puts "a", "b\n", 42
`
	var out strings.Builder
	ev := NewEvaluator()
	ev.SetOutput(&out)

	l := lexer.NewLexer(code)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("eval puts failed: %v", err)
	}
	expected := "\n\nhello\nalready\na\nb\n42\n"
	if out.String() != expected {
		t.Fatalf("expected %q, got %q", expected, out.String())
	}
}

func TestFirstClassAndHigherOrderFunctions(t *testing.T) {
	code := `
def double(x):
    x * 2

# Assign function to variable
f = double
res = f(21)
print "f(21)=", res, "\n"

# Higher-order function
def apply(fn, val):
    fn(val)

res2 = apply(f, 100)
print "apply=", res2, "\n"
`
	var out strings.Builder
	ev := NewEvaluator()
	ev.SetOutput(&out)

	l := lexer.NewLexer(code)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("eval higher order failed: %v", err)
	}
	expected := "f(21)=42\napply=200\n"
	if out.String() != expected {
		t.Fatalf("expected %q, got %q", expected, out.String())
	}
}

func TestEvalLambdaExpr(t *testing.T) {
	code := `
# 1-line lambda
inc = |x|: x + 1
print inc(41), "\n"

# multi-line lambda block
complex_fn = |x|:
    y = x * 2
    y + 10
print complex_fn(5), "\n"

# 0-arg lambda
thunk = ||: "magic"
print thunk(), "\n"

# passed directly into higher-order function
def run(fn, a, b):
    fn(a, b)

print run(|x, y|: x * y, 6, 7), "\n"

# closure capturing outer variable
base = 100
adder = |x|: base + x
print adder(23), "\n"
`
	var out strings.Builder
	ev := NewEvaluator()
	ev.SetOutput(&out)

	l := lexer.NewLexer(code)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("eval lambda failed: %v", err)
	}
	expected := "42\n20\nmagic\n42\n123\n"
	if out.String() != expected {
		t.Fatalf("expected %q, got %q", expected, out.String())
	}
}

func TestExitBuiltin(t *testing.T) {
	testCases := []struct {
		name     string
		code     string
		wantCode int
		wantOut  string
	}{
		{
			name:     "bare exit identifier",
			code:     "exit",
			wantCode: 0,
		},
		{
			name:     "exit call 0 args",
			code:     "exit()",
			wantCode: 0,
		},
		{
			name:     "exit with int",
			code:     "exit 42",
			wantCode: 42,
		},
		{
			name:     "exit with true",
			code:     "exit true",
			wantCode: 0,
		},
		{
			name:     "exit with false",
			code:     "exit false",
			wantCode: 1,
		},
		{
			name: "exit halts execution immediately",
			code: `
print "before\n"
exit 7
print "after\n"
`,
			wantCode: 7,
			wantOut:  "before\n",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var out strings.Builder
			ev := NewEvaluator()
			ev.SetOutput(&out)

			l := lexer.NewLexer(tc.code)
			p := parser.NewParser(l)
			prog := p.ParseProgram()
			if len(p.Errors()) > 0 {
				t.Fatalf("parser errors: %v", p.Errors())
			}

			_, err := ev.EvalProgram(prog)
			if err == nil {
				t.Fatalf("expected ExitError, got nil")
			}
			exitErr, ok := err.(*ExitError)
			if !ok {
				t.Fatalf("expected *ExitError, got %T (%v)", err, err)
			}
			if exitErr.Code != tc.wantCode {
				t.Fatalf("expected exit code %d, got %d", tc.wantCode, exitErr.Code)
			}
			if tc.wantOut != "" && out.String() != tc.wantOut {
				t.Fatalf("expected output %q, got %q", tc.wantOut, out.String())
			}
		})
	}
}

func TestReturnInFunction(t *testing.T) {
	tests := []struct {
		name    string
		code    string
		wantVal string
	}{
		{
			name: "return with value",
			code: `
def foo():
    return 42
    100
foo()
`,
			wantVal: "42",
		},
		{
			name: "return without value returns empty tuple",
			code: `
def bar():
    return
    100
bar()
`,
			wantVal: "()",
		},
		{
			name: "early return inside if",
			code: `
def check(x):
    if x > 0:
        return "positive"
    "non-positive"
(check(5), check(-2))
`,
			wantVal: `(positive, non-positive)`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := lexer.NewLexer(tt.code)
			p := parser.NewParser(l)
			prog := p.ParseProgram()
			if len(p.Errors()) > 0 {
				t.Fatalf("parser errors: %v", p.Errors())
			}

			ev := NewEvaluator()
			val, err := ev.EvalProgram(prog)
			if err != nil {
				t.Fatalf("eval error: %v", err)
			}
			if val.String() != tt.wantVal {
				t.Fatalf("expected %q, got %q", tt.wantVal, val.String())
			}
		})
	}
}

func TestBreakInClosure(t *testing.T) {
	tests := []struct {
		name    string
		code    string
		wantVal string
	}{
		{
			name: "break with value in lambda",
			code: `
f = |x|:
    if x == 1:
        break 100
    200
(f(1), f(2))
`,
			wantVal: "(100, 200)",
		},
		{
			name: "break without value",
			code: `
f = ||:
    break
f()
`,
			wantVal: "()",
		},
		{
			name: "nested closures inner break",
			code: `
outer = ||:
    inner = ||:
        break "inner"
    (inner(), "outer")
outer()
`,
			wantVal: `(inner, outer)`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := lexer.NewLexer(tt.code)
			p := parser.NewParser(l)
			prog := p.ParseProgram()
			if len(p.Errors()) > 0 {
				t.Fatalf("parser errors: %v", p.Errors())
			}

			ev := NewEvaluator()
			val, err := ev.EvalProgram(prog)
			if err != nil {
				t.Fatalf("eval error: %v", err)
			}
			if val.String() != tt.wantVal {
				t.Fatalf("expected %q, got %q", tt.wantVal, val.String())
			}
		})
	}
}

func TestNonLocalReturn(t *testing.T) {
	tests := []struct {
		name    string
		code    string
		wantVal string
	}{
		{
			name: "return inside closure exits enclosing def",
			code: `
def outer():
    fn = |x|:
        if x == 1:
            return 999
        0
    fn(1)
    100
outer()
`,
			wantVal: "999",
		},
		{
			name: "non-local return passes through higher-order function",
			code: `
def runTwice(f):
    f(1)
    f(2)
    10

def caller():
    runTwice() do |x|:
        if x == 1:
            return 777
        0
    20
caller()
`,
			wantVal: "777",
		},
		{
			name: "nested lambda non-local return to def",
			code: `
def test():
    f1 = ||:
        f2 = ||:
            return 42
        f2()
        1
    f1()
    2
test()
`,
			wantVal: "42",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := lexer.NewLexer(tt.code)
			p := parser.NewParser(l)
			prog := p.ParseProgram()
			if len(p.Errors()) > 0 {
				t.Fatalf("parser errors: %v", p.Errors())
			}

			ev := NewEvaluator()
			val, err := ev.EvalProgram(prog)
			if err != nil {
				t.Fatalf("eval error: %v", err)
			}
			if val.String() != tt.wantVal {
				t.Fatalf("expected %q, got %q", tt.wantVal, val.String())
			}
		})
	}
}

func TestTopLevelReturn(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		wantCode int
	}{
		{
			name:     "bare return is exit 0",
			code:     "return\n",
			wantCode: 0,
		},
		{
			name:     "return with int code",
			code:     "return 42\n",
			wantCode: 42,
		},
		{
			name:     "return true is exit 0",
			code:     "return true\n",
			wantCode: 0,
		},
		{
			name:     "return false is exit 1",
			code:     "return false\n",
			wantCode: 1,
		},
		{
			name: "top-level lambda non-local return acts as exit",
			code: `
f = ||:
    return 123
f()
`,
			wantCode: 123,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := lexer.NewLexer(tt.code)
			p := parser.NewParser(l)
			prog := p.ParseProgram()
			if len(p.Errors()) > 0 {
				t.Fatalf("parser errors: %v", p.Errors())
			}

			ev := NewEvaluator()
			_, err := ev.EvalProgram(prog)
			if err == nil {
				t.Fatalf("expected ExitError, got nil")
			}
			exitErr, ok := err.(*ExitError)
			if !ok {
				t.Fatalf("expected *ExitError, got %T (%v)", err, err)
			}
			if exitErr.Code != tt.wantCode {
				t.Fatalf("expected exit code %d, got %d", tt.wantCode, exitErr.Code)
			}
		})
	}
}

func TestEvalStruct(t *testing.T) {
	tests := []struct {
		name    string
		code    string
		wantVal string
	}{
		{
			name: "basic struct with named args and default value",
			code: `
struct Point:
    x: Int
    y: Int = 100

p = Point(x: 10)
(p.x, p.y)
`,
			wantVal: "(10, 100)",
		},
		{
			name: "struct with positional arguments",
			code: `
struct Point:
    x: Int
    y: Int

p = Point(10, 20)
(p.x, p.y)
`,
			wantVal: "(10, 20)",
		},
		{
			name: "struct method with implicit receiver and direct field access",
			code: `
struct Counter:
    count: Int

    def Inc(delta):
        count + delta

    def GetSelf():
        self.count

c = Counter(count: 42)
(c.Inc(8), c.GetSelf())
`,
			wantVal: "(50, 42)",
		},
		{
			name: "functional copy-on-write update",
			code: `
struct Point:
    x: Int
    y: Int

p1 = Point(1, 2)
p2 = Point(p1, x: 10)
(p1.x, p1.y, p2.x, p2.y)
`,
			wantVal: "(1, 2, 10, 2)",
		},
		{
			name: "struct embedding with promoted fields and methods",
			code: `
struct Person:
    name: String
    age: Int

    def Greet():
        "Hello " + name

struct Employee:
    Person
    role: String

    def Details():
        name + ": " + role

e = Employee(Person(name: "Alice", age: 30), role: "Engineer")
(e.name, e.age, e.role, e.Greet(), e.Details())
`,
			wantVal: `(Alice, 30, Engineer, Hello Alice, Alice: Engineer)`,
		},
		{
			name: "struct auto-instantiates default embedded struct",
			code: `
struct Tag:
    label: String = "default"

struct Item:
    Tag
    value: Int

it = Item(value: 99)
(it.label, it.value)
`,
			wantVal: "(default, 99)",
		},
		{
			name: "struct type test with is operator, no subtyping via embedding",
			code: `
struct Animal:
    species: String

struct Dog:
    Animal
    bark: String

a = Animal(species: "Cat")
d = Dog(Animal(species: "Canine"), bark: "Woof")
(a is Animal, d is Dog, d is Animal, a is Dog)
`,
			wantVal: "(true, true, false, false)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := lexer.NewLexer(tt.code)
			p := parser.NewParser(l)
			prog := p.ParseProgram()
			if len(p.Errors()) > 0 {
				t.Fatalf("parser errors: %v", p.Errors())
			}

			ev := NewEvaluator()
			val, err := ev.EvalProgram(prog)
			if err != nil {
				t.Fatalf("eval error: %v", err)
			}
			if val.String() != tt.wantVal {
				t.Fatalf("expected %q, got %q", tt.wantVal, val.String())
			}
		})
	}
}

func TestEvalInterface(t *testing.T) {
	code := `
interface Stringer:
    ToString(): String

interface Greeter:
    Greet(): String

interface PersonProtocol:
    Stringer
    Greeter

struct Person:
    name: String

    def ToString():
        name

    def Greet():
        "hello, " + name

struct Anonymous:
    id: Int

    def ToString():
        "anon"

p = Person(name: "Bob")
anon = Anonymous(id: 1)

# Dynamic is checks
pIsStringer = p is Stringer
pIsGreeter = p is Greeter
pIsProtocol = p is PersonProtocol

anonIsStringer = anon is Stringer
anonIsGreeter = anon is Greeter

(pIsStringer, pIsGreeter, pIsProtocol, anonIsStringer, anonIsGreeter)
`
	l := lexer.NewLexer(code)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}

	ev := NewEvaluator()
	val, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("eval error: %v", err)
	}

	expected := "(true, true, true, true, false)"
	if val.String() != expected {
		t.Fatalf("expected %q, got %q", expected, val.String())
	}
}

func TestEvalMultilineTupleAndDict(t *testing.T) {
	code := `
t = (
    10,
    20,
    30,
)

d = {
    "a": 1,
    "b": 2,
}

print t[0] + t[1] + t[2], " ", d["a"] + d["b"]
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("eval failed: %v", err)
	}
	expected := "60 3"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestEvalSemicolonAndLineContinuation(t *testing.T) {
	code := `
a = 1; b = 2; c = 3

total = 10 + \
        20 + \
        30

def calc():
    x = 100; y = 200
    x + y

msg = \
    "hello " + \
    "world"

print a + b + c, " ", total, " ", calc(), " ", msg
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("eval failed: %v", err)
	}
	expected := "6 60 300 hello world"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestEvalSemicolonAndLineContinuationVariants(t *testing.T) {
	code := `
;
x = 10;;
y = 20;

def f():
    return;
    999

def add(a: Int, \
        b: Int): Int:
    a + b

if 1 + \
   2 == 3:
    ans = add(x, y); print ans
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("eval failed: %v", err)
	}
	expected := "30"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestEvalLineContinuationWithComments(t *testing.T) {
	code := `
val = 10 + \   # base value
      20 + \   # bonus value
      30       # final value

print val
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("eval failed: %v", err)
	}
	expected := "60"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestEvalErrorHandling(t *testing.T) {
	code := `
# 1. Built-in Error constructor and methods
err = Error("something went wrong")
isErr = err is Error
msg = err.Message()

# 2. Function returning Union type (Int | Error)
def divide(a: Int, b: Int): Int | Error:
    if b == 0:
        Error("division by zero")
    else:
        a / b

res1 = divide(10, 2)
match1 = match res1:
    case Int:
        "ok"
    case Error:
        "err: " + res1.Message()

res2 = divide(10, 0)
match2 = match res2:
    case Int:
        "ok"
    case Error:
        "err: " + res2.Message()

# 3. Custom struct implementing Error duck-typing
struct MyCustomError:
    detail: String

    def Message():
        "custom: " + detail

    def Inspect():
        "MyCustomError(custom: " + detail + ")"

custom = MyCustomError(detail: "not found")
customIsError = custom is Error

print isErr, " ", msg, " ", match1, " ", match2, " ", customIsError, " ", custom
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("eval error: %v", err)
	}
	expected := "true something went wrong ok err: division by zero true MyCustomError(custom: not found)"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestBuiltinInspectAndShowInterface(t *testing.T) {
	code := `
# 1. Direct Inspect on primitive literals & expressions
s_int = 42.Inspect()
s_float = 3.14.Inspect()
s_str = "hello".Inspect()
s_bool1 = true.Inspect()
s_bool2 = false.Inspect()
s_nil = nil.Inspect()
s_tuple = (1, 2).Inspect()
s_list = [1, 2, 3].Inspect()
s_dict = {"k": 99}.Inspect()
s_esc = "line1\nline2\t\"quoted\"\\".Inspect()

# 2. Method tear-off (binding to variable)
f = 100.Inspect
s_bound = f()

# 3. is Show interface satisfaction
intIsShow = 42 is Show
strIsShow = "les" is Show
nilIsShow = nil is Show
tupleIsShow = (1, 2) is Show
intIsError = 42 is Error

# 4. Custom struct with Inspect satisfies Show
struct Person:
    name: String
    def Inspect():
        "Person(" + name + ")"

p = Person(name: "Alice")
pIsShow = p is Show
pStr = p.Inspect()

print s_int, "\n", s_float, "\n", s_str, "\n", s_bool1, "\n", s_bool2, "\n", s_nil, "\n", s_tuple, "\n", s_list, "\n", s_dict, "\n", s_bound, "\n", intIsShow, "\n", strIsShow, "\n", nilIsShow, "\n", tupleIsShow, "\n", intIsError, "\n", pIsShow, "\n", pStr, "\n", s_esc
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("eval error: %v", err)
	}
	expected := "42\n3.14\n\"hello\"\ntrue\nfalse\nnil\n(1, 2)\n(1, 2, 3)\n{\"k\": 99}\n100\ntrue\ntrue\ntrue\ntrue\nfalse\ntrue\nPerson(Alice)\n\"line1\\nline2\\t\\\"quoted\\\"\\\\\""
	if strings.TrimSpace(out) != expected {
		t.Fatalf("expected:\n%s\ngot:\n%s", expected, out)
	}
}

func TestPrintRequiresShow(t *testing.T) {
	code := `
struct NoShow:
    x: Int

n = NoShow(x: 10)
print n
`
	_, err := runLesCode(code)
	if err == nil {
		t.Fatalf("expected error printing non-Show value, got nil")
	}
	if !strings.Contains(err.Error(), "does not implement Show interface") {
		t.Fatalf("expected Show interface error, got: %v", err)
	}
}

func TestNilEqualityAndDisallowCapitalLiterals(t *testing.T) {
	// 1. nil equality comparison
	code := `
a = nil == nil
b = nil != nil
c = 42 == nil
d = 42 != nil
print a, " ", b, " ", c, " ", d
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := "true false false true"
	if strings.TrimSpace(out) != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}

	// 2. Disallow True / False / Nil as value literals (they are treated as undefined identifiers)
	badCodes := []string{
		"print True",
		"print False",
		"print Nil",
	}
	for _, bc := range badCodes {
		_, err := runLesCode(bc)
		if err == nil {
			t.Fatalf("expected error for %q, but got nil", bc)
		}
	}

	// 3. Match expression with true, false, nil value patterns
	matchCode := `
def check(v):
    match v:
        case true:
            "got-true"
        case false:
            "got-false"
        case nil:
            "got-nil"
        case _:
            "other"

print check(true), " ", check(false), " ", check(nil), " ", check(42)
`
	out2, err := runLesCode(matchCode)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected2 := "got-true got-false got-nil other"
	if strings.TrimSpace(out2) != expected2 {
		t.Fatalf("expected %q, got %q", expected2, out2)
	}
}

func TestForceBuiltinAndPostfixOperator(t *testing.T) {
	// 1. Basic calculation with force keyword and postfix !
	code1 := `
a = (10 + 20)!
b = force (30 + 40)
c = force 50 + 60
print a, " ", b, " ", c
`
	out1, err := runLesCode(code1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected1 := "30 70 110"
	if strings.TrimSpace(out1) != expected1 {
		t.Fatalf("expected %q, got %q", expected1, out1)
	}

	// 2. Unused argument without force does NOT trigger division by zero
	codeLazy := `
def pick(a, b):
    a

print pick(42, 1 / 0)
`
	outLazy, err := runLesCode(codeLazy)
	if err != nil {
		t.Fatalf("lazy argument unexpectedly failed: %v", err)
	}
	if strings.TrimSpace(outLazy) != "42" {
		t.Fatalf("expected 42, got %q", outLazy)
	}

	// 3. Unused argument WITH postfix ! triggers division by zero immediately
	codeForcePostfix := `
def pick(a, b):
    a

print pick(42, (1 / 0)!)
`
	_, err = runLesCode(codeForcePostfix)
	if err == nil {
		t.Fatalf("expected division by zero error for postfix !, got nil")
	}
	if !strings.Contains(err.Error(), "division by zero") {
		t.Fatalf("expected division by zero, got: %v", err)
	}

	// 4. Unused argument WITH prefix force keyword triggers division by zero immediately
	codeForcePrefix := `
def pick(a, b):
    a

print pick(42, force (1 / 0))
`
	_, err = runLesCode(codeForcePrefix)
	if err == nil {
		t.Fatalf("expected division by zero error for prefix force, got nil")
	}
	if !strings.Contains(err.Error(), "division by zero") {
		t.Fatalf("expected division by zero, got: %v", err)
	}

	// 5. Tuple with postfix ! evaluates elements at construction
	codeTupleLazy := `
t = (42, 1 / 0)
print t[0]
`
	outTupleLazy, err := runLesCode(codeTupleLazy)
	if err != nil {
		t.Fatalf("lazy tuple unexpectedly failed: %v", err)
	}
	if strings.TrimSpace(outTupleLazy) != "42" {
		t.Fatalf("expected 42, got %q", outTupleLazy)
	}

	codeTupleForce := `
t = (42, (1 / 0)!)
print t[0]
`
	_, err = runLesCode(codeTupleForce)
	if err == nil {
		t.Fatalf("expected division by zero error for tuple force, got nil")
	}

	// 6. Dict with prefix force evaluates values at construction
	codeDictLazy := `
d = {"a": 42, "b": 1 / 0}
print d["a"]
`
	outDictLazy, err := runLesCode(codeDictLazy)
	if err != nil {
		t.Fatalf("lazy dict unexpectedly failed: %v", err)
	}
	if strings.TrimSpace(outDictLazy) != "42" {
		t.Fatalf("expected 42, got %q", outDictLazy)
	}

	codeDictForce := `
d = {"a": 42, "b": force (1 / 0)}
print d["a"]
`
	_, err = runLesCode(codeDictForce)
	if err == nil {
		t.Fatalf("expected division by zero error for dict force, got nil")
	}
}

func TestStringOrdAndIntChr(t *testing.T) {
	// 1. Basic conversions
	code1 := `
print "A".Ord(), " ", "あ".Ord(), " ", 65.Chr(), " ", 12354.Chr()
`
	out1, err := runLesCode(code1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected1 := "65 12354 A あ"
	if strings.TrimSpace(out1) != expected1 {
		t.Fatalf("expected %q, got %q", expected1, out1)
	}

	// 2. Multicharacter string takes first character
	code2 := `
print "Hello".Ord()
`
	out2, err := runLesCode(code2)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.TrimSpace(out2) != "72" {
		t.Fatalf("expected 72, got %q", out2)
	}

	// 3. Empty string .Ord() raises runtime error
	codeEmpty := `
print "".Ord()
`
	_, err = runLesCode(codeEmpty)
	if err == nil {
		t.Fatalf("expected error on empty string .Ord(), got nil")
	}

	// 4. Out of range integer .Chr() raises runtime error (negative, > 0x10FFFF, surrogate)
	codeNegative := `
print (-1).Chr()
`
	_, err = runLesCode(codeNegative)
	if err == nil {
		t.Fatalf("expected error on negative .Chr(), got nil")
	}

	codeTooLarge := `
print (1114112).Chr()
`
	_, err = runLesCode(codeTooLarge)
	if err == nil {
		t.Fatalf("expected error on too large .Chr(), got nil")
	}

	codeSurrogate := `
print (55296).Chr()
`
	_, err = runLesCode(codeSurrogate)
	if err == nil {
		t.Fatalf("expected error on surrogate .Chr(), got nil")
	}

	// 5. Valid U+FFFD replacement character returns 65533
	codeReplacementChar := "print \"" + string(rune(0xFFFD)) + "\".Ord()\n"
	out, err := runLesCode(codeReplacementChar)
	if err != nil {
		t.Fatalf("unexpected error on valid U+FFFD .Ord(): %v", err)
	}
	if !strings.Contains(out, "65533") {
		t.Fatalf("expected 65533 for U+FFFD .Ord(), got %q", out)
	}

	// 6. Interface dynamic 'is' check with Ord and Chr signatures
	codeInterface := `
interface HasOrd:
    Ord(): Int

interface HasChr:
    Chr(): String

interface BadOrdParam:
    Ord(x: Int): Int

interface BadOrdRet:
    Ord(): String

interface BadChrRet:
    Chr(): Int

print "A" is HasOrd
print " "
print 65 is HasChr
print " "
print "A" is BadOrdParam
print " "
print "A" is BadOrdRet
print " "
print 65 is BadChrRet
`
	out, err = runLesCode(codeInterface)
	if err != nil {
		t.Fatalf("unexpected error on interface check: %v", err)
	}
	expectedOut := "true true false false false"
	if strings.TrimSpace(out) != expectedOut {
		t.Fatalf("expected %q, got %q", expectedOut, strings.TrimSpace(out))
	}
}

func TestPipelineOperator(t *testing.T) {
	code := `
def inc(x: Int): Int:
    x + 1

def double(x: Int): Int:
    x * 2

def add(x: Int, y: Int): Int:
    x + y

a = 5 |> inc |> double
b = 10 |> add(20)
c = 3 |> (|x|: x * 3) |> inc

print a
print " "
print b
print " "
print c
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected eval error for pipeline operator: %v", err)
	}
	expected := "12 30 10"
	if strings.TrimSpace(out) != expected {
		t.Fatalf("expected %q, got %q", expected, strings.TrimSpace(out))
	}

	// Verify parenthesis-omitted print consumes pipeline greedily: print 5 |> inc prints 6
	codePrint := `
def inc(x: Int): Int:
    x + 1

print 5 |> inc
`
	outPrint, err := runLesCode(codePrint)
	if err != nil {
		t.Fatalf("unexpected eval error for print with pipeline: %v", err)
	}
	if strings.TrimSpace(outPrint) != "6" {
		t.Fatalf("expected 6, got %q", strings.TrimSpace(outPrint))
	}

	// Verify arithmetic precedence and call result piping
	codeArithAndCall := `
def double(x: Int): Int:
    x * 2

def square(x: Int): Int:
    x * x

a = 1 + 2 |> double
b = double(3) |> square

print a
print " "
print b
`
	outArith, err := runLesCode(codeArithAndCall)
	if err != nil {
		t.Fatalf("unexpected eval error for arithmetic pipeline: %v", err)
	}
	if strings.TrimSpace(outArith) != "6 36" {
		t.Fatalf("expected '6 36', got %q", strings.TrimSpace(outArith))
	}
}

func TestGlobalStdoutAndStderr(t *testing.T) {
	ev := NewEvaluator()
	var stdout strings.Builder
	var stderr strings.Builder
	ev.SetOutput(&stdout)
	ev.SetErrorOutput(&stderr)

	code := `
Stdout.Write("stdout text\n".Bytes())
Stdout.Flush()
Stderr.Write("stderr text\n".Bytes())
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("eval failed: %v", err)
	}

	if stdout.String() != "stdout text\n" {
		t.Fatalf("expected 'stdout text\\n', got %q", stdout.String())
	}
	// Stderr is unbuffered: text must be present immediately
	if stderr.String() != "stderr text\n" {
		t.Fatalf("expected 'stderr text\\n', got %q", stderr.String())
	}
}

func TestPrintRoutesToStdout(t *testing.T) {
	ev := NewEvaluator()
	var stdout strings.Builder
	ev.SetOutput(&stdout)

	code := `
print "hello", " ", 42, "\n"
Stdout.Write("direct write\n".Bytes())
Stdout.Flush()
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("eval failed: %v", err)
	}

	expected := "hello 42\ndirect write\n"
	if stdout.String() != expected {
		t.Fatalf("expected %q, got %q", expected, stdout.String())
	}
}

func TestBufioReaderMethods(t *testing.T) {
	ev := NewEvaluator()
	inputData := "first:second\r\nthird\nfourth"
	ev.SetInput(strings.NewReader(inputData))

	code := `
# Test Peek
peeked = Stdin.Peek(5)
# Test ReadString with delimiter
part1 = Stdin.ReadString(":")
# Test ReadLine (strips \r\n)
line2 = Stdin.ReadLine()
# Test ReadLine (strips \n)
line3 = Stdin.ReadLine()
# Test ReadLine EOF
line4 = Stdin.ReadLine()
line5 = Stdin.ReadLine()

print peeked.String(), "|", part1, "|", line2, "|", line3, "|", line4, "|", line5 is Nil
`
	var stdout strings.Builder
	ev.SetOutput(&stdout)
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("eval failed: %v", err)
	}

	expected := "first|first:|second|third|fourth|true"
	if stdout.String() != expected {
		t.Fatalf("expected %q, got %q", expected, stdout.String())
	}
}

func TestIOAndBufioModules(t *testing.T) {
	ev := NewEvaluator()
	var stdout strings.Builder
	var stderr strings.Builder
	ev.SetOutput(&stdout)
	ev.SetErrorOutput(&stderr)
	ev.SetInput(strings.NewReader("buffered input\n"))

	code := `
import io
import bufio

# Test io raw streams
n1 = io::Stdout.Write("raw out\n".Bytes())
n2 = io::Stderr.Write("raw err\n".Bytes())

# Test bufio::Reader constructor on io::Stdin
br = bufio::Reader(io::Stdin)
line = br.ReadLine()

print line, " (", n1, ", ", n2, ")"
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("eval failed: %v", err)
	}

	if stderr.String() != "raw err\n" {
		t.Fatalf("expected stderr 'raw err\\n', got %q", stderr.String())
	}
	expectedStdout := "raw out\nbuffered input (8, 8)"
	if stdout.String() != expectedStdout {
		t.Fatalf("expected stdout %q, got %q", expectedStdout, stdout.String())
	}
}

func TestUserStructBufioAdapters(t *testing.T) {
	ev := NewEvaluator()
	var stdout strings.Builder
	ev.SetOutput(&stdout)

	code := `
import bufio

struct InnerReader:
    def Read(n: Int):
        "embedded-data\n".Bytes()

struct MyReader:
    InnerReader

struct MyWriter:
    output: String = ""
    def Write(b: Bytes):
        print "[W:", b.String(), "]"
        b.Len()

mr = MyReader()
mw = MyWriter()

br = bufio::Reader(mr)
bw = bufio::Writer(mw)

line = br.ReadLine()
print "Read:", line, "\n"

bw.Write("hello".Bytes())
bw.Write(" world".Bytes())
bw.Flush()
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("eval failed: %v", err)
	}

	expected := "Read:embedded-data\n[W:hello world]"
	if stdout.String() != expected {
		t.Fatalf("expected %q, got %q", expected, stdout.String())
	}
}

func TestBufioWriterAutoFlushAtExit(t *testing.T) {
	ev := NewEvaluator()
	var stdout strings.Builder
	ev.SetOutput(&stdout)

	code := `
import bufio

# Write without explicit Flush
Stdout.Write("buffered global\n".Bytes())

bw = bufio::Writer(Stdout)
bw.Write("user writer\n".Bytes())
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("eval failed: %v", err)
	}

	expected := "buffered global\nuser writer\n"
	if stdout.String() != expected {
		t.Fatalf("expected %q, got %q", expected, stdout.String())
	}
}

func TestStreamInterleavingOrder(t *testing.T) {
	ev := NewEvaluator()
	var stdout strings.Builder
	var stderr strings.Builder
	ev.SetOutput(&stdout)
	ev.SetErrorOutput(&stderr)

	code := `
import io

# Stdout is buffered, io::Stdout.Write flushes Stdout first (C/Ruby style)
Stdout.Write("first-".Bytes())
io::Stdout.Write("second-".Bytes())
Stdout.Write("third\n".Bytes())
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("eval failed: %v", err)
	}

	expected := "first-second-third\n"
	if stdout.String() != expected {
		t.Fatalf("expected %q, got %q", expected, stdout.String())
	}
}

func TestBufioReadPeekEdgeCases(t *testing.T) {
	ev := NewEvaluator()
	ev.SetInput(strings.NewReader("hello world:::foo:::bar"))

	code := `
import bufio

r0 = Stdin.Read(0)
p0 = Stdin.Peek(0)
del1 = Stdin.ReadString(":::")
del2 = Stdin.ReadString(":::")

print r0 == Bytes(""), "|", p0 == Bytes(""), "|", del1, "|", del2
`
	var stdout strings.Builder
	ev.SetOutput(&stdout)
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("eval failed: %v", err)
	}

	expected := "true|true|hello world:::|foo:::"
	if stdout.String() != expected {
		t.Fatalf("expected %q, got %q", expected, stdout.String())
	}
}

func TestEmptyStringCustomRead(t *testing.T) {
	ev := NewEvaluator()
	var stdout strings.Builder
	ev.SetOutput(&stdout)

	// Test custom reader that returns "" several times then EOF (Nil).
	// bufio.Reader handles io.ErrNoProgress without crash.
	code := `
import bufio

struct EmptyReader:
    def Read(n: Int):
        Bytes("")

er = EmptyReader()
br = bufio::Reader(er)

# bufio.ReadLine on reader returning only empty Bytes should eventually see ErrNoProgress as EOF -> Nil
line = br.ReadLine()
print line is Nil
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("eval failed: %v", err)
	}

	expected := "true"
	if stdout.String() != expected {
		t.Fatalf("expected %q, got %q", expected, stdout.String())
	}
}

func TestFlushPanicRecovery(t *testing.T) {
	ev := NewEvaluator()

	code := `
import bufio

struct FailingWriter:
    def Write(b: Bytes):
        b.Len() - 1000 # negative write count causes error

fw = FailingWriter()
bw = bufio::Writer(fw)
bw.Write("trigger".Bytes())! # force demand point so write buffers
# Program exits, auto-flush triggers failure in Write
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	_, err := ev.EvalProgram(prog)
	if err == nil {
		t.Fatalf("expected error from failing flush, got nil")
	}
	if !strings.Contains(err.Error(), "negative count") {
		t.Fatalf("expected negative count error, got %v", err)
	}
}

func TestFlushDrainDependencies(t *testing.T) {
	ev := NewEvaluator()
	var stdout strings.Builder
	ev.SetOutput(&stdout)

	// Custom writer whose Write callback refills Stdout.Write
	// Tests that FlushAllBufioWriters drains all writers iteratively.
	code := `
import bufio

struct LoggingWriter:
    def Write(b: Bytes):
        Stdout.Write("logged:".Bytes() + b + "\n".Bytes())
        b.Len()

lw = LoggingWriter()
bw = bufio::Writer(lw)

# Initial write to Stdout (registered before bw)
Stdout.Write("first\n".Bytes())
bw.Write("payload".Bytes())!
# Program exits, auto-flush flushes Stdout, then flushes bw which refills Stdout,
# and iterative drain loop flushes Stdout again.
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("eval failed: %v", err)
	}

	expected := "first\nlogged:payload\n"
	if stdout.String() != expected {
		t.Fatalf("expected %q, got %q", expected, stdout.String())
	}
}

func TestRuntimeQualifiedTypeMatching(t *testing.T) {
	ev := NewEvaluator()
	var stdout strings.Builder
	ev.SetOutput(&stdout)

	// User struct named Reader must NOT match bufio::Reader by name alone
	code := `
import io
import bufio

struct Reader:
    def Read(n: Int): "custom".Bytes()

userR = Reader()

print Stdin is bufio::Reader, "|"
print Stdout is bufio::Writer, "|"
print io::Stdin is io::Reader, "|"
print io::Stdout is io::Writer, "|"
print userR is bufio::Reader # must be false (different identity)
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("eval failed: %v", err)
	}

	expected := "true|true|true|true|false"
	if stdout.String() != expected {
		t.Fatalf("expected %q, got %q", expected, stdout.String())
	}
}

func TestWriterResultExceedingBuffer(t *testing.T) {
	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)

	code := `
import bufio

struct LyingWriter:
    def Write(b: Bytes):
        999999 # claims to write way more than len(b)

lw = LyingWriter()
bw = bufio::Writer(lw)
bw.Write("hello".Bytes())!
res = bw.Flush()!
print (res is Error), "|", res
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("expected Error value from lying writer, got runtime error: %v", err)
	}
	if !strings.HasPrefix(out.String(), "true|") || !strings.Contains(out.String(), "exceeding buffer length") {
		t.Fatalf("expected Error value containing 'exceeding buffer length', got %q", out.String())
	}
}

func TestWriterResultNonInt(t *testing.T) {
	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)

	code := `
import bufio

struct BadWriter:
    def Write(b: Bytes):
        "not an integer"

bw_custom = BadWriter()
bw = bufio::Writer(bw_custom)
bw.Write("hello".Bytes())!
res = bw.Flush()!
print (res is Error), "|", res
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("expected Error value from non-int write, got runtime error: %v", err)
	}
	if !strings.HasPrefix(out.String(), "true|") || !strings.Contains(out.String(), "Write returned unexpected type") {
		t.Fatalf("expected Error value containing 'Write returned unexpected type', got %q", out.String())
	}
}

func TestFileModuleLoaderAccessBuiltins(t *testing.T) {
	tempDir := t.TempDir()

	// Submodule uses built-in bufio, io, and Stdin / Stdout
	helperCode := `
import bufio
import io

def Greet(name: String): String:
    bw = bufio::Writer(io::Stdout)
    bw.Write("greeting: ".Bytes())!
    bw.Flush()!
    name
`
	helperPath := filepath.Join(tempDir, "helper.les")
	if err := os.WriteFile(helperPath, []byte(helperCode), 0644); err != nil {
		t.Fatalf("failed to write helper.les: %v", err)
	}

	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)
	fml := NewFileModuleLoader(tempDir)
	ev.SetFileModuleLoader(fml)

	mainCode := `
import helper

msg = helper::Greet("Les")
print msg
`
	prog := parser.NewParser(lexer.NewLexer(mainCode)).ParseProgram()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("unexpected eval error with imported module: %v", err)
	}

	if out.String() != "greeting: Les" {
		t.Fatalf("expected 'greeting: Les', got %q", out.String())
	}
}

func TestCustomWriterExitRePanic(t *testing.T) {
	ev := NewEvaluator()

	code := `
import bufio

struct ExitingWriter:
    def Write(b: Bytes):
        exit(42)

ew = ExitingWriter()
bw = bufio::Writer(ew)
bw.Write("trigger exit".Bytes())!
bw.Flush()!
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	_, err := ev.EvalProgram(prog)
	if err == nil {
		t.Fatalf("expected ExitError, got nil")
	}
	var exitErr *ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("expected error to be *ExitError, got %T: %v", err, err)
	}
	if exitErr.Code != 42 {
		t.Fatalf("expected exit code 42, got %d", exitErr.Code)
	}
}

func TestModuleIsolationCallerShadowing(t *testing.T) {
	tempDir := t.TempDir()

	modCode := `
def UseStdout(): String:
    Stdout.Write("from module".Bytes())!
    Stdout.Flush()!
    "ok"
`
	modPath := filepath.Join(tempDir, "mod.les")
	if err := os.WriteFile(modPath, []byte(modCode), 0644); err != nil {
		t.Fatalf("failed to write mod.les: %v", err)
	}

	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)
	fml := NewFileModuleLoader(tempDir)
	ev.SetFileModuleLoader(fml)

	// Caller script shadows Stdout with an Int
	callerCode := `
import mod

Stdout = 12345
res = mod::UseStdout()
print res
`
	prog := parser.NewParser(lexer.NewLexer(callerCode)).ParseProgram()
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("unexpected eval error when caller shadows Stdout: %v", err)
	}
	if out.String() != "from moduleok" {
		t.Fatalf("expected 'from moduleok', got %q", out.String())
	}
}

func TestModuleInheritsProgramNameAndArgs(t *testing.T) {
	tempDir := t.TempDir()

	modCode := `
def Inspect(): String:
    ProgramName + ":" + Args[0] + ":" + scriptName
`
	modPath := filepath.Join(tempDir, "modinfo.les")
	if err := os.WriteFile(modPath, []byte(modCode), 0644); err != nil {
		t.Fatalf("failed to write modinfo.les: %v", err)
	}

	ev := NewEvaluator()
	ev.SetProgramName("main_app.les")
	ev.SetArgs([]string{"foo", "bar"})
	ev.SetScriptName("main_app.les")

	var out strings.Builder
	ev.SetOutput(&out)
	fml := NewFileModuleLoader(tempDir)
	ev.SetFileModuleLoader(fml)

	callerCode := `
import modinfo

info = modinfo::Inspect()
print info, "|", scriptName
`
	prog := parser.NewParser(lexer.NewLexer(callerCode)).ParseProgram()
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}

	expectedPrefix := "main_app.les:foo:" + modPath + "|main_app.les"
	if out.String() != expectedPrefix {
		t.Fatalf("expected %q, got %q", expectedPrefix, out.String())
	}
}

func TestEmbeddedInterfaceOwningModuleResolution(t *testing.T) {
	tempDir := t.TempDir()

	// localmod exports its own 'Reader' interface with completely different signature: Read(n: String): Int
	localModCode := `
interface Reader:
    def Read(n: String): Int
`
	localModPath := filepath.Join(tempDir, "localmod.les")
	if err := os.WriteFile(localModPath, []byte(localModCode), 0644); err != nil {
		t.Fatalf("failed to write localmod.les: %v", err)
	}

	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)
	fml := NewFileModuleLoader(tempDir)
	ev.SetFileModuleLoader(fml)

	// Even though localmod has a different Reader, io::Stdin is io::ReadCloser should resolve
	// ReadCloser's embedded Reader from the owning 'io' module, NOT localmod!
	callerCode := `
import io
import localmod

stdin = io::Stdin
isRC = stdin is io::ReadCloser
print isRC
`
	prog := parser.NewParser(lexer.NewLexer(callerCode)).ParseProgram()
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}
	if out.String() != "true" {
		t.Fatalf("expected 'true', got %q", out.String())
	}
}

func TestEvaluatorReuseAfterRuntimeErrorDoesNotFlushStaleBuffers(t *testing.T) {
	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)

	// First run: writes to custom writer and Stdout, then panics with division by zero
	firstCode := `
import bufio

struct Buffer:
    content: Bytes
    def Write(b: Bytes): Int:
        content = content + b
        b.Len()

buf = Buffer(content: Bytes(""))
bw = bufio::Writer(buf)
bw.Write("stale custom output".Bytes())!
Stdout.Write("stale stdout output".Bytes())!
(1 / 0)!
`
	prog1 := parser.NewParser(lexer.NewLexer(firstCode)).ParseProgram()
	_, err1 := ev.EvalProgram(prog1)
	if err1 == nil {
		t.Fatalf("expected runtime error, got nil")
	}
	if out.String() != "" {
		t.Fatalf("expected no output flushed on runtime error, got %q", out.String())
	}

	// Second run on the same evaluator: normal execution
	secondCode := `
Stdout.Write("clean output".Bytes())!
`
	prog2 := parser.NewParser(lexer.NewLexer(secondCode)).ParseProgram()
	_, err2 := ev.EvalProgram(prog2)
	if err2 != nil {
		t.Fatalf("unexpected eval error in second run: %v", err2)
	}
	if out.String() != "clean output" {
		t.Fatalf("expected %q, got %q", "clean output", out.String())
	}
}

func TestDrainedCustomBufioWritersCleanedUp(t *testing.T) {
	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)

	code := `
import bufio

struct LoggingWriter:
    def Write(b: Bytes): Int:
        Stdout.Write("logged:".Bytes() + b)
        b.Len()

lw = LoggingWriter()
bw = bufio::Writer(lw)
bw.Write("hello".Bytes())!
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}
	if out.String() != "logged:hello" {
		t.Fatalf("expected 'logged:hello', got %q", out.String())
	}

	// After evaluation finishes and flushes, custom writer should be drained and removed from root ActiveBufioWriters
	for _, bw := range ev.builtinsEnv.ActiveBufioWriters {
		if bw != ev.builtinsEnv.StdoutWriter {
			t.Fatalf("expected no custom writers retained in ActiveBufioWriters, found %v", bw)
		}
	}

	out.Reset()
	// Now execute a Write on bw again in a subsequent run, verifying it gets re-registered and writes to lw
	code2 := `
bw.Write("world".Bytes())!
`
	prog2 := parser.NewParser(lexer.NewLexer(code2)).ParseProgram()
	_, err = ev.EvalProgram(prog2)
	if err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}
	for _, bw := range ev.builtinsEnv.ActiveBufioWriters {
		if bw != ev.builtinsEnv.StdoutWriter {
			t.Fatalf("expected no custom writers retained after second run, found %v", bw)
		}
	}
	if out.String() != "logged:world" {
		t.Fatalf("expected 'logged:world', got %q", out.String())
	}
}

func TestCustomWriterExitDuringShutdownPreservesExitCode(t *testing.T) {
	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)

	code := `
import bufio

struct ExitingBuffer:
    def Write(b: Bytes): Int:
        exit(42)
        0

eb = ExitingBuffer()
bw = bufio::Writer(eb)
bw.Write("trigger exit during flush".Bytes())!
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	_, err := ev.EvalProgram(prog)
	if err == nil {
		t.Fatalf("expected exit error, got nil")
	}
	var exitErr *ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("expected error to be *ExitError, got %T: %v", err, err)
	}
	if exitErr.Code != 42 {
		t.Fatalf("expected exit code 42, got %d", exitErr.Code)
	}
}

func TestCustomWriterReusedAfterRuntimeErrorNotDetached(t *testing.T) {
	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)

	firstCode := `
import bufio

struct LoggingWriter:
    def Write(b: Bytes): Int:
        Stdout.Write("logged:".Bytes() + b)
        b.Len()

lw = LoggingWriter()
bw = bufio::Writer(lw)
bw.Write("abandoned".Bytes())!
(1 / 0)!
`
	prog1 := parser.NewParser(lexer.NewLexer(firstCode)).ParseProgram()
	_, err1 := ev.EvalProgram(prog1)
	if err1 == nil {
		t.Fatalf("expected runtime error, got nil")
	}
	if out.String() != "" {
		t.Fatalf("expected no output on error, got %q", out.String())
	}

	// Verify that bw can still write to lw in subsequent run and was not detached to io.Discard
	secondCode := `
bw.Write("valid".Bytes())!
`
	prog2 := parser.NewParser(lexer.NewLexer(secondCode)).ParseProgram()
	_, err2 := ev.EvalProgram(prog2)
	if err2 != nil {
		t.Fatalf("unexpected eval error in second run: %v", err2)
	}
	// "abandoned" was discarded on runtime error, "valid" was successfully written
	if out.String() != "logged:valid" {
		t.Fatalf("expected 'logged:valid', got %q", out.String())
	}
}

func TestShutdownFlushErrorResetsWriterState(t *testing.T) {
	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)

	firstCode := `
import bufio

struct BrokenBuffer:
    def Write(b: Bytes): Int:
        (1 / 0)!
        0

bb = BrokenBuffer()
bw = bufio::Writer(bb)
bw.Write("will fail on flush".Bytes())!
`
	prog1 := parser.NewParser(lexer.NewLexer(firstCode)).ParseProgram()
	_, err1 := ev.EvalProgram(prog1)
	if err1 == nil {
		t.Fatalf("expected flush error, got nil")
	}

	// On the next run with the same evaluator, the failed writer must have been reset and removed
	secondCode := `
Stdout.Write("recovered".Bytes())!
`
	prog2 := parser.NewParser(lexer.NewLexer(secondCode)).ParseProgram()
	_, err2 := ev.EvalProgram(prog2)
	if err2 != nil {
		t.Fatalf("unexpected error in second run: %v", err2)
	}
	if out.String() != "recovered" {
		t.Fatalf("expected 'recovered', got %q", out.String())
	}
}

func TestPeekTreatsNoProgressAsEOF(t *testing.T) {
	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)

	code := `
import bufio

struct EmptyReader:
    def Read(n: Int): Bytes:
        Bytes("")

er = EmptyReader()
br = bufio::Reader(er)
res = br.Peek(5)!
print res
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("unexpected eval error in Peek: %v", err)
	}
	if out.String() != "nil" {
		t.Fatalf("expected nil representation 'nil', got %q", out.String())
	}
}

func TestEmbeddedInterfaceResolutionWhenImportPathDiffersFromModuleName(t *testing.T) {
	tempDir := t.TempDir()

	// Module declares "module mymod" but is imported as "pkg"
	modCode := `
module mymod

interface Inner:
    Foo(): Int

interface Outer:
    Inner
    Bar(): Int
`
	modPath := filepath.Join(tempDir, "pkg.les")
	if err := os.WriteFile(modPath, []byte(modCode), 0644); err != nil {
		t.Fatalf("failed to write pkg.les: %v", err)
	}

	// Another module in root dir with conflicting "Inner" interface:
	conflictingModCode := `
interface Inner:
    Unrelated(): String
`
	if err := os.WriteFile(filepath.Join(tempDir, "conflict.les"), []byte(conflictingModCode), 0644); err != nil {
		t.Fatalf("failed to write conflict.les: %v", err)
	}

	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)
	fml := NewFileModuleLoader(tempDir)
	ev.SetFileModuleLoader(fml)

	callerCode := `
import conflict
import pkg

struct Implementer:
    def Foo(): Int: 1
    def Bar(): Int: 2

impl = Implementer()
res = impl is pkg::Outer
print res
`
	prog := parser.NewParser(lexer.NewLexer(callerCode)).ParseProgram()
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}
	if out.String() != "true" {
		t.Fatalf("expected 'true', got %q", out.String())
	}
}

type errorOnFlushWriter struct{}

func (e *errorOnFlushWriter) Write(p []byte) (n int, err error) {
	return 0, fmt.Errorf("write error")
}

func TestSetOutputRemovesFailedOldWriter(t *testing.T) {
	ev := NewEvaluator()
	// Set output to a writer that fails
	ev.SetOutput(&errorOnFlushWriter{})

	// Buffer some data into Stdout
	code := `
Stdout.Write("buffered in bad output")!
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	_, _ = ev.EvalProgram(prog)

	// Switch output to clean buffer: old failing writer must be reset and removed from ActiveBufioWriters
	var cleanOut strings.Builder
	ev.SetOutput(&cleanOut)

	if len(ev.builtinsEnv.ActiveBufioWriters) != 1 || ev.builtinsEnv.ActiveBufioWriters[0] != ev.builtinsEnv.StdoutWriter {
		t.Fatalf("expected exactly 1 active writer (new StdoutWriter), got %d", len(ev.builtinsEnv.ActiveBufioWriters))
	}

	// Subsequent evaluation must succeed cleanly without encountering old failing writer
	code2 := `
Stdout.Write("hello clean".Bytes())!
`
	prog2 := parser.NewParser(lexer.NewLexer(code2)).ParseProgram()
	_, err := ev.EvalProgram(prog2)
	if err != nil {
		t.Fatalf("unexpected eval error after switching output: %v", err)
	}
	if cleanOut.String() != "hello clean" {
		t.Fatalf("expected 'hello clean', got %q", cleanOut.String())
	}
}

func TestStdoutFlushAndCloseFlushesBuffered(t *testing.T) {
	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)

	code := `
Stdout.Write("buffered content".Bytes())!
io::Stdout.Flush()
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}
	if out.String() != "buffered content" {
		t.Fatalf("expected io::Stdout.Flush() to flush buffered output, got %q", out.String())
	}

	out.Reset()
	codeClose := `
Stdout.Write("close content".Bytes())!
io::Stdout.Close()
`
	progClose := parser.NewParser(lexer.NewLexer(codeClose)).ParseProgram()
	_, err = ev.EvalProgram(progClose)
	if err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}
	if out.String() != "close content" {
		t.Fatalf("expected io::Stdout.Close() to flush buffered output, got %q", out.String())
	}
}

func TestCustomReaderPanicRecovery(t *testing.T) {
	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)
	code := `
struct PanicReader:
    def Read(self, n: Int):
        1 / 0
r = bufio::Reader(PanicReader())
res = r.ReadLine()!
print (res is Error), "|", res
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("expected Error value from PanicReader, got runtime error: %v", err)
	}
	if !strings.HasPrefix(out.String(), "true|") || (!strings.Contains(out.String(), "Reader.Read") && !strings.Contains(out.String(), "division by zero")) {
		t.Fatalf("expected Error value mentioning Reader.Read or division by zero, got %q", out.String())
	}
}

func TestCustomWriterShortWrite(t *testing.T) {
	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)
	code := `
struct ShortWriter:
    def Write(self, b: Bytes):
        0
w = bufio::Writer(ShortWriter())
w.Write("test".Bytes())!
res = w.Flush()!
print (res is Error)
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("expected Error value from short write, got runtime error: %v", err)
	}
	if out.String() != "true" {
		t.Fatalf("expected short write Flush() to return Error value, got %q", out.String())
	}
}

func TestStdinReadZeroBytesAndEOF(t *testing.T) {
	ev := NewEvaluator()
	ev.SetInput(strings.NewReader("abc"))

	code := `
z = io::Stdin.Read(0)!
a = io::Stdin.Read(2)!
b = io::Stdin.Read(2)!
c = io::Stdin.Read(2)!
if z != Bytes(""):
    1 / 0
if a != Bytes("ab"):
    1 / 0
if b != Bytes("c"):
    1 / 0
if c != nil:
    1 / 0
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("unexpected eval error in Stdin.Read tests: %v", err)
	}
}

func TestBytesBasicOperations(t *testing.T) {
	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)

	code := `
b1 = "hello".Bytes()
b2 = Bytes("world")
b_empty = Bytes()

if b1.Len() != 5:
    1 / 0
if b_empty.Len() != 0:
    1 / 0
if b1[0] != 104:
    1 / 0
if b1[-1] != 111:
    1 / 0
if b1.String() != "hello":
    1 / 0
if b1.Inspect() != "68656c6c6f":
    1 / 0
if b1.Bytes().Inspect() != "68656c6c6f":
    1 / 0
if Bytes(b1).Inspect() != "68656c6c6f":
    1 / 0
if !b1.IsValidString():
    1 / 0
if !(b1 is Bytes):
    1 / 0
if !(b1 is Show):
    1 / 0
if b1.Type() != "Bytes":
    1 / 0

b_cat = b1 + b2
if b_cat.String() != "helloworld":
    1 / 0
if !(b1 < b2):
    1 / 0
if !(b1 != b2):
    1 / 0
if !(b1 == Bytes("hello")):
    1 / 0

print b1
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("unexpected eval error in TestBytesBasicOperations: %v", err)
	}
	if out.String() != "68656c6c6f" {
		t.Fatalf("expected print b1 to output hex '68656c6c6f', got %q", out.String())
	}
}

func TestBytesMultibyteRoundtrip(t *testing.T) {
	ev := NewEvaluator()
	code := `
orig = "こんにちは世界"
b = orig.Bytes()
if b.Len() != 21:
    1 / 0
if b.String() != orig:
    1 / 0
if !b.IsValidString():
    1 / 0
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("unexpected eval error in TestBytesMultibyteRoundtrip: %v", err)
	}
}

func TestBytesIndexOutOfBounds(t *testing.T) {
	ev := NewEvaluator()
	codePositive := `
b = "abc".Bytes()
x = b[3]!
`
	progPos := parser.NewParser(lexer.NewLexer(codePositive)).ParseProgram()
	if _, err := ev.EvalProgram(progPos); err == nil {
		t.Fatalf("expected out of bounds error for positive index, got nil")
	}

	codeNegative := `
b = "abc".Bytes()
x = b[-4]!
`
	progNeg := parser.NewParser(lexer.NewLexer(codeNegative)).ParseProgram()
	if _, err := ev.EvalProgram(progNeg); err == nil {
		t.Fatalf("expected out of bounds error for negative index, got nil")
	}
}

func TestBytesInvalidUtf8(t *testing.T) {
	ev := NewEvaluator()
	// Inject invalid UTF-8 bytes: 0xFF, 0xFE, 0xFD
	ev.builtinsEnv.Set("bad", BytesValue("\xff\xfe\xfd"))

	code := `
if bad.IsValidString():
    1 / 0
if bad.Len() != 3:
    1 / 0
if bad[0] != 255:
    1 / 0
if bad[-1] != 253:
    1 / 0
if bad.Inspect() != "fffefd":
    1 / 0
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("unexpected error validating invalid UTF-8 bytes: %v", err)
	}

	codeDecode := `
s = bad.String()!
`
	progDecode := parser.NewParser(lexer.NewLexer(codeDecode)).ParseProgram()
	if _, err := ev.EvalProgram(progDecode); err == nil {
		t.Fatalf("expected error from bad.String() on invalid UTF-8, got nil")
	} else if !strings.Contains(err.Error(), "invalid UTF-8") {
		t.Fatalf("expected error message mentioning invalid UTF-8, got: %v", err)
	}
}

func TestBinaryStreamIO(t *testing.T) {
	ev := NewEvaluator()
	var buf strings.Builder
	ev.SetOutput(&buf)
	ev.builtinsEnv.Set("raw_bin", BytesValue("\xff\xfe\x00\x01"))

	code := `
import io
import bufio

# Write non-UTF-8 bytes (0xff, 0xfe, 0x00, 0x01)
Stdout.Write(raw_bin)!
Stdout.Flush()!
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("unexpected eval error in binary output: %v", err)
	}

	if buf.String() != "\xff\xfe\x00\x01" {
		t.Fatalf("expected raw binary output \\xff\\xfe\\x00\\x01, got %q", buf.String())
	}

	// Read non-UTF-8 bytes back from Stdin
	ev2 := NewEvaluator()
	ev2.SetInput(strings.NewReader("\xff\xfe\x00\x01"))
	codeRead := `
import io
import bufio

read_bin = Stdin.Read(4)!
if read_bin.Len() != 4:
    1 / 0
if read_bin[0] != 255:
    1 / 0
if read_bin[1] != 254:
    1 / 0
if read_bin[2] != 0:
    1 / 0
if read_bin[3] != 1:
    1 / 0
if read_bin.Inspect() != "fffe0001":
    1 / 0
`
	progRead := parser.NewParser(lexer.NewLexer(codeRead)).ParseProgram()
	if _, err := ev2.EvalProgram(progRead); err != nil {
		t.Fatalf("unexpected eval error in binary input: %v", err)
	}

	// Negative test: Passing String to Write must fail at runtime
	ev3 := NewEvaluator()
	codeInvalidWrite := `
Stdout.Write("hello")!
`
	progInvalid := parser.NewParser(lexer.NewLexer(codeInvalidWrite)).ParseProgram()
	if _, err := ev3.EvalProgram(progInvalid); err == nil {
		t.Fatalf("expected error passing String to Stdout.Write, got nil")
	} else if !strings.Contains(err.Error(), "Write expects Bytes") {
		t.Fatalf("expected 'Write expects Bytes' error, got %v", err)
	}
}

func TestBufioUtf8Validation(t *testing.T) {
	// Test ReadLine returns Error value on invalid UTF-8
	ev1 := NewEvaluator()
	ev1.SetInput(strings.NewReader("\xff\xfe\xfd\n"))
	var out1 strings.Builder
	ev1.SetOutput(&out1)
	codeReadLine := `
l = Stdin.ReadLine()!
print (l is Error), "|", l
`
	prog1 := parser.NewParser(lexer.NewLexer(codeReadLine)).ParseProgram()
	if _, err := ev1.EvalProgram(prog1); err != nil {
		t.Fatalf("expected Error value from ReadLine on invalid UTF-8, got runtime error: %v", err)
	}
	if !strings.HasPrefix(out1.String(), "true|") || !strings.Contains(out1.String(), "invalid UTF-8") {
		t.Fatalf("expected Error value containing 'invalid UTF-8', got %q", out1.String())
	}

	// Test ReadString returns Error value on invalid UTF-8
	ev2 := NewEvaluator()
	ev2.SetInput(strings.NewReader("\xff\xfe\xfd:"))
	var out2 strings.Builder
	ev2.SetOutput(&out2)
	codeReadString := `
s = Stdin.ReadString(":")!
print (s is Error), "|", s
`
	prog2 := parser.NewParser(lexer.NewLexer(codeReadString)).ParseProgram()
	if _, err := ev2.EvalProgram(prog2); err != nil {
		t.Fatalf("expected Error value from ReadString on invalid UTF-8, got runtime error: %v", err)
	}
	if !strings.HasPrefix(out2.String(), "true|") || !strings.Contains(out2.String(), "invalid UTF-8") {
		t.Fatalf("expected Error value containing 'invalid UTF-8', got %q", out2.String())
	}

	// Test valid UTF-8 multibyte strings work cleanly
	ev3 := NewEvaluator()
	ev3.SetInput(strings.NewReader("こんにちは\n世界:"))
	codeValid := `
l = Stdin.ReadLine()!
s = Stdin.ReadString(":")!
if l != "こんにちは":
    1 / 0
if s != "世界:":
    1 / 0
`
	prog3 := parser.NewParser(lexer.NewLexer(codeValid)).ParseProgram()
	if _, err := ev3.EvalProgram(prog3); err != nil {
		t.Fatalf("unexpected error on valid UTF-8: %v", err)
	}
}

func TestEvalDictTypeAnnotationAndIsExpr(t *testing.T) {
	code := `
d: {String: Int} = {"count": 42}
print d["count"]
print " "

print ({"a": 1!} is {String: Int})
print " "
print ({"a": "s"!} is {String: Int})
print " "
print ({"a": 1!} is {String: Int | Nil})
print " "
print (42 is {String: Int})
print " "

empty: {String: Int} = {}
print empty.Len()
print " "

lazyDict = {"a": 1, "b": 1 / 0}
print (lazyDict is {String: Int})
print " "

# Unevaluated value is not checked:
unevalDict = {"a": "not_int"}
print (unevalDict is {String: Int})
print " "
_ = unevalDict["a"]!
print (unevalDict is {String: Int})
print " "

def id(x):
    x

anyDict: {String: Int} = {"a": id(99)}
print anyDict["a"]
print " "

def lookup(table: {String: Int}, key: String): Int:
    table[key]

print lookup({"foo": 100}, "foo")
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected error evaluating code with dict type annot: %v", err)
	}
	expected := "42 true false true false 0 true false false 99 100"
	if strings.TrimSpace(out) != expected {
		t.Fatalf("expected output %q, got %q", expected, strings.TrimSpace(out))
	}
}

func TestEvalMatchWithDictPattern(t *testing.T) {
	code := `
def test_match(v):
    match v:
        case {String: Int}:
            "int-dict"
        case {String: String}:
            "str-dict"
        case _:
            "other"

print test_match({"a": 10!})
print " "
print test_match({"b": "hello"!})
print " "
print test_match(123)
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected error in match with dict pattern: %v", err)
	}
	expected := "int-dict str-dict other"
	if strings.TrimSpace(out) != expected {
		t.Fatalf("expected %q, got %q", expected, strings.TrimSpace(out))
	}
}

func TestEvalDictKeyTypeStrictness(t *testing.T) {
	// 1. Separate keys for 1 and "1", true and "true"
	code1 := `
d = {1: "int_one", "1": "str_one", true: "bool_true", "true": "str_true"}
print d.Len()
print " "
print d[1]
print " "
print d["1"]
print " "
print d[true]
print " "
print d["true"]
`
	out1, err := runLesCode(code1)
	if err != nil {
		t.Fatalf("unexpected error evaluating code1: %v", err)
	}
	expected1 := "4 int_one str_one bool_true str_true"
	if strings.TrimSpace(out1) != expected1 {
		t.Fatalf("expected %q, got %q", expected1, strings.TrimSpace(out1))
	}

	// 2. Cross-type lookup must fail with runtime error
	code2 := `
d = {1: "only_int"}
print d["1"]
`
	_, err2 := runLesCode(code2)
	if err2 == nil {
		t.Fatalf("expected error accessing d[\"1\"] when key is Int 1, but got nil")
	}
	if !strings.Contains(err2.Error(), "key not found in dict: 1") {
		t.Fatalf("expected 'key not found in dict: 1', got %v", err2)
	}

	code3 := `
d = {"true": "str_true"}
print d[true]
`
	_, err3 := runLesCode(code3)
	if err3 == nil {
		t.Fatalf("expected error accessing d[true] when key is String \"true\", but got nil")
	}
	if !strings.Contains(err3.Error(), "key not found in dict: true") {
		t.Fatalf("expected 'key not found in dict: true', got %v", err3)
	}

	// 3. 'is' check distinguishes key types
	code4 := `
intDict = {1: "val"}
print (intDict is {Int: String})
print " "
print (intDict is {String: String})
print " "

mixedDict = {1: "a", "1": "b"}
print (mixedDict is {Int | String: String})
print " "
print (mixedDict is {Int: String})
print " "
print (mixedDict is {String: String})
`
	out4, err := runLesCode(code4)
	if err != nil {
		t.Fatalf("unexpected error evaluating code4: %v", err)
	}
	expected4 := "true false true false false"
	if strings.TrimSpace(out4) != expected4 {
		t.Fatalf("expected %q, got %q", expected4, strings.TrimSpace(out4))
	}
}

func TestThunkTypeDetermination(t *testing.T) {
	// 1. Literal dict (1B: constant literal immediate evaluation)
	code1 := `
d = {"a": "hello"}
print (d is {String: Int})
print " "
print (d is {String: String})
`
	out1, err := runLesCode(code1)
	if err != nil {
		t.Fatalf("unexpected error in code1: %v", err)
	}
	if out1 != "false true" {
		t.Fatalf("expected 'false true', got %q", out1)
	}

	// 2. Expression dict (1A: inferred type propagated, non-forcing resolution)
	code2 := `
d = {"a": "he" + "llo"}
print (d is {String: Int})
print " "
print (d is {String: String})
`
	out2, err := runLesCode(code2)
	if err != nil {
		t.Fatalf("unexpected error in code2: %v", err)
	}
	if out2 != "false true" {
		t.Fatalf("expected 'false true', got %q", out2)
	}

	// 3. Delayed exception expression (1A: compatible inferred type skips force; incompatible rejects without force)
	code3 := `
d = {"a": 1 / 0}
print (d is {String: Int})
print " "
print (d is {String: String})
`
	out3, err := runLesCode(code3)
	if err != nil {
		t.Fatalf("unexpected error in code3 (should not force 1/0): %v", err)
	}
	if out3 != "true false" {
		t.Fatalf("expected 'true false', got %q", out3)
	}

	// 4. Dynamic unannotated function return (TypeUnknown preserves laziness until forced)
	code4 := `

def get_val(x):
    x

d = {"a": get_val("hello")}
print (d is {String: Int})
print " "
_ = d["a"]!
print (d is {String: Int})
`
	out4, err := runLesCode(code4)
	if err != nil {
		t.Fatalf("unexpected error in code4: %v", err)
	}
	if out4 != "true false" {
		t.Fatalf("expected 'true false', got %q", out4)
	}

	// 5. Tuple with constant literals, inferred expressions, and delayed exceptions
	code5 := `
t1 = (1, "hello")
print (t1 is (Int, Int))
print " "
print (t1 is (Int, String))
print " "

t2 = (1, "he" + "llo")
print (t2 is (Int, Int))
print " "
print (t2 is (Int, String))
print " "

t3 = (1, 1 / 0)
print (t3 is (Int, Int))
print " "
print (t3 is (Int, String))
`
	out5, err := runLesCode(code5)
	if err != nil {
		t.Fatalf("unexpected error in code5: %v", err)
	}
	if out5 != "false true false true true false" {
		t.Fatalf("expected 'false true false true true false', got %q", out5)
	}
}

func TestRadixIntegerLiteralsAndDigitSeparators(t *testing.T) {
	code := `
b1 = 0b1010
b2 = 0B1100_0011
o1 = 0o755
o2 = 0O644
d1 = 0d100
d2 = 0D1_000_000
x1 = 0xdead_beef
x2 = 0XFF
sep_int = 1_000_000
sep_float = 3.14159_26535
sep_float2 = 1_000.5_0

print b1, " "
print b2, " "
print o1, " "
print o2, " "
print d1, " "
print d2, " "
print x1, " "
print x2, " "
print sep_int, " "
print sep_float, " "
print sep_float2
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := "10 195 493 420 100 1000000 3735928559 255 1000000 3.1415926535 1000.5"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestInvalidNumericLiterals(t *testing.T) {
	invalidCases := []struct {
		name string
		code string
	}{
		{"consecutive dots", "x = 1.2.3\nprint x"},
		{"trailing underscore", "x = 1_\nprint x"},
		{"invalid prefix suffix", "x = 0a0\nprint x"},
		{"leading dot float without zero", "x = .1\nprint x"},
		{"trailing dot float without zero", "x = 1.\nprint x"},
		{"consecutive underscores", "x = 123__456\nprint x"},
		{"incomplete hex prefix", "x = 0x\nprint x"},
		{"incomplete binary prefix", "x = 0b\nprint x"},
		{"underscore immediately after prefix", "x = 0x_12\nprint x"},
		{"float with trailing underscore", "x = 3.14_\nprint x"},
		{"float with underscore after dot", "x = 3._14\nprint x"},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := runLesCode(tc.code)
			if err == nil {
				t.Fatalf("expected syntax/eval error for %q, but succeeded with output %q", tc.code, out)
			}
		})
	}
}

func TestBlockLiteralFollowedByStatement(t *testing.T) {
	code := `
def mymap(t, fn):
  i = 0
  for i < t.Len():
    fn(t[i])
    i = i + 1

mymap(["a", "b"]) do |s|:
  print s, " "

print "done1 "
print "done2"
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := "a b done1 done2"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestStructInitAutoBindingAndValidation(t *testing.T) {
	code := `
struct Person:
    name: String
    age: Int
    city: String = "Tokyo"

    def init(name, age):
        if age < 0:
            error("Age cannot be negative")

p1 = Person("Alice", 30)
p2 = Person(name: "Bob", age: 25)
print p1.name, " ", p1.age, " ", p1.city, " | ", p2.name, " ", p2.age, " ", p2.city
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := "Alice 30 Tokyo | Bob 25 Tokyo"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}

	// Validation failure check
	errCode := `
struct Person:
    name: String
    age: Int
    def init(name, age):
        if age < 0:
            exit(1)

Person("Invalid", -5)
`
	_, err = runLesCode(errCode)
	if err == nil {
		t.Fatalf("expected error for negative age, but succeeded")
	}
	var exitErr *ExitError
	if !errors.As(err, &exitErr) || exitErr.Code != 1 {
		t.Fatalf("expected ExitError with code 1, got %v", err)
	}
}

func TestStructInitExplicitMemberAssign(t *testing.T) {
	code := `
struct Point:
    x: Int
    y: Int

    def init(multiplier: Int, base: Int):
        self.x = base * multiplier
        self.y = (base + 1) * multiplier

p = Point(10, 5)
print p.x, " ", p.y
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := "50 60"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestStructInitImmutabilityOutsideInit(t *testing.T) {
	code := `
struct Point:
    x: Int
    y: Int

    def init(x, y):
        self.x = x
        self.y = y

p = Point(1, 2)
p.x = 100
`
	_, err := runLesCode(code)
	if err == nil {
		t.Fatalf("expected error when mutating immutable struct field outside init, but succeeded")
	}
	if !strings.Contains(err.Error(), "cannot mutate field 'x' of immutable struct 'Point'") {
		t.Fatalf("expected immutable struct mutation error, got: %v", err)
	}
}

func TestStructInitWithCopyUpdate(t *testing.T) {
	code := `
struct Point:
    x: Int
    y: Int

    def init(x, y):
        self.x = x * 10
        self.y = y * 10

p1 = Point(1, 2)
# Copy-update bypasses init and preserves/overrides fields directly
p2 = Point(p1, x: 99)
print p1.x, " ", p1.y, " | ", p2.x, " ", p2.y
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := "10 20 | 99 20"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestStructInitVariadic(t *testing.T) {
	code := `
struct StringList:
    t: (String, ...)

    def init(*t: String):
        ;

    def join():
        res = ""
        i = 0
        for i < t.Len():
            if i > 0:
                res = res + ","
            res = res + t[i]
            i = i + 1
        res

sl0 = StringList()
sl1 = StringList("foo")
sl2 = StringList("foo", "bar")

print sl0.t.Len(), " ", sl1.join(), " ", sl2.join()
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := "0 foo foo,bar"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestEmptyBlockExecution(t *testing.T) {
	code := `
def noop():

struct Item:
    val: Int

    def init(val: Int):

    def clear():

item = Item(42)
r1 = noop()
r2 = item.clear()
print item.val, " ", r1, " ", r2
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := "42 () ()"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestStringIntAndIntString(t *testing.T) {
	code := `
# 1. String.Int() default radix 10
r1 = "123".Int()
r2 = "123a".Int()
r3 = "0x".Int()
r4 = "-42abc".Int()
r5 = "+99xyz".Int()
r6 = "".Int()
r7 = "xyz".Int()

# 2. String.Int(radix) with 2, 8, 16
r8 = "123a".Int(16)
r9 = "0x".Int(16)
r10 = "0b101".Int(2)
r11 = "101".Int(2)
r12 = "755".Int(8)
r13 = "-1010xyz".Int(2)

# 3. Int.String() default radix 10
s1 = 123.String()
s2 = (-42).String()
s3 = 0.String()

# 4. Int.String(radix) with 2, 8, 16
s4 = 255.String(16)
s5 = 10.String(2)
s6 = 493.String(8)
s7 = (-255).String(16)

print r1, " ", r2, " ", r3, " ", r4, " ", r5, " ", r6, " ", r7, " | ", \
      r8, " ", r9, " ", r10, " ", r11, " ", r12, " ", r13, " | ", \
      s1, " ", s2, " ", s3, " | ", \
      s4, " ", s5, " ", s6, " ", s7
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}
	expected := "123 123 0 -42 99 0 0 | 4666 0 0 5 493 -10 | 123 -42 0 | ff 1010 755 -ff"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}

	// 5. Unsupported radix errors
	badRadixCases := []string{
		`"123".Int(3)`,
		`"123".Int(0)`,
		`"123".Int(36)`,
		`123.String(5)`,
		`123.String(12)`,
	}
	for _, badCode := range badRadixCases {
		_, err := runLesCode(badCode)
		if err == nil {
			t.Fatalf("expected error for bad radix code: %s, got nil", badCode)
		}
		if !strings.Contains(err.Error(), "unsupported radix") {
			t.Fatalf("expected 'unsupported radix' error, got: %v", err)
		}
	}

	// 6. Arbitrary-precision large integer parsing & MinInt64
	codeOverflow := `
maxOverflow = "99999999999999999999999999999".Int()
minOverflow = "-99999999999999999999999999999".Int()
exactMin = "-9223372036854775808".Int()
exactMax = "9223372036854775807".Int()
print maxOverflow, " ", minOverflow, " ", exactMin, " ", exactMax
`
	outOvf, err := runLesCode(codeOverflow)
	if err != nil {
		t.Fatalf("unexpected eval error on overflow code: %v", err)
	}
	expectedOvf := "99999999999999999999999999999 -99999999999999999999999999999 -9223372036854775808 9223372036854775807"
	if outOvf != expectedOvf {
		t.Fatalf("expected %q, got %q", expectedOvf, outOvf)
	}
}

func TestFunctionTypeReflection(t *testing.T) {
	code := `
def add(a: Int, b: Int): Int:
    a + b

def inc(x: Int): Int:
    x + 1

def answer(): Int:
    42

def sum(*nums: Int): Int:
    0

f = |x: String|: x + "!"

struct Person:
    name: String
    def Greet(): String:
        "Hello"

p = Person("Alice")

print add.Type(), "|"
print inc.Type(), "|"
print answer.Type(), "|"
print sum.Type(), "|"
print f.Type(), "|"
print p.Greet.Type(), "|"
print print.Type(), "|"
print exit.Type(), "|"
print Bytes.Type(), "|"
print gets.Type(), "|"
s = "test"
print s.Ord.Type(), "|"
print s.Bytes.Type()
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected eval error in TestFunctionTypeReflection: %v", err)
	}

	expected := "(Int, Int) -> Int|(Int) -> Int|() -> Int|(Int, ...) -> Int|(String) -> String|() -> String|(Show, ...) -> ()|(Int) -> Nil|(String | Bytes) -> Bytes|() -> String | Nil|() -> Int|() -> Bytes"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}

	edgeCode := `
import bufio
import io

shadowed = 123

def outer(): String:
    def shadowed(s: String): String:
        s
    if true:
        def inIf(n: Int): Bool:
            n > 0
        return shadowed.Type() + "|" + inIf.Type()
    return ""

varLambda = |*nums: Int|: 0

def withBlock(&b: (Int) -> String): String:
    b.Type()

blkType = withBlock() do |x: Int|:
    "ok"

struct Base:
    def BaseVal(): Int:
        10

struct Sub:
    Base

sub = Sub()
errObj = Error("fail")

print outer(), "|"
print varLambda.Type(), "|"
print blkType, "|"
print sub.BaseVal.Type(), "|"
print Stdin.ReadLine.Type(), "|"
print Stdout.Write.Type(), "|"
print Stderr.Write.Type(), "|"
print (bufio::Reader).Type(), "|"
print Error.Type(), "|"
print errObj.Message.Type(), "|"
print shadowed == 123, "|"
def topAdd(a: Int, b: Int): Int:
    a + b
print topAdd is (Int, Int) -> Int, "|"
print topAdd is (String) -> String, "|"
print topAdd is Function
`
	edgeOut, err := runLesCode(edgeCode)
	if err != nil {
		t.Fatalf("unexpected eval error in edgeCode: %v", err)
	}
	expectedEdge := "(String) -> String|(Int) -> Bool|(Int, ...) -> Int|(Int) -> String|() -> Int|() -> String | Nil | Error|(Bytes) -> Int | Error|(Bytes) -> Int | Error|(io.Reader) -> bufio.Reader|(Show) -> Error|() -> String|true|true|false|true"
	if edgeOut != expectedEdge {
		t.Fatalf("expected %q, got %q", expectedEdge, edgeOut)
	}

	// Test StructDef constructor reflection and &block method reflection
	structReflectCode := `
interface List:
    Each(block)

struct StringList:
    t: (String, ...)

    def init(*t: String):
        ()

    def Each(&block: (String) -> ()) -> ():
        ()

    def Map(prefix: String, &block: (String) -> String) -> (String, ...):
        ()

sl = StringList("a", "b")
print StringList.Type(), "|"
print sl.Each.Type(), "|"
print sl.Map.Type(), "|"
print StringList is (String, ...) -> StringList, "|"
print StringList is Function, "|"
print sl.Each is ((String) -> ()) -> (), "|"
print sl is List
`
	structReflectOut, err := runLesCode(structReflectCode)
	if err != nil {
		t.Fatalf("unexpected eval error in structReflectCode: %v", err)
	}
	expectedStructReflect := "(String, ...) -> StringList|((String) -> ()) -> ()|(String, (String) -> String) -> (String, ...)|true|true|true|true"
	if structReflectOut != expectedStructReflect {
		t.Fatalf("expected %q, got %q", expectedStructReflect, structReflectOut)
	}
}

func TestOperatorMethodsAndEqualComparableInterfaces(t *testing.T) {
	code := `
struct Vec2:
    x: Int
    y: Int

    def +(other: Vec2):
        Vec2(x: x + other.x, y: y + other.y)

    def -(other: Vec2):
        Vec2(x: x - other.x, y: y - other.y)

    def -():
        Vec2(x: -x, y: -y)

    def +():
        self

    def ==(other: Vec2):
        x == other.x && y == other.y

    def <(other: Vec2):
        x < other.x

    def [](idx: Int):
        idx == 0 ? x : y

v1 = Vec2(x: 1, y: 2)
v2 = Vec2(x: 3, y: 4)

v3 = v1 + v2
print v3.x
print ", "
print v3.y
print "|"

v4 = v2 - v1
print v4.x
print ", "
print v4.y
print "|"

neg = -v1
print neg.x
print ", "
print neg.y
print "|"

pos = +v1
print pos.x
print ", "
print pos.y
print "|"

print (v1 == v2)
print "|"
print (v1 != v2)
print "|"
print (v1 == Vec2(x: 1, y: 2))
print "|"
print (v1 != Vec2(x: 1, y: 2))
print "|"
print (v1 < v2)
print "|"
print v1[0]
print ", "
print v1[1]
print "|"

# Test dot access on operators
print ((42).+(10))
print "|"
print ((42).-())
print "|"
print ((42).+())
print "|"
print (("hello").[](1))
print "|"

# Overload reflection on + and -
print (42).+.Type()
print "|"
print (42).-.Type()
print "|"

# Pipeline unary
print 42 |> -
print "|"
print (-5) |> +
print "|"

# Equatable & Comparable interfaces
print (42 is Equatable)
print "|"
print (42 is Comparable)
print "|"
print ("abc" is Equatable)
print "|"
print ("abc" is Comparable)
print "|"
print ((Bytes("abc")) is Comparable)
print "|"
print (v1 is Equatable)
print "|"
print (v1 is Comparable)
print "|"
print (v1 <= v2)
print "|"
print (v2 > v1)
print "|"
print (v2 >= v1)
print "|"
print ((|x|: x) is Equatable)
print "|"
print ((1, 2).[].Type())
print "|"
print (10 |> - |> (|x|: x + 5))
print "|"
print (42 |> -(5))
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected eval error in TestOperatorMethodsAndEqualComparableInterfaces: %v", err)
	}

	expected := "4, 6|2, 2|-1, -2|1, 2|false|true|true|false|true|1, 2|52|-42|42|e|() -> Int | (Int) -> Int|() -> Int | (Int) -> Int|-42|-5|true|true|true|true|true|true|true|true|true|true|false|(Int) -> Int|-5|37"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestInferredFunctionAndMethodTypeReflection(t *testing.T) {
	code := `
def noop():
    ;

def loopVoid(t: (String, ...)):
    i = 0
    for i < t.Len():
        i = i + 1

def branchInt(x: Int):
    if x > 0:
        return 1
    return 2

def branchUnion(x: Int):
    if x > 0:
        return "pos"
    return 0

def fib(n: Int):
    if n <= 1:
        return n
    return fib(n - 1) + fib(n - 2)

struct Calculator:
    def init():
        ;

    def clear():
        x = 0

    def abs(x: Int):
        if x >= 0:
            x
        else:
            -x

calc = Calculator()

print noop.Type()
print "|"
print loopVoid.Type()
print "|"
print branchInt.Type()
print "|"
print branchUnion.Type()
print "|"
print fib.Type()
print "|"
print Calculator.Type()
print "|"
print calc.clear.Type()
print "|"
print calc.abs.Type()
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected eval error in TestInferredFunctionAndMethodTypeReflection: %v", err)
	}

	expected := "() -> ()|((String, ...)) -> ()|(Int) -> Int|(Int) -> String | Int|(Int) -> Int|() -> Calculator|() -> ()|(Int) -> Int"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestBitwiseOperatorsEval(t *testing.T) {
	code := `
print (~0), " "
print (~(-1)), " "
print (~5), " "
print (12 & 10), " "
print (12 | 10), " "
print (12 ^ 10), " "
print (1 << 3), " "
print (-1 << 2), " "
print (16 >> 2), " "
print (-1 >> 1), " "
print (1 << 64), " "
print (1 >> 64), " "
print (-1 >> 64), " "
print (1 << -1), " "
print (16 >> -2), " "
print (-8 >> 1), " "
print (1 | 2 ^ 2 & 2 == 1), " "
print (1 | 2 is Int), " "
print (0 |> ~), " "
print (15 |> &(10)), " "
print (1 |> <<(4)), " "
print (-8 |> >>(1))
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected eval error in TestBitwiseOperatorsEval: %v", err)
	}

	expected := "-1 0 -6 8 14 6 8 -4 4 -1 18446744073709551616 0 -1 0 64 -4 true true -1 10 16 -4"
	if out != expected {
		t.Fatalf("expected:\n%s\ngot:\n%s", expected, out)
	}

	// Custom struct operator methods and method tear-offs
	structCode := `
struct Flag:
    val: Int
    def ~(self) -> Flag:
        Flag(val: ~self.val)
    def &(self, other: Flag) -> Flag:
        Flag(val: self.val & other.val)
    def |(self, other: Flag) -> Flag:
        Flag(val: self.val | other.val)
    def ^(self, other: Flag) -> Flag:
        Flag(val: self.val ^ other.val)
    def <<(self, n: Int) -> Flag:
        Flag(val: self.val << n)
    def >>(self, n: Int) -> Flag:
        Flag(val: self.val >> n)

f1 = Flag(val: 12)
f2 = Flag(val: 10)
print (~f1).val, " "
print (f1 & f2).val, " "
print (f1 | f2).val, " "
print (f1 ^ f2).val, " "
print (f1 << 1).val, " "
print (f1 >> 1).val, " "

# Builtin Int operator method call
andFn = (12).&
print andFn(10), " "
tildeFn = (0).~
print tildeFn(), " "

# Pipeline into lambda
pipeLam = 5 |> |v|: v * 2 + 1
print pipeLam, " "

# Interface check with bitwise operator method
interface BitwiseNot:
    ~(): Int

interface BadNot:
    ~(x: Int): Int

print (42 is BitwiseNot), " "
print (42 is BadNot)
`
	outStruct, err := runLesCode(structCode)
	if err != nil {
		t.Fatalf("unexpected eval error for custom struct operators: %v", err)
	}
	expectedStruct := "-13 8 14 6 24 6 8 -1 11 true false"
	if outStruct != expectedStruct {
		t.Fatalf("expected struct:\n%s\ngot:\n%s", expectedStruct, outStruct)
	}
	// Interface with explicit self and builtin operator arity matching
	extraCode := `
interface Negatable:
    -(): Int

interface Adder:
    +(other: Int): Int

interface ExplicitSelfBitwise:
    ~(self): Int
    &(self, other: Int): Int

interface BadStringer:
    String(x: String): String

interface StrBitAnd:
    &(other: String): Int

interface MyShow:
    Inspect(self): String

print (10 is Negatable), " "
print (10 is Adder), " "
print (10 is ExplicitSelfBitwise), " "
print (10 is BadStringer), " "
print (10 is StrBitAnd), " "
print (10 is MyShow)
`
	outExtra, err := runLesCode(extraCode)
	if err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}
	expectedExtra := "true true true false false true"
	if outExtra != expectedExtra {
		t.Fatalf("expected:\n%s\ngot:\n%s", expectedExtra, outExtra)
	}
}

func TestArbitraryPrecisionInt(t *testing.T) {
	code := `
a = 9223372036854775807
b = a + 1
c = b - 1
print (b.String()), " "
print (c.String()), " "

# Multiplication & division expansion and demotion
huge = 1 << 100
small = huge >> 90
print (small == 1024), " "

divSmall = huge / (1 << 90)
print (divSmall == 1024), " "

rem = huge % ((1 << 90) + 1)
print (rem > 0), " "

# MinInt64 negation
minVal = -9223372036854775808
negMin = -minVal
print (negMin == b), " "

# Comparisons between small and big Int
print (b > a), " "
print (a < b), " "
print (b == a + 1), " "
print (b != a), " "
print (-b == minVal), " "
print (-(b + 1) < minVal), " "

# Bitwise on big integers
print (b & a), " "
print (b | a == (1 << 64) - 1), " "
print (b ^ a == (1 << 64) - 1), " "
print (~b == -b - 1), " "

# Ruby shift semantics
print (100 << -2), " "
print (100 >> -2), " "
print (-100 >> 2), " "
print (-1 >> 100), " "
print (1 >> 100), " "

# String and radix formatting / parsing
hexStr = b.String(16)
print hexStr, " "
parsedHex = hexStr.Int(16)
print (parsedHex == b), " "

# Dict keying with big Int
d = {b: "huge", a: "max64"}
print d[b], " "
print d[a]
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected eval error in TestArbitraryPrecisionInt: %v", err)
	}

	expected := "9223372036854775808 9223372036854775807 true true true true true true true true true true 0 true true true 25 400 -25 -1 0 8000000000000000 true huge max64"
	if out != expected {
		t.Fatalf("expected:\n%s\ngot:\n%s", expected, out)
	}

	// Verify huge shift limit safety
	_, err = runLesCode("1 << 100000000")
	if err == nil {
		t.Fatalf("expected error for excessive shift count, got nil")
	}
	if !strings.Contains(err.Error(), "shift count too large") {
		t.Fatalf("expected 'shift count too large' error, got %v", err)
	}

	// Verify chained shift limit safety
	_, err = runLesCode("(1 << 60000000) << 60000000")
	if err == nil {
		t.Fatalf("expected error for chained excessive shift count, got nil")
	}
	if !strings.Contains(err.Error(), "shift count too large") {
		t.Fatalf("expected 'shift count too large' error, got %v", err)
	}

	// Verify exit with big int preserves non-zero exit code
	ev := NewEvaluator()
	prog := parser.NewParser(lexer.NewLexer("exit(1 << 70)")).ParseProgram()
	_, err = ev.EvalProgram(prog)
	if exitErr, ok := err.(*ExitError); !ok || exitErr.Code == 0 {
		t.Fatalf("expected non-zero ExitError, got %v", err)
	}
}

func TestUserDefinedGenericsEval(t *testing.T) {
	// 1. Generic struct with call-site inference and explicit instantiation
	code1 := `
struct Box[T]:
    val: T

b1 = Box(10)
b2 = Box[String]("hello")
print b1.Type(), "\n"
print b1.val, "\n"
print (b1 is Box[Int]), "\n"
print (b1 is Box), "\n"
print (b1 is Box[String]), "\n"
print b2.Type(), "\n"
print b2.val, "\n"
print (b2 is Box[String]), "\n"
print (b2 is Box[Int]), "\n"
`
	out1, err := runLesCode(code1)
	if err != nil {
		t.Fatalf("code1 failed: %v", err)
	}
	expected1 := strings.Join([]string{
		"Box[Int]",
		"10",
		"true",
		"true",
		"false",
		"Box[String]",
		"hello",
		"true",
		"false",
	}, "\n")
	if out1 != expected1 {
		t.Fatalf("unexpected output for code1:\ngot:\n%s\nexpected:\n%s", out1, expected1)
	}

	// 2. Multi-parameter generic struct
	code2 := `
struct Pair[K, V]:
    first: K
    second: V

p = Pair("answer", 42)
print p.Type(), "\n"
print (p is Pair[String, Int]), "\n"
print (p is Pair[Int, String]), "\n"
print (p is Pair), "\n"
`
	out2, err := runLesCode(code2)
	if err != nil {
		t.Fatalf("code2 failed: %v", err)
	}
	expected2 := strings.Join([]string{
		"Pair[String, Int]",
		"true",
		"false",
		"true",
	}, "\n")
	if out2 != expected2 {
		t.Fatalf("unexpected output for code2:\ngot:\n%s\nexpected:\n%s", out2, expected2)
	}

	// 3. Generic function inference, explicit specialization, and constraints
	code3 := `
def id[T](x: T) -> T:
    x

print id(123), "\n"
print id[String]("abc"), "\n"

def add[T: Int | Float](a: T, b: T) -> T:
    a + b

print add(10, 20), "\n"
print add(1.5, 2.5), "\n"
`
	out3, err := runLesCode(code3)
	if err != nil {
		t.Fatalf("code3 failed: %v", err)
	}
	expected3 := strings.Join([]string{
		"123",
		"abc",
		"30",
		"4",
	}, "\n")
	if out3 != expected3 {
		t.Fatalf("unexpected output for code3:\ngot:\n%s\nexpected:\n%s", out3, expected3)
	}

	// 4. Pattern matching with generic types
	code4 := `
struct Container[T]:
    item: T

def inspect(c):
    match c:
        case Container[Int]:
            "container of int: " + c.item.Inspect()
        case Container[String]:
            "container of string: " + c.item
        case _:
            "something else"

print inspect(Container(42)), "\n"
print inspect(Container("apple")), "\n"
print inspect(Container(true)), "\n"
`
	out4, err := runLesCode(code4)
	if err != nil {
		t.Fatalf("code4 failed: %v", err)
	}
	expected4 := strings.Join([]string{
		"container of int: 42",
		"container of string: apple",
		"something else",
	}, "\n")
	if out4 != expected4 {
		t.Fatalf("unexpected output for code4:\ngot:\n%s\nexpected:\n%s", out4, expected4)
	}

	// 5. Generic interface implementation check
	code5 := `
interface Iterator[T]:
    Next(): T

struct IntIter:
    val: Int
    def Next() -> Int:
        self.val

struct StrIter:
    val: String
    def Next() -> String:
        self.val

i = IntIter(100)
s = StrIter("stream")

print (i is Iterator[Int]), "\n"
print (i is Iterator[String]), "\n"
print (i is Iterator), "\n"
print (s is Iterator[String]), "\n"
print (s is Iterator[Int]), "\n"
`
	out5, err := runLesCode(code5)
	if err != nil {
		t.Fatalf("code5 failed: %v", err)
	}
	expected5 := strings.Join([]string{
		"true",
		"false",
		"true",
		"true",
		"false",
	}, "\n")
	if out5 != expected5 {
		t.Fatalf("unexpected output for code5:\ngot:\n%s\nexpected:\n%s", out5, expected5)
	}

	// 6. Generic struct laziness preservation
	code6 := `
struct LazyBox[T]:
    val: T

b = LazyBox(1 / 0)
print (b is LazyBox), "\n"
`
	out6, err := runLesCode(code6)
	if err != nil {
		t.Fatalf("lazy generic struct failed unexpectedly: %v", err)
	}
	if strings.TrimSpace(out6) != "true" {
		t.Fatalf("expected true, got %q", out6)
	}

	// 7. Generic function with self-referential / F-bounded constraint
	code7 := `
interface Ord[T]:
    <=(other: T): Bool

struct Item:
    num: Int
    def <=(other: Item) -> Bool:
        self.num <= other.num

def getMin[T: Ord[T]](a: T, b: T) -> T:
    if a <= b:
        a
    else:
        b

it1 = Item(10)
it2 = Item(20)
m = getMin(it1, it2)
print m.num, "\n"
`
	out7, err := runLesCode(code7)
	if err != nil {
		t.Fatalf("code7 failed: %v", err)
	}
	if strings.TrimSpace(out7) != "10" {
		t.Fatalf("expected 10, got %q", out7)
	}

	// 8. Inferred generic struct method reflection and interface satisfaction
	code8 := `
interface Getter[T]:
    Get(): T

struct Box[T]:
    val: T
    def Get(): T:
        self.val

b = Box(10)
print b.Get.Type(), "\n"
print (b is Getter[Int]), "\n"
print (b is Getter[String]), "\n"
`
	out8, err := runLesCode(code8)
	if err != nil {
		t.Fatalf("code8 failed: %v", err)
	}
	expected8 := strings.Join([]string{
		"() -> Int",
		"true",
		"false",
	}, "\n")
	if strings.TrimSpace(out8) != strings.TrimSpace(expected8) {
		t.Fatalf("unexpected output for code8:\ngot:\n%s\nexpected:\n%s", out8, expected8)
	}

	// 9. Embedded generic interface satisfaction
	code9 := `
interface Source[T]:
    Fetch(): T

interface Pipeline[T]:
    Source[T]
    Process(): T

struct DataStream:
    val: Int
    def Fetch() -> Int:
        self.val
    def Process() -> Int:
        self.val * 2

ds = DataStream(21)
print (ds is Pipeline[Int]), "\n"
print (ds is Pipeline[String]), "\n"
`
	out9, err := runLesCode(code9)
	if err != nil {
		t.Fatalf("code9 failed: %v", err)
	}
	expected9 := strings.Join([]string{
		"true",
		"false",
	}, "\n")
	if strings.TrimSpace(out9) != strings.TrimSpace(expected9) {
		t.Fatalf("unexpected output for code9:\ngot:\n%s\nexpected:\n%s", out9, expected9)
	}
}

func TestGenericBoxDictAndIndexing(t *testing.T) {
	code := `struct Box[T]:
    val: T

b = Box[{String: Int}]({ "a": 10 })
res1 = b.val["a"]

struct List[T]:
    items: (T, ...)
    def [](i: Int) -> T:
        self.items[i]

l = List((10, 20, 30))
idx = 1
res2 = l[idx]`
	out, err := runLesCode(code + "\nprint(res1)\nprint(res2)")
	if err != nil {
		t.Fatalf("failed: %v", err)
	}
	expected := "1020"
	if strings.TrimSpace(out) != strings.TrimSpace(expected) {
		t.Fatalf("unexpected output:\ngot:\n%s\nexpected:\n%s", out, expected)
	}
}

func TestGenericBugsFixed(t *testing.T) {
	code1 := `
struct Num:
    val: Int
    def ==(other: Num) -> Bool:
        self.val == other.val
    def <(other: Num) -> Bool:
        self.val < other.val

n = Num(10)
c1 = n is Comparable[Num]
c2 = n is Comparable[String]
`
	out1, err := runLesCode(code1 + "\nprint(c1)\nprint(c2)")
	if err != nil {
		t.Fatalf("code1 failed: %v", err)
	}
	if !strings.Contains(out1, "true") || !strings.Contains(out1, "false") {
		t.Fatalf("expected true and false, got:\n%s", out1)
	}

	code2 := `
struct Inner[T]:
    v: T

struct Outer[T]:
    Inner[T]
    items: (T, ...)

o = Outer(items: (1, 2, 3))
tName = o.Type()
inner = o.Inner
`
	out2, err := runLesCode(code2 + "\nprint(\"OUTPUT: \", tName, \" INNER: \", inner.Type())")
	if err != nil {
		t.Fatalf("code2 failed: %v", err)
	}
	if !strings.Contains(out2, "Outer[Int]") || !strings.Contains(out2, "Inner[Int]") {
		t.Fatalf("expected Outer[Int] and Inner[Int], got: %s", out2)
	}

	// 3. Function type param constraint call inference and nested dict type match
	code3 := `
def apply[F: (Int) -> Int](f: F, x: Int) -> Int:
    f(x)

def double(n: Int) -> Int:
    n*2

res = apply(double, 21)

struct NestedDictHolder[T]:
    data: T

h = NestedDictHolder({ { "a": 1 }: true })
`
	out3, err := runLesCode(code3 + "\nprint(res)\nprint(h.Type())")
	if err != nil {
		t.Fatalf("code3 failed: %v", err)
	}
	if !strings.Contains(out3, "42") || !strings.Contains(out3, "NestedDictHolder[{{String: Int}: Bool}]") {
		t.Fatalf("unexpected output for code3: %s", out3)
	}

	// 4. Unary operator on type parameter constraint
	code4 := `
def negate[T: Int](x: T) -> T:
    -x

def invert[T: Int](x: T) -> T:
    ~x

res1 = negate(10)
res2 = invert(0)
`
	out4, err := runLesCode(code4 + "\nprint(res1)\nprint(res2)")
	if err != nil {
		t.Fatalf("code4 failed: %v", err)
	}
	if !strings.Contains(out4, "-10") || !strings.Contains(out4, "-1") {
		t.Fatalf("unexpected output for code4: %s", out4)
	}
}

func TestTupleOperationsAndExtension(t *testing.T) {
	// 1. Basic operations: +, <<, Append, Prepend, Concat, Slice
	code1 := `
t = (1, 2)
t_plus = t + (3, 4)
t_shift = t << 5
t_app = t.Append(6)
t_prep = t.Prepend(0)
t_concat = t.Concat((7, 8), (9,))
t_slice1 = (10, 20, 30, 40).Slice(1, 3)
t_slice2 = (10, 20, 30, 40).Slice(2)
t_slice_neg = (10, 20, 30, 40).Slice(-2, -1)
`
	prog1 := code1 + `
print(t)
print(t_plus)
print(t_shift)
print(t_app)
print(t_prep)
print(t_concat)
print(t_slice1)
print(t_slice2)
print(t_slice_neg)
`
	out1, err := runLesCode(prog1)
	if err != nil {
		t.Fatalf("code1 failed: %v", err)
	}
	expected := []string{
		"(1, 2)",
		"(1, 2, 3, 4)",
		"(1, 2, 5)",
		"(1, 2, 6)",
		"(0, 1, 2)",
		"(1, 2, 7, 8, 9)",
		"(20, 30)",
		"(30, 40)",
		"(30,)",
	}
	for _, exp := range expected {
		if !strings.Contains(out1, exp) {
			t.Errorf("expected output to contain %q, got: %s", exp, out1)
		}
	}

	// 2. Append/Prepend tuple without flattening (nesting)
	code2 := `
t = (1, 2)
nested_app = t.Append((3, 4))
nested_app_multi = t.Append(3, 4)
nested_shift = t << (3, 4)
nested_prep = t.Prepend((0, 0))
nested_prep_multi = t.Prepend(0, 0)
t_single = (0,)
t_single_app = t_single.Append(1, 2)
`
	prog2 := code2 + `
print(nested_app)
print(nested_app_multi)
print(nested_shift)
print(nested_prep)
print(nested_prep_multi)
print(t_single_app)
`
	out2, err := runLesCode(prog2)
	if err != nil {
		t.Fatalf("code2 failed: %v", err)
	}
	if !strings.Contains(out2, "(1, 2, (3, 4))") {
		t.Errorf("expected nested append, got: %s", out2)
	}
	if !strings.Contains(out2, "((0, 0), 1, 2)") {
		t.Errorf("expected nested prepend, got: %s", out2)
	}
	if !strings.Contains(out2, "(0, (1, 2))") {
		t.Errorf("expected single-element tuple multi-arg append, got: %s", out2)
	}

	// 3. Spread syntax in tuple literals
	code3 := `
t = (2, 3)
spread1 = (1, ...t, 4)
spread_empty = (...(), 42)
spread_single = (10, ...(20,))
`
	prog3 := code3 + `
print(spread1)
print(spread_empty)
print(spread_single)
`
	out3, err := runLesCode(prog3)
	if err != nil {
		t.Fatalf("code3 failed: %v", err)
	}
	if !strings.Contains(out3, "(1, 2, 3, 4)") || !strings.Contains(out3, "(42,)") || !strings.Contains(out3, "(10, 20)") {
		t.Errorf("unexpected output for spread: %s", out3)
	}

	// 4. Immutability & Laziness preservation (thunks not forced prematurely)
	// Passing an expression that would cause a runtime panic (division by zero)
	// proves that creating, appending, and slicing tuples does not force the thunk.
	code4 := `
t = (1, 1 / 0)
t2 = t << 2
t3 = t.Slice(0, 1)
t4 = t.Prepend(0)
t5 = t + (3, 4)
print("LAZY_OK")
`
	out4, err := runLesCode(code4)
	if err != nil {
		t.Fatalf("code4 failed: %v", err)
	}
	if !strings.Contains(out4, "LAZY_OK") {
		t.Fatalf("expected laziness preservation without forcing 1 / 0, got: %s", out4)
	}

	// 5. Arbitrary tuple (...) and Dict {...} type annotations
	code5 := `
def check_tuple(x: (...)) -> (...):
    x << 1

def check_dict(d: {...}) -> {...}:
    d

t_res = check_tuple((10, 20))
d_res = check_dict({"a": 1})
is_tup = (1, 2) is (...)
is_dict = {"x": 42} is {...}
`
	prog5 := code5 + `
print(t_res)
print(d_res)
print("IS_TUP:", is_tup)
print("IS_DICT:", is_dict)
`
	out5, err := runLesCode(prog5)
	if err != nil {
		t.Fatalf("code5 failed: %v", err)
	}
	if !strings.Contains(out5, "(10, 20, 1)") || !strings.Contains(out5, "\"a\": 1") {
		t.Errorf("unexpected output for arbitrary type annotations: %s", out5)
	}
	if !strings.Contains(out5, "IS_TUP:true") || !strings.Contains(out5, "IS_DICT:true") {
		t.Errorf("expected is (...) and is {...} to be true, got: %s", out5)
	}

	// 6. Non-forcing right operand for << operator
	code6 := `
t = (1, 2)
# 1 / 0 must not be forced immediately
t_lazy = t << (1 / 0)
print("LAZY_SHIFT_OK")
`
	out6, err := runLesCode(code6)
	if err != nil {
		t.Fatalf("code6 failed: %v", err)
	}
	if !strings.Contains(out6, "LAZY_SHIFT_OK") {
		t.Errorf("expected lazy shift ok, got: %s", out6)
	}

	// 7. Tuple .+ method tear-off and method .Type() reflection
	code7 := `
f = (1, 2).+
res = f((3, 4))
app_type = ((1, 2).Append).Type()
print(res)
print("APP_TYPE:", app_type)
`
	out7, err := runLesCode(code7)
	if err != nil {
		t.Fatalf("code7 failed: %v", err)
	}
	if !strings.Contains(out7, "(1, 2, 3, 4)") {
		t.Errorf("expected tuple .+ tear-off, got: %s", out7)
	}
	if !strings.Contains(out7, "APP_TYPE:(Unknown) -> (Int, Int, Unknown)") {
		t.Errorf("expected accurate method Type reflection, got: %s", out7)
	}

	// 8. 1-element tuple method Type reflection and unpack vs comparison
	code8 := `
single_app_type = ((42,).Append).Type()
single_shift_type = ((42,).<<).Type()
print("SINGLE_APP:", single_app_type)
print("SINGLE_SHIFT:", single_shift_type)

def test_cmp() -> Bool:
    (1, 2) + (3, 4) == (1, 2, 3, 4)

print("CMP_OK:", test_cmp())
`
	out8, err := runLesCode(code8)
	if err != nil {
		t.Fatalf("code8 failed: %v", err)
	}
	if !strings.Contains(out8, "SINGLE_APP:(Unknown) -> (Int, Unknown)") {
		t.Errorf("expected 1-element tuple Append reflection, got: %s", out8)
	}
	if !strings.Contains(out8, "SINGLE_SHIFT:(Unknown) -> (Int, Unknown)") {
		t.Errorf("expected 1-element tuple << reflection, got: %s", out8)
	}
	if !strings.Contains(out8, "CMP_OK:true") {
		t.Errorf("expected CMP_OK:true, got: %s", out8)
	}
}

func TestStringInspectEscapingAndNoToStringAlias(t *testing.T) {
	code := `
s1 = "simple".Inspect()
s2 = "hello\nworld".Inspect()
s3 = "tab\there\r\nand backslash\\".Inspect()
s4 = "say \"hello\"".Inspect()
s5 = "single'quote".Inspect()
s6 = "日本語テスト".Inspect()

print s1, "\n"
print s2, "\n"
print s3, "\n"
print s4, "\n"
print s5, "\n"
print s6, "\n"
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}
	expected := "\"simple\"\n\"hello\\nworld\"\n\"tab\\there\\r\\nand backslash\\\\\"\n\"say \\\"hello\\\"\"\n\"single'quote\"\n\"日本語テスト\""
	if strings.TrimSpace(out) != expected {
		t.Fatalf("expected:\n%s\ngot:\n%s", expected, out)
	}

	// Verify .ToString() is rejected on String
	_, errStr := runLesCode(`"hello".ToString()`)
	if errStr == nil {
		t.Fatalf("expected error calling .ToString() on String, got nil")
	}

	// Verify .ToString() is rejected on Int
	_, errInt := runLesCode(`42.ToString()`)
	if errInt == nil {
		t.Fatalf("expected error calling .ToString() on Int, got nil")
	}
}

func TestTupleAndDictInspectAndCycleDetection(t *testing.T) {
	// 1. Recursive Inspect on Tuple with string elements
	code1 := `
t1 = ("hello", 42).Inspect()
t2 = ("hello",).Inspect()
t3 = (("a", "b"), 1).Inspect()
t4 = ().Inspect()
print t1, "\n", t2, "\n", t3, "\n", t4
`
	out1, err := runLesCode(code1)
	if err != nil {
		t.Fatalf("unexpected eval error in code1: %v", err)
	}
	expected1 := "(\"hello\", 42)\n(\"hello\",)\n((\"a\", \"b\"), 1)\n()"
	if strings.TrimSpace(out1) != expected1 {
		t.Fatalf("expected:\n%s\ngot:\n%s", expected1, out1)
	}

	// 2. Recursive Inspect on Dict with keys and values
	code2 := `
d1 = {"name": "Alice"}.Inspect()
d2 = {1: "one", "two": 2}.Inspect()
d3 = {"nested": (1, "x")}.Inspect()
d4 = {}.Inspect()
print d1, "\n", d2, "\n", d3, "\n", d4
`
	out2, err := runLesCode(code2)
	if err != nil {
		t.Fatalf("unexpected eval error in code2: %v", err)
	}
	expected2 := "{\"name\": \"Alice\"}\n{1: \"one\", \"two\": 2}\n{\"nested\": (1, \"x\")}\n{}"
	if strings.TrimSpace(out2) != expected2 {
		t.Fatalf("expected:\n%s\ngot:\n%s", expected2, out2)
	}

	// 3. Direct self-referential Tuple: a = (1, a)
	code3 := `
a = (1, a)
print a.Inspect()
`
	out3, err := runLesCode(code3)
	if err != nil {
		t.Fatalf("unexpected eval error in code3: %v", err)
	}
	expected3 := "(1, (...))"
	if strings.TrimSpace(out3) != expected3 {
		t.Fatalf("expected:\n%s\ngot:\n%s", expected3, out3)
	}

	// 4. Indirect self-referential Tuple: a = (1, b); b = (2, a)
	code4 := `
a = (1, b)
b = (2, a)
print a.Inspect()
`
	out4, err := runLesCode(code4)
	if err != nil {
		t.Fatalf("unexpected eval error in code4: %v", err)
	}
	expected4 := "(1, (2, (...)))"
	if strings.TrimSpace(out4) != expected4 {
		t.Fatalf("expected:\n%s\ngot:\n%s", expected4, out4)
	}

	// 5. Direct self-referential Dict: d = {"self": d}
	code5 := `
d = {"self": d}
print d.Inspect()
`
	out5, err := runLesCode(code5)
	if err != nil {
		t.Fatalf("unexpected eval error in code5: %v", err)
	}
	expected5 := "{\"self\": {...}}"
	if strings.TrimSpace(out5) != expected5 {
		t.Fatalf("expected:\n%s\ngot:\n%s", expected5, out5)
	}

	// 6. Indirect self-referential Dict: d1 = {"next": d2}; d2 = {"prev": d1}
	code6 := `
d1 = {"next": d2}
d2 = {"prev": d1}
print d1.Inspect()
`
	out6, err := runLesCode(code6)
	if err != nil {
		t.Fatalf("unexpected eval error in code6: %v", err)
	}
	expected6 := "{\"next\": {\"prev\": {...}}}"
	if strings.TrimSpace(out6) != expected6 {
		t.Fatalf("expected:\n%s\ngot:\n%s", expected6, out6)
	}

	// 7. Mixed self-referential Tuple & Dict
	code7 := `
t = (1, d)
d = {"t": t}
print t.Inspect(), "\n", d.Inspect()
`
	out7, err := runLesCode(code7)
	if err != nil {
		t.Fatalf("unexpected eval error in code7: %v", err)
	}
	expected7 := "(1, {\"t\": (...)})\n{\"t\": (1, {...})}"
	if strings.TrimSpace(out7) != expected7 {
		t.Fatalf("expected:\n%s\ngot:\n%s", expected7, out7)
	}

	// 8. DAG / Diamond reference is NOT treated as cycle
	code8 := `
x = (1, "a")
y = (x, x)
print y.Inspect()
`
	out8, err := runLesCode(code8)
	if err != nil {
		t.Fatalf("unexpected eval error in code8: %v", err)
	}
	expected8 := "((1, \"a\"), (1, \"a\"))"
	if strings.TrimSpace(out8) != expected8 {
		t.Fatalf("expected:\n%s\ngot:\n%s", expected8, out8)
	}

	// 9. Self-reference via struct initialization and cycle detection
	code9 := `
struct Node:
    t: Tuple
    d: Dict
    def init(self):
        self.t = (self,)
        self.d = {"node": self}

n = Node()
print n.t.Inspect(), "\n", n.d.Inspect()
`
	out9, err := runLesCode(code9)
	if err != nil {
		t.Fatalf("unexpected eval error in code9: %v", err)
	}
	expected9 := "(Node(t: (...), d: {\"node\": Node(...)}),)\n{\"node\": Node(t: (Node(...),), d: {...})}"
	if strings.TrimSpace(out9) != expected9 {
		t.Fatalf("expected:\n%s\ngot:\n%s", expected9, out9)
	}

	// 10. Direct and indirect cyclic structures printed via print (String()) safely terminate
	code10 := `
a = (1, a)
d = {"k": d}
print a, "\n", d
`
	out10, err := runLesCode(code10)
	if err != nil {
		t.Fatalf("unexpected eval error in code10: %v", err)
	}
	expected10 := "(1, (...))\n{\"k\": {...}}"
	if strings.TrimSpace(out10) != expected10 {
		t.Fatalf("expected:\n%s\ngot:\n%s", expected10, out10)
	}

	// 11. Cyclic tuple used as Dict key safely hashes and inspects
	code11 := `
a = (1, a)
d = {a: "cyclic_key"}
print d.Inspect()
`
	out11, err := runLesCode(code11)
	if err != nil {
		t.Fatalf("unexpected eval error in code11: %v", err)
	}
	expected11 := "{(1, (...)): \"cyclic_key\"}"
	if strings.TrimSpace(out11) != expected11 {
		t.Fatalf("expected:\n%s\ngot:\n%s", expected11, out11)
	}

	// 12. Cyclic tuple equality check terminates safely
	code12 := `
a = (1, a)
print a == a
`
	out12, err := runLesCode(code12)
	if err != nil {
		t.Fatalf("unexpected eval error in code12: %v", err)
	}
	expected12 := "true"
	if strings.TrimSpace(out12) != expected12 {
		t.Fatalf("expected:\n%s\ngot:\n%s", expected12, out12)
	}

	// 13. Mutual cyclic tuple equality terminates safely with true
	code13 := `
a = (1, b)
b = (1, a)
print a == b, "\n", a != b
`
	out13, err := runLesCode(code13)
	if err != nil {
		t.Fatalf("unexpected eval error in code13: %v", err)
	}
	expected13 := "true\nfalse"
	if strings.TrimSpace(out13) != expected13 {
		t.Fatalf("expected:\n%s\ngot:\n%s", expected13, out13)
	}

	// 14. Mutual cyclic tuple with different values returns false
	code14 := `
a = (1, b)
b = (2, a)
print a == b
`
	out14, err := runLesCode(code14)
	if err != nil {
		t.Fatalf("unexpected eval error in code14: %v", err)
	}
	expected14 := "false"
	if strings.TrimSpace(out14) != expected14 {
		t.Fatalf("expected:\n%s\ngot:\n%s", expected14, out14)
	}

	// 15. Method lookup / tear-off on cyclic tuple
	code15 := `
a = (1, a)
f = a.Append
t = f(99)
print t.Inspect()
`
	out15, err := runLesCode(code15)
	if err != nil {
		t.Fatalf("unexpected eval error in code15: %v", err)
	}
	expected15 := "(1, (1, (...)), 99)"
	if strings.TrimSpace(out15) != expected15 {
		t.Fatalf("expected:\n%s\ngot:\n%s", expected15, out15)
	}

	// 16. NewDictValue without keyValues fallback with non-string keys
	nv := NewDictValue(map[DictKey]Value{
		{Type: "Int", Key: "123"}: NewIntValue(456),
	}, nil)
	out16 := nv.Inspect()
	expected16 := "{123: 456}"
	if out16 != expected16 {
		t.Fatalf("expected %s, got %s", expected16, out16)
	}
}

func TestEvalParenOmissionUnaryCall(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		expected string
	}{
		{
			name:     "print negative int",
			code:     "print -1",
			expected: "-1",
		},
		{
			name:     "print positive int",
			code:     "print +42",
			expected: "42",
		},
		{
			name:     "print logical not",
			code:     "print !false",
			expected: "true",
		},
		{
			name:     "print bitwise not",
			code:     "print ~0",
			expected: "-1",
		},
		{
			name:     "print binary minus",
			code:     "a = 10\nb = 3\nprint a - b\n",
			expected: "7",
		},
		{
			name:     "multiple args with unary",
			code:     "a = 5\nprint a, -1, +2\n",
			expected: "5-12",
		},
		{
			name:     "call user function with unary minus",
			code:     "def negate(x):\n    return -x\nnegate -5\nprint negate(-5)\n",
			expected: "5",
		},
		{
			name:     "call user function with unary plus",
			code:     "def add_one(x):\n    return x + 1\nadd_one +9\nprint add_one(+9)\n",
			expected: "10",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := runLesCode(tt.code)
			if err != nil {
				t.Fatalf("unexpected error for %s: %v", tt.name, err)
			}
			if strings.TrimSpace(out) != tt.expected {
				t.Fatalf("expected %q, got %q", tt.expected, strings.TrimSpace(out))
			}
		})
	}
}

func TestInfiniteTupleLenAndIndexing(t *testing.T) {
	code := `
t0 = (...)
t1 = (10, ...)
t2 = (10, 20, ...)
print t0.Len()
print "|"
print t1.Len()
print "|"
print t2.Len()
print "|"
print ().Len()
print "|"
print (10,).Len()
print "|"
print (10, 20).Len()
print "|"
print t0
print "|"
print t1
print "|"
print t2
print "|"
print t1[0]
print "|"
print t1[5]
print "|"
print t2[0]
print "|"
print t2[1]
print "|"
print t2[10]
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}
	expected := "-1|-2|-3|0|1|2|(...)|(10, ...)|(10, 20, ...)|10|10|10|20|20"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestBuiltinIndexableInterfaceEvaluation(t *testing.T) {
	code := `
struct CustomVec:
    x: Float
    y: Float
    def [](i: Int) -> Float:
        i == 0 ? self.x : self.y
    def Len() -> Int:
        2

struct NoLen:
    x: Int
    def [](i: Int) -> Int:
        self.x

v = CustomVec(1.5, 2.5)
nl = NoLen(10)

# Raw Indexable
print ("hello" is Indexable)
print "|"
print (Bytes("abc") is Indexable)
print "|"
print ((1, 2) is Indexable)
print "|"
print ((...) is Indexable)
print "|"
print ((1, ...) is Indexable)
print "|"
print ({"a": 1} is Indexable)
print "|"
print (v is Indexable)
print "|"
print (nl is Indexable)
print "|"
print (42 is Indexable)
print "|"
print (nil is Indexable)
print "|"

# Specialized Indexable[K, V]
print ("hello" is Indexable[Int, String])
print "|"
print ("hello" is Indexable[Int, Int])
print "|"
print (Bytes("abc") is Indexable[Int, Int])
print "|"
print ((1, 2) is Indexable[Int, Int])
print "|"
print ((1, ...) is Indexable[Int, Int])
print "|"
print ((1, "a") is Indexable[Int, Int | String])
print "|"
print ({"k": 10} is Indexable[String, Int])
print "|"
print ({"k": 10} is Indexable[Int, Int])
print "|"
print (v is Indexable[Int, Float])
print "|"
print (v is Indexable[Int, String])
print "|"

# Generic function constrained by Indexable
def first_elem[C: Indexable[Int, V], V](coll: C) -> V:
    coll[0]

print first_elem("world")
print "|"
print first_elem(Bytes("xyz"))
print "|"
print first_elem((42, 43))
print "|"
print first_elem((99, ...))
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}
	expected := "true|true|true|true|true|true|true|false|false|false|true|false|true|true|true|true|true|false|true|false|w|120|42|99"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestInfiniteTupleEdgeCasesAndOperations(t *testing.T) {
	// Item 1: Trailing comma in infinite tuple literals
	// Item 2: Variadic propagation across +, <<, Append, Prepend, Concat, and ==
	// Item 3: Spread with infinite tuple
	// Item 4: Raw is Indexable when user defines K and V structs
	code := `
t_trail0 = (...,)
t_trail1 = (10, ...,)
print t_trail0.Len()
print "|"
print t_trail1.Len()
print "|"

# Variadic propagation
t_inf = (3, ...)
t_add1 = (1, 2) + t_inf
t_add2 = t_inf + (4,)
t_lshift = t_inf << 5
t_app = t_inf.Append(6)
t_prep = t_inf.Prepend(2)
t_cat = (1,).Concat(t_inf, (4,))

print t_add1.Len()
print "|"
print t_add2.Len()
print "|"
print t_lshift.Len()
print "|"
print t_app.Len()
print "|"
print t_prep.Len()
print "|"
print t_cat.Len()
print "|"

# Equality between finite and infinite
print ((1, 2) == (1, 2, ...))
print "|"
print ((1, 2, ...) == (1, 2, ...))
print "|"

# Item 3: Spread infinite tuple
t_sp = (0, ...t_inf)
print t_sp.Len()
print "|"

# Item 4: User defined K and V types should not break raw is Indexable
struct K:
    x: Int
struct V:
    y: String

print ((1, 2) is Indexable)
print "|"
print ((1, ...) is Indexable)
print "|"
print ("test" is Indexable)
print "|"
print ({"k": 1} is Indexable)
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}
	expected := "-1|-2|-4|-3|-3|-3|-3|-4|false|true|-3|true|true|true|true"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}

	// Item 5: Negative indexing error on infinite tuple
	negCode1 := `
t = (1, 2, ...)
print t[-1]
`
	_, err1 := runLesCode(negCode1)
	if err1 == nil || !strings.Contains(err1.Error(), "cannot use negative index on infinite tuple") {
		t.Fatalf("expected negative index error on infinite tuple via [], got: %v", err1)
	}

	negCode2 := `
t = (1, 2, ...)
print (t.[])(-1)
`
	_, err2 := runLesCode(negCode2)
	if err2 == nil || !strings.Contains(err2.Error(), "cannot use negative index on infinite tuple") {
		t.Fatalf("expected negative index error on infinite tuple via method call, got: %v", err2)
	}
}

func TestInfiniteTupleComprehensiveReviewFixes(t *testing.T) {
	// Issue 1: Runtime tuple type checks (is (Int, Int) vs is (Int, ...))
	// Issue 2: t.Type() on infinite tuples
	// Issue 3: MakeDictKey for empty infinite tuple
	// Issue 5: Unpacking & MatchExpr for infinite tuples
	// Issue 6: Tuple.Slice() on infinite tuples
	code := `
# Issue 1: Type matching
print ((1, 2, ...) is (Int, Int))
print "|"
print ((1, 2) is (Int, Int))
print "|"
print ((...) is ())
print "|"
print (() is ())
print "|"
print ((1, 2) is (Int, ...))
print "|"
print ((1, ...) is (Int, ...))
print "|"
print (() is (Int, ...))
print "|"
print ((1,) is (Int, String, ...))
print "|"
t_empty_annot: (Int, ...) = ()
print t_empty_annot.Len()
print "|"
t_prefix_annot: (Int, String, ...) = (10,)
print t_prefix_annot.Len()
print "|"
print ((...) is (Int, ...))
print "|"
print ((1, ...) is (Int, String, ...))
print "|"
print ((1, "a", ...) is (Int, String, ...))
print "|"

# Issue 2 refinement: Struct type inference with infinite tuples
struct Box[T]:
    val: T
b_inf = Box((1, ...))
print b_inf.Type()
print "|"

# Issue 2: Type() method
print (...).Type()
print "|"
print (1, ...).Type()
print "|"
print (1, 2, ...).Type()
print "|"
print (1,).Type()
print "|"
print ().Type()
print "|"

# Issue 3: MakeDictKey
d = {(...): 42}
print d[(...)]
print "|"

# Issue 5: Tuple pattern matching with infinite tuples
res = match (1, 2, ...):
    case (a, b):
        100
    case (a, ...rest):
        200
print res
print "|"

(x, y, ...rest_inf) = (10, ...)
print x
print "|"
print y
print "|"
print rest_inf.Len()
print "|"

# Issue 6: Slice
sl_open = (1, 2, ...).Slice(1)
print sl_open.Len()
print "|"
print sl_open[0]
print "|"
sl_win = (1, 2, ...).Slice(0, 4)
print sl_win.Len()
print "|"
print sl_win[0]
print "|"
print sl_win[3]
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}
	expected := "false|true|false|true|true|true|true|true|0|1|false|false|true|Box[(Int, ...)]|(...)|(Int, ...)|(Int, Int, ...)|(Int)|()|42|200|10|10|-1|-2|2|4|1|2"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}

	// Top-level return of infinite tuple should fail
	errRet := `
return (...)
`
	_, errR := runLesCode(errRet)
	if errR == nil || !strings.Contains(errR.Error(), "return at top level expects Int or Bool") {
		t.Fatalf("expected return error for (...), got: %v", errR)
	}

	// Issue 5: Disallow fixed-length unpack of infinite tuple without rest
	errUnpack := `
(a, b) = (1, 2, ...)
`
	_, errU := runLesCode(errUnpack)
	if errU == nil || !strings.Contains(errU.Error(), "cannot unpack infinite tuple into fixed-length pattern") {
		t.Fatalf("expected unpack error for infinite tuple into fixed-length pattern, got: %v", errU)
	}

	// Issue 6: Disallow negative slice indices on infinite tuples
	errSlice1 := `
(1, ...).Slice(-1)
`
	_, errS1 := runLesCode(errSlice1)
	if errS1 == nil || !strings.Contains(errS1.Error(), "cannot use negative index on infinite tuple") {
		t.Fatalf("expected negative slice start error, got: %v", errS1)
	}

	errSlice2 := `
(1, ...).Slice(0, -1)
`
	_, errS2 := runLesCode(errSlice2)
	if errS2 == nil || !strings.Contains(errS2.Error(), "cannot use negative index on infinite tuple") {
		t.Fatalf("expected negative slice end error, got: %v", errS2)
	}
}

func TestIntAndFloatMethodsAndNumericInterface(t *testing.T) {
	code := `
# 1. Int conversion, rounding, and abs
i1 = 42.Float()
i2 = (-10).Float()
i3 = 0.Float()
i4 = 42.Int()
i5 = (-42).Abs()
i6 = 42.Abs()
i7 = 0.Abs()
i8 = 42.Floor()
i9 = 42.Ceil()
i10 = 42.Round()

# 2. Float conversion, rounding, and abs
f1 = (42.5).Int()
f2 = (-42.5).Int()
f3 = (0.0).Int()
f4 = (-0.0).Int()
f5 = (3.14).Float()
f6 = (-3.14).Abs()
f7 = (3.14).Abs()

# 3. Ruby-style Float rounding: Floor, Ceil, Round
fl1 = (3.2).Floor()
fl2 = (3.7).Floor()
fl3 = (-3.2).Floor()
fl4 = (-3.7).Floor()

ce1 = (3.2).Ceil()
ce2 = (3.7).Ceil()
ce3 = (-3.2).Ceil()
ce4 = (-3.7).Ceil()

ro1 = (1.5).Round()
ro2 = (-1.5).Round()
ro3 = (1.4).Round()
ro4 = (-1.4).Round()
ro5 = (2.5).Round()
ro6 = (-2.5).Round()

# 4. Equatable, Comparable, Numeric interface tests
is_eq1 = 42 is Equatable
is_eq2 = 3.14 is Equatable
is_eq3 = "abc" is Equatable

is_cmp1 = 42 is Comparable
is_cmp2 = 3.14 is Comparable
is_cmp3 = "abc" is Comparable

is_num1 = 42 is Numeric
is_num2 = 3.14 is Numeric
is_num3 = "abc" is Numeric

is_num_int = 42 is Numeric[Int]
is_num_flt = 3.14 is Numeric[Float]
is_num_wrong1 = 42 is Numeric[Float]
is_num_wrong2 = 3.14 is Numeric[Int]

print i1, " ", i2, " ", i3, " | ", \
      i4, " ", i5, " ", i6, " ", i7, " | ", \
      i8, " ", i9, " ", i10, " | ", \
      f1, " ", f2, " ", f3, " ", f4, " | ", \
      f5, " ", f6, " ", f7, " | ", \
      fl1, " ", fl2, " ", fl3, " ", fl4, " | ", \
      ce1, " ", ce2, " ", ce3, " ", ce4, " | ", \
      ro1, " ", ro2, " ", ro3, " ", ro4, " ", ro5, " ", ro6, " | ", \
      is_eq1, " ", is_eq2, " ", is_eq3, " | ", \
      is_cmp1, " ", is_cmp2, " ", is_cmp3, " | ", \
      is_num1, " ", is_num2, " ", is_num3, " | ", \
      is_num_int, " ", is_num_flt, " ", is_num_wrong1, " ", is_num_wrong2
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}
	expected := "42 -10 0 | 42 42 42 0 | 42 42 42 | 42 -42 0 0 | 3.14 3.14 3.14 | 3 3 -4 -4 | 4 4 -3 -3 | 2 -2 1 -1 3 -3 | true true true | true true true | true true false | true true false false"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}

	// 5. Large multi-precision and boundary checks
	codeBig := `
b1 = (-9223372036854775808).Abs()
b2 = (18446744073709551616.0).Int()
b3 = "100000000000000000000000".Int().Float()
print b1, " | ", b2, " | ", b3
`
	outBig, errBig := runLesCode(codeBig)
	if errBig != nil {
		t.Fatalf("unexpected eval error on big numbers: %v", errBig)
	}
	expectedBig := "9223372036854775808 | 18446744073709551616 | 1e+23"
	if outBig != expectedBig {
		t.Fatalf("expected %q, got %q", expectedBig, outBig)
	}

	// 6. Generic function constrained by Numeric (arithmetic, conversions, and relational operators)
	codeGen := `
def add_and_abs[N: Numeric[N]](a: N, b: N) -> N:
    (a + b).Abs()

def min_val[N: Numeric[N]](a: N, b: N) -> N:
    if a < b:
        a
    else:
        b

def are_equal[N: Numeric[N]](a: N, b: N) -> Bool:
    a == b

res1 = add_and_abs(-10, -32)
res2 = add_and_abs(-1.25, -2.75)
m1 = min_val(10, 20)
m2 = min_val(5.5, 2.5)
e1 = are_equal(10, 10)
e2 = are_equal(10, 20)
print res1, " | ", res2, " | ", m1, " ", m2, " | ", e1, " ", e2
`
	outGen, errGen := runLesCode(codeGen)
	if errGen != nil {
		t.Fatalf("unexpected eval error on generic Numeric: %v", errGen)
	}
	expectedGen := "42 | 4 | 10 2.5 | true false"
	if outGen != expectedGen {
		t.Fatalf("expected %q, got %q", expectedGen, outGen)
	}

	// 7. Error cases for arguments
	badArgs := []string{
		"42.Float(1)",
		"42.Int(1)",
		"42.Abs(1)",
		"42.Floor(1)",
		"42.Ceil(1)",
		"42.Round(1)",
		"(3.14).Int(1)",
		"(3.14).Float(1)",
		"(3.14).Abs(1)",
		"(3.14).Floor(1)",
		"(3.14).Ceil(1)",
		"(3.14).Round(1)",
	}
	for _, bad := range badArgs {
		_, err := runLesCode(bad)
		if err == nil {
			t.Fatalf("expected error for bad argument call %s, got nil", bad)
		}
	}

	// 8. Direct Go FloatValue NaN and Inf conversion errors
	if _, err := FloatValue(math.NaN()).ToInt(); err == nil {
		t.Fatalf("expected error converting NaN to Int, got nil")
	}
	if _, err := FloatValue(math.Inf(1)).ToInt(); err == nil {
		t.Fatalf("expected error converting +Inf to Int, got nil")
	}
	if _, err := FloatValue(math.Inf(-1)).ToInt(); err == nil {
		t.Fatalf("expected error converting -Inf to Int, got nil")
	}
	if _, err := FloatValue(math.NaN()).Floor(); err == nil {
		t.Fatalf("expected error converting NaN to Floor, got nil")
	}
	if _, err := FloatValue(math.NaN()).Ceil(); err == nil {
		t.Fatalf("expected error converting NaN to Ceil, got nil")
	}
	if _, err := FloatValue(math.NaN()).Round(); err == nil {
		t.Fatalf("expected error converting NaN to Round, got nil")
	}

	// 9. Script-level Inf and NaN conversion errors
	scriptErrCases := []string{
		"(1e300 * 1e300).Int()",
		"((-1e300) * 1e300).Int()",
		"((1e300 * 1e300) - (1e300 * 1e300)).Int()",
		"(1e300 * 1e300).Floor()",
		"(1e300 * 1e300).Ceil()",
		"(1e300 * 1e300).Round()",
	}
	for _, sc := range scriptErrCases {
		if _, err := runLesCode(sc); err == nil {
			t.Fatalf("expected runtime error for %s, got nil", sc)
		}
	}

	// 10. Unspecialized generic interface embedding with colliding in-scope type identifier
	codeShadow := `
struct T:
    x: Int

print 42 is Numeric, " ", 3.14 is Numeric, " ", 42 is Comparable, " ", 42 is Equatable, " ", 42 is Numeric[T]
`
	outShadow, errShadow := runLesCode(codeShadow)
	if errShadow != nil {
		t.Fatalf("unexpected eval error on type param shadowing: %v", errShadow)
	}
	expectedShadow := "true true true true false"
	if outShadow != expectedShadow {
		t.Fatalf("expected %q, got %q", expectedShadow, outShadow)
	}

	// 11. Float.IsNaN(), Float.IsInfinite(), Float.IsFinite()
	if !FloatValue(math.NaN()).IsNaN() || FloatValue(math.NaN()).IsInfinite() || FloatValue(math.NaN()).IsFinite() {
		t.Fatalf("unexpected FloatValue(NaN) predicate results")
	}
	if FloatValue(math.Inf(1)).IsNaN() || !FloatValue(math.Inf(1)).IsInfinite() || FloatValue(math.Inf(1)).IsFinite() {
		t.Fatalf("unexpected FloatValue(+Inf) predicate results")
	}
	if FloatValue(math.Inf(-1)).IsNaN() || !FloatValue(math.Inf(-1)).IsInfinite() || FloatValue(math.Inf(-1)).IsFinite() {
		t.Fatalf("unexpected FloatValue(-Inf) predicate results")
	}
	if FloatValue(42.5).IsNaN() || FloatValue(42.5).IsInfinite() || !FloatValue(42.5).IsFinite() {
		t.Fatalf("unexpected FloatValue(42.5) predicate results")
	}

	codePredicates := `
inf = 100000000000000000000.0
inf = inf * inf
inf = inf * inf
inf = inf * inf
inf = inf * inf
inf = inf * inf
pos_inf = inf
neg_inf = -inf
nan = inf - inf
normal = 42.5
zero = 0.0

print nan.IsNaN(), " ", nan.IsInfinite(), " ", nan.IsFinite(), " | "
print pos_inf.IsNaN(), " ", pos_inf.IsInfinite(), " ", pos_inf.IsFinite(), " | "
print neg_inf.IsNaN(), " ", neg_inf.IsInfinite(), " ", neg_inf.IsFinite(), " | "
print normal.IsNaN(), " ", normal.IsInfinite(), " ", normal.IsFinite(), " | "
print zero.IsNaN(), " ", zero.IsInfinite(), " ", zero.IsFinite()
`
	outPred, errPred := runLesCode(codePredicates)
	if errPred != nil {
		t.Fatalf("unexpected eval error on Float predicates: %v", errPred)
	}
	expectedPred := "true false false | false true false | false true false | false false true | false false true"
	if outPred != expectedPred {
		t.Fatalf("expected %q, got %q", expectedPred, outPred)
	}

	// Arity validation for IsNaN, IsInfinite, IsFinite
	arityErrCases := []string{
		"(1.0).IsNaN(1)",
		"(1.0).IsInfinite(1)",
		"(1.0).IsFinite(1)",
	}
	for _, ac := range arityErrCases {
		if _, err := runLesCode(ac); err == nil {
			t.Fatalf("expected runtime error for arity mismatch in %s, got nil", ac)
		}
	}
}

func TestModuleDoubleColonScopeAccess(t *testing.T) {
	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)
	mathExports := map[string]Value{
		"Add": &BuiltinFunc{
			Name: "Add",
			Fn: func(args []Value) (Value, error) {
				a := Force(args[0]).(IntValue)
				b := Force(args[1]).(IntValue)
				return a.Add(b), nil
			},
		},
	}
	ev.globalEnv.RegisterModule(&ModuleValue{Name: "math", Exports: mathExports})

	// 1. Function call via module::Func(...)
	codeCall := `print math::Add(10, 20)`
	progCall := parser.NewParser(lexer.NewLexer(codeCall)).ParseProgram()
	if _, err := ev.EvalProgram(progCall); err != nil {
		t.Fatalf("eval module call failed: %v", err)
	}
	if strings.TrimSpace(out.String()) != "30" {
		t.Fatalf("expected 30, got %q", out.String())
	}

	// 2. Direct paren-omitted call at statement start: math::Add 10, 20
	codeDirect := `math::Add 10, 20`
	progDirect := parser.NewParser(lexer.NewLexer(codeDirect)).ParseProgram()
	val, err := ev.EvalProgram(progDirect)
	if err != nil {
		t.Fatalf("eval direct paren-omitted call failed: %v", err)
	}
	if v, ok := Force(val).(IntValue); !ok || v != NewIntValue(30) {
		t.Fatalf("expected 30 from direct call, got %v", val)
	}

	codeUnknown := `print unknownmod::Foo`
	progUnknown := parser.NewParser(lexer.NewLexer(codeUnknown)).ParseProgram()
	if _, err := ev.EvalProgram(progUnknown); err == nil || !strings.Contains(err.Error(), "module 'unknownmod' not found") {
		t.Fatalf("expected module not found error, got %v", err)
	}

	codeOld := `print @math.Add(1, 2)`
	progOld := parser.NewParser(lexer.NewLexer(codeOld)).ParseProgram()
	if _, err := ev.EvalProgram(progOld); err == nil || !strings.Contains(err.Error(), "self") {
		t.Fatalf("expected undefined identifier 'self' error on old @math.Add syntax, got %v", err)
	}

	// Verify generic struct matching with module qualification: val is mod::Struct[T]
	modBoxCode := `
struct Box[T]:
    val: T

def MakeBox[T](x: T) -> Box[T]:
    Box(val: x)
`
	tempDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tempDir, "containers.les"), []byte(modBoxCode), 0644); err != nil {
		t.Fatalf("failed to write containers.les: %v", err)
	}
	evBox := NewEvaluator()
	evBox.SetFileModuleLoader(NewFileModuleLoader(tempDir))
	codeBoxTest := `
import containers
b = containers::Box(42)
res = b is containers::Box[Int]
resStr = b is containers::Box[String]
res
`
	progBox := parser.NewParser(lexer.NewLexer(codeBoxTest)).ParseProgram()
	valBox, errBox := evBox.EvalProgram(progBox)
	if errBox != nil {
		t.Fatalf("eval error on generic module struct check: %v", errBox)
	}
	forcedVal := Force(valBox)
	if bVal, ok := forcedVal.(BoolValue); !ok || !bool(bVal) {
		t.Fatalf("expected b is containers::Box[Int] to be true, got %v", forcedVal)
	}

	vResStr, ok := evBox.globalEnv.Get("resStr")
	if !ok {
		t.Fatalf("expected resStr in globalEnv")
	}
	forcedResStr := Force(vResStr)
	if bVal, ok := forcedResStr.(BoolValue); !ok || bool(bVal) {
		t.Fatalf("expected b is containers::Box[String] to be false, got %v", forcedResStr)
	}
}

func TestEvalEmbeddedModuleTypesAndEmptyMemberGuard(t *testing.T) {
	// 1. Empty member name guard
	ev := NewEvaluator()
	modAccessExpr := &ast.ModuleAccessExpr{
		Module: "io",
		Member: "",
	}
	_, err := ev.globalEnv.evalExpr(modAccessExpr)
	if err == nil {
		t.Fatalf("expected error for empty member name, got nil")
	}
	if !strings.Contains(err.Error(), "empty member name") {
		t.Fatalf("unexpected error: %v", err)
	}

	// 2. Struct embedding a module struct at runtime
	tempDir, err := os.MkdirTemp("", "les_eval_mod_embed_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	baseCode := `
module base

struct Base:
    id: Int = 100

    def GetId(self) -> Int:
        self.id
`
	basePath := filepath.Join(tempDir, "base.les")
	if err := os.WriteFile(basePath, []byte(baseCode), 0644); err != nil {
		t.Fatalf("failed to write base.les: %v", err)
	}

	fml := NewFileModuleLoader(tempDir)
	evMod := NewEvaluator()
	evMod.SetModuleLoader(fml.Load)

	mainCode := `
import base

struct Child:
    base::Base
    name: String

c = Child(name: "test")
cid = c.id
cmeth = c.GetId()
`
	prog := parser.NewParser(lexer.NewLexer(mainCode)).ParseProgram()
	_, err = evMod.EvalProgram(prog)
	if err != nil {
		t.Fatalf("unexpected error evaluating embedded module struct: %v", err)
	}

	vId, ok := evMod.globalEnv.Get("cid")
	if !ok || Force(vId) != NewIntValue(100) {
		t.Fatalf("expected c.id == 100, got %v", vId)
	}
	vMeth, ok := evMod.globalEnv.Get("cmeth")
	if !ok || Force(vMeth) != NewIntValue(100) {
		t.Fatalf("expected c.GetId() == 100, got %v", vMeth)
	}

	// 3. Interface embedding a module interface at runtime
	ifaceCode := `
interface MyReader:
    io::Reader

struct SimpleReader:
    def Read(self, n: Int) -> Bytes | Nil:
        Bytes("data")

r = SimpleReader()
res = r is MyReader
res
`
	progIface := parser.NewParser(lexer.NewLexer(ifaceCode)).ParseProgram()
	valIface, err := ev.EvalProgram(progIface)
	if err != nil {
		t.Fatalf("unexpected error checking interface embedding io::Reader: %v", err)
	}
	if bVal, ok := Force(valIface).(BoolValue); !ok || !bool(bVal) {
		t.Fatalf("expected r is MyReader to be true, got %v", valIface)
	}
}

func TestGenericModuleTypeArgumentMatchingAndNonGenericStructName(t *testing.T) {
	tempDir := t.TempDir()

	containersCode := `
struct Box[T]:
    val: T
`
	if err := os.WriteFile(filepath.Join(tempDir, "containers.les"),
		[]byte(containersCode), 0644); err != nil {
		t.Fatalf("failed to write containers.les: %v", err)
	}

	baseCode := `
struct Item:
    name: String
`
	if err := os.WriteFile(filepath.Join(tempDir, "base.les"),
		[]byte(baseCode), 0644); err != nil {
		t.Fatalf("failed to write base.les: %v", err)
	}

	testCode := `
import containers
import base

struct Item:
    name: String

struct SimpleReader:
    def Read(self, n: Int) -> Bytes | Nil:
        Bytes("data")

r = SimpleReader()
boxReader = containers::Box(val: r)
isReaderBox = boxReader is containers::Box[io::Reader]

item = base::Item(name: "gear")
boxItem = containers::Box(val: item)
isItemBox = boxItem is containers::Box[base::Item]

isItemDirect = item is base::Item
isItemUnqualified = item is Item
`
	ev := NewEvaluator()
	ev.SetFileModuleLoader(NewFileModuleLoader(tempDir))
	prog := parser.NewParser(lexer.NewLexer(testCode)).ParseProgram()
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("eval error: %v", err)
	}

	v1, ok := ev.globalEnv.Get("isReaderBox")
	if !ok || Force(v1) != BoolValue(true) {
		t.Fatalf("expected isReaderBox to be true, got %v", v1)
	}
	v2, ok := ev.globalEnv.Get("isItemBox")
	if !ok || Force(v2) != BoolValue(true) {
		t.Fatalf("expected isItemBox to be true, got %v", v2)
	}
	v3, ok := ev.globalEnv.Get("isItemDirect")
	if !ok || Force(v3) != BoolValue(true) {
		t.Fatalf("expected isItemDirect to be true, got %v", v3)
	}
	v4, ok := ev.globalEnv.Get("isItemUnqualified")
	if !ok || Force(v4) != BoolValue(true) {
		t.Fatalf("expected isItemUnqualified to be true, got %v", v4)
	}
}

func TestDictModuleTypeAndEmbeddedInit(t *testing.T) {
	tempDir := t.TempDir()

	baseCode := `
module base

struct Key:
    id: Int = 1

struct Base:
    id: Int = 100

    def GetId(self) -> Int:
        self.id
`
	if err := os.WriteFile(filepath.Join(tempDir, "base.les"),
		[]byte(baseCode), 0644); err != nil {
		t.Fatalf("failed to write base.les: %v", err)
	}

	testCode := `
import base

struct SimpleReader:
    def Read(self, n: Int) -> Bytes | Nil:
        Bytes("data")

r = SimpleReader()
d1 = {"reader": r}
isDictReader = d1 is {String: io::Reader}

k = base::Key(id: 1)
d2 = {k: "val"}
isDictKey = d2 is {base::Key: String}

struct ChildWithInit:
    base::Base
    name: String
    def init(self, name: String):
        self.name = name

c = ChildWithInit(name: "child")
childId = c.id
childMethod = c.GetId()
`
	ev := NewEvaluator()
	ev.SetFileModuleLoader(NewFileModuleLoader(tempDir))
	prog := parser.NewParser(lexer.NewLexer(testCode)).ParseProgram()
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("eval error: %v", err)
	}

	v1, ok := ev.globalEnv.Get("isDictReader")
	if !ok || Force(v1) != BoolValue(true) {
		t.Fatalf("expected isDictReader to be true, got %v", v1)
	}
	v2, ok := ev.globalEnv.Get("isDictKey")
	if !ok || Force(v2) != BoolValue(true) {
		t.Fatalf("expected isDictKey to be true, got %v", v2)
	}
	v3, ok := ev.globalEnv.Get("childId")
	if !ok || Force(v3) != NewIntValue(100) {
		t.Fatalf("expected childId to be 100, got %v", v3)
	}
	v4, ok := ev.globalEnv.Get("childMethod")
	if !ok || Force(v4) != NewIntValue(100) {
		t.Fatalf("expected childMethod to be 100, got %v", v4)
	}
}

func TestEmbeddedBuiltinModuleStructAndModuleScopeEmbedding(t *testing.T) {
	tempDir := t.TempDir()
	baseCode := `
struct MyReader:
    def Read(self, n: Int):
        return "test data\n".Bytes()

struct Inner:
    val: Int
    def getVal(self):
        return self.val

struct Parent:
    Inner
    name: String
    def getName(self):
        return self.name
`
	if err := os.WriteFile(filepath.Join(tempDir, "base.les"),
		[]byte(baseCode), 0644); err != nil {
		t.Fatalf("failed to create base.les: %v", err)
	}

	code := `
import bufio
import base

struct MyBufReader:
    bufio::Reader
    tag: String

mr = base::MyReader()
br = bufio::Reader(mr)
my = MyBufReader(br, "tag1")
line = my.ReadLine()

p = base::Parent(base::Inner(42), "parent")
pVal = p.getVal()
pName = p.getName()
`
	ev := NewEvaluator()
	ev.SetFileModuleLoader(NewFileModuleLoader(tempDir))
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}
	v1, ok := ev.globalEnv.Get("line")
	if !ok || Force(v1) != StringValue("test data") {
		t.Fatalf("expected line to be 'test data', got %v", v1)
	}
	v2, ok := ev.globalEnv.Get("pVal")
	if !ok || Force(v2) != NewIntValue(42) {
		t.Fatalf("expected pVal to be 42, got %v", v2)
	}
	v3, ok := ev.globalEnv.Get("pName")
	if !ok || Force(v3) != StringValue("parent") {
		t.Fatalf("expected pName to be 'parent', got %v", v3)
	}
}

func TestCopyUpdateWithEmbeddedModuleStructAndGenericField(t *testing.T) {
	tempDir := t.TempDir()
	baseCode := `
module base

struct Base:
    id: Int = 100

struct Box[T]:
    val: T
`
	if err := os.WriteFile(filepath.Join(tempDir, "base.les"),
		[]byte(baseCode), 0644); err != nil {
		t.Fatalf("failed to create base.les: %v", err)
	}

	code := `
import base

struct Child:
    base::Base
    name: String

c1 = Child(name: "first")
c1Id = c1.id
c1Name = c1.name

newBase = base::Base(id: 999)
c2 = Child(c1, Base: newBase, name: "second")
c2Id = c2.id
c2Name = c2.name

struct Container[U]:
    b: base::Box[U]

bx = base::Box(42)
ct = Container(bx)
ctVal = ct.b.val
`
	ev := NewEvaluator()
	ev.SetFileModuleLoader(NewFileModuleLoader(tempDir))
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}

	if v, ok := ev.globalEnv.Get("c1Id"); !ok || Force(v) !=
		NewIntValue(100) {
		t.Fatalf("expected c1Id == 100, got %v", v)
	}
	if v, ok := ev.globalEnv.Get("c1Name"); !ok || Force(v) !=
		StringValue("first") {
		t.Fatalf("expected c1Name == 'first', got %v", v)
	}
	if v, ok := ev.globalEnv.Get("c2Id"); !ok || Force(v) !=
		NewIntValue(999) {
		t.Fatalf("expected c2Id == 999, got %v", v)
	}
	if v, ok := ev.globalEnv.Get("c2Name"); !ok || Force(v) !=
		StringValue("second") {
		t.Fatalf("expected c2Name == 'second', got %v", v)
	}
	if v, ok := ev.globalEnv.Get("ctVal"); !ok || Force(v) !=
		NewIntValue(42) {
		t.Fatalf("expected ctVal == 42, got %v", v)
	}
}

func TestEmbeddedModuleStructDirectFieldAndInitSync(t *testing.T) {
	tempDir := t.TempDir()
	baseCode := `
module base

struct Base:
    id: Int = 100

struct Other:
    tag: String = "other"
`
	if err := os.WriteFile(filepath.Join(tempDir, "base.les"),
		[]byte(baseCode), 0644); err != nil {
		t.Fatalf("failed to create base.les: %v", err)
	}

	code := `
import base

struct ChildNoInit:
    base::Base
    name: String

c1 = ChildNoInit(name: "no_init")
c1BaseId = c1.Base.id
c1Id = c1.id

struct ChildWithInit:
    base::Base
    name: String
    def init(self, Base: base::Base, name: String):
        self.Base = Base
        self.name = name

newB = base::Base(id: 777)
c2 = ChildWithInit(Base: newB, name: "with_init")
c2BaseId = c2.Base.id
c2Id = c2.id
`
	ev := NewEvaluator()
	ev.SetFileModuleLoader(NewFileModuleLoader(tempDir))
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	_, err := ev.EvalProgram(prog)
	if err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}

	if v, ok := ev.globalEnv.Get("c1BaseId"); !ok || Force(v) !=
		NewIntValue(100) {
		t.Fatalf("expected c1BaseId == 100, got %v", v)
	}
	if v, ok := ev.globalEnv.Get("c1Id"); !ok || Force(v) !=
		NewIntValue(100) {
		t.Fatalf("expected c1Id == 100, got %v", v)
	}
	if v, ok := ev.globalEnv.Get("c2BaseId"); !ok || Force(v) !=
		NewIntValue(777) {
		t.Fatalf("expected c2BaseId == 777, got %v", v)
	}
	if v, ok := ev.globalEnv.Get("c2Id"); !ok || Force(v) !=
		NewIntValue(777) {
		t.Fatalf("expected c2Id == 777, got %v", v)
	}
}

func TestEmbeddedModuleStructCrossModuleSameName(t *testing.T) {
	tempDir := t.TempDir()
	mod1Code := `
module mod1

struct Base:
    def greet(self):
        "from mod1"
`
	mod2Code := `
module mod2

struct Base:
    def greet(self):
        "from mod2"
`
	if err := os.WriteFile(filepath.Join(tempDir, "mod1.les"),
		[]byte(mod1Code), 0644); err != nil {
		t.Fatalf("failed to create mod1.les: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tempDir, "mod2.les"),
		[]byte(mod2Code), 0644); err != nil {
		t.Fatalf("failed to create mod2.les: %v", err)
	}

	code := `
import mod1
import mod2

struct Multi:
    mod1::Base
    mod2::Base

m = Multi()
res = m.greet()
print res
`
	ev := NewEvaluator()
	ev.SetFileModuleLoader(NewFileModuleLoader(tempDir))
	p := parser.NewParser(lexer.NewLexer(code))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	_, err := ev.EvalProgram(prog)
	if err == nil {
		t.Fatalf("expected ambiguity error when calling greet() on Multi, got nil")
	}
	if !strings.Contains(err.Error(), "ambiguous selector 'greet'") {
		t.Fatalf("expected ambiguous selector error, got: %v", err)
	}
}

func TestAtSugarForSelf(t *testing.T) {
	// 1. Basic struct with init, methods, and arithmetic using @
	code1 := `
struct Point:
    x: Int
    y: Int

    def init(x: Int, y: Int):
        @x = x
        @y = y

    def Shift(dx: Int, dy: Int) -> Point:
        Point(@x + dx, @y + dy)

    def DistanceSquared() -> Int:
        @x * @x + @y * @y

    def ToString() -> String:
        "(" + @x.Inspect() + ", " + @y.Inspect() + ")"

p = Point(3, 4)
d1 = p.DistanceSquared()
p2 = p.Shift(1, 2)
d2 = p2.DistanceSquared()
s = p.ToString()
`
	ev1 := NewEvaluator()
	prog1 := parser.NewParser(lexer.NewLexer(code1)).ParseProgram()
	if _, err := ev1.EvalProgram(prog1); err != nil {
		t.Fatalf("unexpected eval error in Point test: %v", err)
	}
	if v, _ := ev1.globalEnv.Get("d1"); Force(v).(IntValue) != NewIntValue(25) {
		t.Fatalf("expected d1 == 25 (3*3 + 4*4), got %v", v)
	}
	if v, _ := ev1.globalEnv.Get("d2"); Force(v).(IntValue) != NewIntValue(52) {
		t.Fatalf("expected d2 == 52 (4*4 + 6*6), got %v", v)
	}
	if v, _ := ev1.globalEnv.Get("s"); Force(v).(StringValue) != "(3, 4)" {
		t.Fatalf("expected s == \"(3, 4)\", got %v", v)
	}

	// 2. Chained method calls and self calls using @
	code2 := `
struct Calculator:
    acc: Int

    def init(v: Int):
        @acc = v

    def add(x: Int) -> Int:
        @acc + x

    def Double() -> Int:
        @add(@acc)

    def Get() -> Int:
        @acc

c = Calculator(10)
res = c.Double()
`
	ev2 := NewEvaluator()
	prog2 := parser.NewParser(lexer.NewLexer(code2)).ParseProgram()
	if _, err := ev2.EvalProgram(prog2); err != nil {
		t.Fatalf("unexpected eval error in Calculator test: %v", err)
	}
	if v, _ := ev2.globalEnv.Get("res"); Force(v).(IntValue) != NewIntValue(20) {
		t.Fatalf("expected res == 20, got %v", v)
	}

	// 3. Error when using @ outside a struct method
	code3 := `
print @foo
`
	ev3 := NewEvaluator()
	prog3 := parser.NewParser(lexer.NewLexer(code3)).ParseProgram()
	if _, err := ev3.EvalProgram(prog3); err == nil || !strings.Contains(err.Error(), "self") {
		t.Fatalf("expected undefined identifier 'self' error, got %v", err)
	}

	// 4. Paren-omitted method calls: @log "msg", @report @count, self.log "msg"
	code4 := `
struct Worker:
    count: Int

    def init(c: Int):
        @count = c

    def appendLog(msg: String):
        print msg + ";"

    def run():
        @appendLog "started"
        @report @count
        self.appendLog "finished"

    def report(n: Int):
        print "count=" + n.Inspect() + ";"

w = Worker(42)
w.run()
`
	out4, err4 := runLesCode(code4)
	if err4 != nil {
		t.Fatalf("unexpected eval error in Worker paren-omitted test: %v", err4)
	}
	if out4 != "started;count=42;finished;" {
		t.Fatalf("expected out4 == 'started;count=42;finished;', got %q", out4)
	}

	// 5. Pipeline operator with @: val |> @Double
	code5 := `
struct Transformer:
    scale: Int

    def init(s: Int):
        @scale = s

    def mul(x: Int) -> Int:
        x * @scale

    def process(base: Int) -> Int:
        base |> @mul

t = Transformer(5)
resPipe = t.process(8)
`
	ev5 := NewEvaluator()
	prog5 := parser.NewParser(lexer.NewLexer(code5)).ParseProgram()
	if _, err := ev5.EvalProgram(prog5); err != nil {
		t.Fatalf("unexpected eval error in Transformer pipe test: %v", err)
	}
	if v, _ := ev5.globalEnv.Get("resPipe"); Force(v).(IntValue) != NewIntValue(40) {
		t.Fatalf("expected resPipe == 40, got %v", v)
	}

	// 6. Closure / Lambda capturing @ member
	code6 := `
struct Stepper:
    base: Int

    def init(b: Int):
        @base = b

    def makeAdder() -> (Int) -> Int:
        |step|: @base + step

s = Stepper(100)
adder = s.makeAdder()
resClosure = adder(25)
`
	ev6 := NewEvaluator()
	prog6 := parser.NewParser(lexer.NewLexer(code6)).ParseProgram()
	if _, err := ev6.EvalProgram(prog6); err != nil {
		t.Fatalf("unexpected eval error in Stepper closure test: %v", err)
	}
	if v, _ := ev6.globalEnv.Get("resClosure"); Force(v).(IntValue) != NewIntValue(125) {
		t.Fatalf("expected resClosure == 125, got %v", v)
	}

	// 7. Chained struct access and indexing: @head.next.val, @items[0]
	code7 := `
struct Node:
    val: Int
    next: Node

struct Container:
    head: Node
    items: (Int, Int, Int)

    def init(h: Node, arr: (Int, Int, Int)):
        @head = h
        @items = arr

    def first() -> Int:
        @items[0]

    def second() -> Int:
        @items[1]

    def nextVal() -> Int:
        @head.next.val

n2 = Node(val: 99, next: nil)
n1 = Node(val: 11, next: n2)
c = Container(n1, (10, 20, 30))
fItem = c.first()
sItem = c.second()
nVal = c.nextVal()
`
	ev7 := NewEvaluator()
	prog7 := parser.NewParser(lexer.NewLexer(code7)).ParseProgram()
	if _, err := ev7.EvalProgram(prog7); err != nil {
		t.Fatalf("unexpected eval error in Container index test: %v", err)
	}
	if v, _ := ev7.globalEnv.Get("fItem"); Force(v).(IntValue) != NewIntValue(10) {
		t.Fatalf("expected fItem == 10, got %v", v)
	}
	if v, _ := ev7.globalEnv.Get("sItem"); Force(v).(IntValue) != NewIntValue(20) {
		t.Fatalf("expected sItem == 20, got %v", v)
	}
	if v, _ := ev7.globalEnv.Get("nVal"); Force(v).(IntValue) != NewIntValue(99) {
		t.Fatalf("expected nVal == 99, got %v", v)
	}
}

func TestEvalSelfPseudoTypeAndDefaultTypeParams(t *testing.T) {
	code := `
interface Cloneable:
    Clone(): Self

interface Addable[T = Self]:
    +(other: T): Self

struct Vec2:
    x: Int
    y: Int
    def Clone() -> Self:
        Vec2(@x, @y)
    def +(other: Self) -> Self:
        Vec2(@x + other.x, @y + other.y)

struct ScaledVec2:
    x: Int
    y: Int
    def +(scalar: Int) -> Self:
        ScaledVec2(@x + scalar, @y + scalar)

struct FakeClone:
    x: Int
    def Clone() -> Int:
        @x

v = Vec2(3, 4)
sv = ScaledVec2(3, 4)
fc = FakeClone(5)

r1 = v is Cloneable
r2 = fc is Cloneable
r3 = v is Addable
r4 = v is Addable[Vec2]
r5 = v is Addable[Int]
r6 = sv is Addable
r7 = sv is Addable[Int]

r8 = 42 is Numeric
r9 = 3.14 is Numeric
r10 = 42 is Numeric[Int]
r11 = 3.14 is Numeric[Int]
r12 = 3.14 is Numeric[Float]

def sum[N: Numeric](a: N, b: N) -> N:
    a + b

s1 = sum(10, 20)
s2 = sum(1.25, 2.75)
`
	ev := NewEvaluator()
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}

	expectedBools := map[string]bool{
		"r1":  true,
		"r2":  false,
		"r3":  true,
		"r4":  true,
		"r5":  false,
		"r6":  false,
		"r7":  true,
		"r8":  true,
		"r9":  true,
		"r10": true,
		"r11": false,
		"r12": true,
	}
	for name, exp := range expectedBools {
		val, ok := ev.globalEnv.Get(name)
		if !ok {
			t.Fatalf("missing variable %s", name)
		}
		if b, isBool := Force(val).(BoolValue); !isBool || bool(b) != exp {
			t.Errorf("expected %s == %v, got %v", name, exp, val)
		}
	}

	if v, _ := ev.globalEnv.Get("s1"); Force(v).(IntValue) != NewIntValue(30) {
		t.Errorf("expected s1 == 30, got %v", v)
	}
	if v, _ := ev.globalEnv.Get("s2"); Force(v).(FloatValue) != FloatValue(4.0) {
		t.Errorf("expected s2 == 4.0, got %v", v)
	}
}

func TestSelfPseudoTypeReviewBugFixesEval(t *testing.T) {
	code := `
struct Item:
    id: Int
    def same_type(other: Unknown) -> Bool:
        other is Self
    def match_self(other: Unknown) -> String:
        match other:
            case Self:
                "self_match"
            case _:
                "other"

struct Pair[T, U = Int]:
    first: T
    second: U

i1 = Item(1)
i2 = Item(2)
r_is_same = i1.same_type(i2)
r_is_diff = i1.same_type("not_item")
r_match_same = i1.match_self(i2)
r_match_diff = i1.match_self(42)

p = Pair[String]("hello", 123)
p_is_pair = p is Pair[String, Int]
p_is_partial = p is Pair[String]
`
	ev := NewEvaluator()
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}

	assertBool := func(varName string, expected bool) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if b, ok := Force(v).(BoolValue); !ok || bool(b) != expected {
			t.Errorf("expected %s == %v, got %v", varName, expected, v)
		}
	}
	assertString := func(varName string, expected string) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if s, ok := Force(v).(StringValue); !ok || string(s) != expected {
			t.Errorf("expected %s == %q, got %v", varName, expected, v)
		}
	}

	assertBool("r_is_same", true)
	assertBool("r_is_diff", false)
	assertString("r_match_same", "self_match")
	assertString("r_match_diff", "other")
	assertBool("p_is_pair", true)
	assertBool("p_is_partial", true)

	// Additional Pass 2 tests:
	// A. Runtime interface constraint evaluation without Inferencer
	codeRuntimeIface := `
interface NumericAddable[T: Numeric = Self]:
    +(other: T): Self

r_str_num = "hello" is NumericAddable
r_int_num = 10 is NumericAddable
`
	ev2 := NewEvaluator()
	prog2 := parser.NewParser(lexer.NewLexer(codeRuntimeIface)).ParseProgram()
	if _, err := ev2.EvalProgram(prog2); err != nil {
		t.Fatalf("unexpected eval error in prog2: %v", err)
	}
	vStr, _ := ev2.globalEnv.Get("r_str_num")
	if Force(vStr).(BoolValue) != false {
		t.Errorf("expected 'hello' is NumericAddable == false, got %v", vStr)
	}
	vInt, _ := ev2.globalEnv.Get("r_int_num")
	if Force(vInt).(BoolValue) != true {
		t.Errorf("expected 10 is NumericAddable == true, got %v", vInt)
	}

	// B. Method-level Box[Self] specialization and default closure specialization
	codeMethodSelf := `
struct Container[T]:
    val: T

struct Maker:
    id: Int
    def make_box() -> Container[Maker]:
        Container[Self](self)

def make_pair[A, B = Int](a: A, b: B) -> (A, B):
    (a, b)

pair_fn = make_pair[String]
r_pair = pair_fn("test", 99)

m = Maker(7)
c = m.make_box()
r_box_match = c is Container[Maker]
`
	ev3 := NewEvaluator()
	prog3 := parser.NewParser(lexer.NewLexer(codeMethodSelf)).ParseProgram()
	if _, err := ev3.EvalProgram(prog3); err != nil {
		t.Fatalf("unexpected eval error in prog3: %v", err)
	}
	vBox, _ := ev3.globalEnv.Get("r_box_match")
	if Force(vBox).(BoolValue) != true {
		t.Errorf("expected r_box_match == true, got %v", vBox)
	}

	// 4. Runtime interface check with user-defined type argument in generic struct
	codeUserTypeArgsIface := `
interface Equatable[T = Self]:
    ==(other: T): Bool

struct Item:
    val: Int
    def ==(other: Item) -> Bool:
        self.val == other.val

struct GenWrapper[T]:
    item: T
    def ==(other: Self) -> Bool:
        self.item == other.item

w = GenWrapper(Item(42))
is_eq = w is Equatable
`
	ev4 := NewEvaluator()
	prog4 := parser.NewParser(lexer.NewLexer(codeUserTypeArgsIface)).ParseProgram()
	if _, err := ev4.EvalProgram(prog4); err != nil {
		t.Fatalf("unexpected eval error in prog4: %v", err)
	}
	vEq, _ := ev4.globalEnv.Get("is_eq")
	if Force(vEq).(BoolValue) != true {
		t.Errorf("expected is_eq == true, got %v", vEq)
	}
}

func TestSelfPseudoTypePass6Eval(t *testing.T) {
	// 1. Recursive struct with Self | Nil first field constructed positionally vs copy-update
	code1 := `
struct Chain:
    prev: Self | Nil
    id: Int

c1 = Chain(nil, 1)
c2 = Chain(c1, 2)
c2_has_prev = c2.prev != nil
c2_prev_id = c2.prev.id

struct Node[T]:
    next: Self | Nil
    val: T

n1 = Node(nil, 10)
n2 = Node(n1, 20)
n2_has_next = n2.next != nil
n2_next_val = n2.next.val
n2_val = n2.val

n3 = Node(n2, val: 99)
n3_has_next = n3.next != nil
n3_next_val = n3.next.val
n3_val = n3.val
`
	ev1 := NewEvaluator()
	prog1 := parser.NewParser(lexer.NewLexer(code1)).ParseProgram()
	if _, err := ev1.EvalProgram(prog1); err != nil {
		t.Fatalf("unexpected eval error in prog1: %v", err)
	}
	assertBool := func(ev *Evaluator, varName string, expected bool) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if b, ok := Force(v).(BoolValue); !ok || bool(b) != expected {
			t.Errorf("expected %s == %v, got %v", varName, expected, v)
		}
	}
	assertInt := func(ev *Evaluator, varName string, expected int64) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if n, ok := Force(v).(IntValue); !ok || n != NewIntValue(expected) {
			t.Errorf("expected %s == %d, got %v", varName, expected, v)
		}
	}

	assertBool(ev1, "c2_has_prev", true)
	assertInt(ev1, "c2_prev_id", 1)
	assertBool(ev1, "n2_has_next", true)
	assertInt(ev1, "n2_next_val", 10)
	assertInt(ev1, "n2_val", 20)
	assertBool(ev1, "n3_has_next", true)
	assertInt(ev1, "n3_next_val", 10)
	assertInt(ev1, "n3_val", 99)

	// 2. Generic struct embedding generic struct parameterized by Self
	code2 := `
struct Tag[T]:
    name: String

struct Container[T]:
    Tag[Self]
    item: T

c = Container(Tag("box"), 42)
`
	ev2 := NewEvaluator()
	prog2 := parser.NewParser(lexer.NewLexer(code2)).ParseProgram()
	if _, err := ev2.EvalProgram(prog2); err != nil {
		t.Fatalf("unexpected eval error in prog2: %v", err)
	}
	vC, ok := ev2.globalEnv.Get("c")
	if !ok {
		t.Fatalf("missing variable c")
	}
	siC, ok := Force(vC).(*StructInstance)
	if !ok {
		t.Fatalf("expected StructInstance for c, got %T", Force(vC))
	}
	embTag, ok := siC.Embedded["Tag"]
	if !ok || embTag == nil {
		t.Fatalf("missing embedded Tag in Container instance")
	}
	if len(embTag.TypeArgs) != 1 || embTag.TypeArgs[0] != "Container[Int]" {
		t.Errorf("expected embedded Tag TypeArgs to be [Container[Int]], got %v", embTag.TypeArgs)
	}
}

func TestSelfPseudoTypePass7Eval(t *testing.T) {
	// 1. Nested generic struct positional construction
	code1 := `
struct Box[T]:
    first: T
    second: Int

b1 = Box(10, 20)
b2 = Box(b1, 30)
b2_first_first = b2.first.first
b2_first_second = b2.first.second
b2_second = b2.second
`
	ev1 := NewEvaluator()
	prog1 := parser.NewParser(lexer.NewLexer(code1)).ParseProgram()
	if _, err := ev1.EvalProgram(prog1); err != nil {
		t.Fatalf("unexpected eval error in prog1: %v", err)
	}
	assertInt := func(ev *Evaluator, varName string, expected int64) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if n, ok := Force(v).(IntValue); !ok || n != NewIntValue(expected) {
			t.Errorf("expected %s == %d, got %v", varName, expected, v)
		}
	}
	assertInt(ev1, "b2_first_first", 10)
	assertInt(ev1, "b2_first_second", 20)
	assertInt(ev1, "b2_second", 30)

	// 2. Method parameter default values referencing self
	code2 := `
struct Cell[T]:
    val: T
    def dup(other: Self = self) -> Self:
        other
    def make_same(other: Self = Cell(self.val)) -> Self:
        other

c1 = Cell(42)
c2 = c1.dup()
c3 = c1.make_same()
c2_val = c2.val
c3_val = c3.val
`
	ev2 := NewEvaluator()
	prog2 := parser.NewParser(lexer.NewLexer(code2)).ParseProgram()
	if _, err := ev2.EvalProgram(prog2); err != nil {
		t.Fatalf("unexpected eval error in prog2: %v", err)
	}
	assertInt(ev2, "c2_val", 42)
	assertInt(ev2, "c3_val", 42)

	// 3. Overloaded operator method runtime interface matching with Self
	code3 := `
interface Negatable:
    -(): Self

interface Sub[T = Self]:
    -(other: T): T

struct MyNum:
    val: Int
    def -() -> Self:
        MyNum(-self.val)
    def -(other: Self) -> Self:
        MyNum(self.val - other.val)

n = MyNum(100)
is_neg = n is Negatable
is_sub = n is Sub
is_sub_mynum = n is Sub[MyNum]
is_sub_str = n is Sub[String]
`
	ev3 := NewEvaluator()
	prog3 := parser.NewParser(lexer.NewLexer(code3)).ParseProgram()
	if _, err := ev3.EvalProgram(prog3); err != nil {
		t.Fatalf("unexpected eval error in prog3: %v", err)
	}
	assertBool := func(ev *Evaluator, varName string, expected bool) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if b, ok := Force(v).(BoolValue); !ok || bool(b) != expected {
			t.Errorf("expected %s == %v, got %v", varName, expected, v)
		}
	}
	assertBool(ev3, "is_neg", true)
	assertBool(ev3, "is_sub", true)
	assertBool(ev3, "is_sub_mynum", true)
	assertBool(ev3, "is_sub_str", false)
}

func TestSelfPseudoTypePass8Eval(t *testing.T) {
	assertBool := func(ev *Evaluator, varName string, expected bool) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if b, ok := Force(v).(BoolValue); !ok || bool(b) != expected {
			t.Errorf("expected %s == %v, got %v", varName, expected, v)
		}
	}
	assertInt := func(ev *Evaluator, varName string, expected int64) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if iv, ok := Force(v).(IntValue); !ok || iv != NewIntValue(expected) {
			t.Errorf("expected %s == %d, got %v", varName, expected, v)
		}
	}
	assertString := func(ev *Evaluator, varName string, expected string) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if sv, ok := Force(v).(StringValue); !ok || string(sv) != expected {
			t.Errorf("expected %s == %q, got %v", varName, expected, v)
		}
	}

	// 1. Variadic init taking Self/T called positionally with struct instances
	code1 := `
struct Node:
    items: ()
    def init(*nodes: Self):
        self.items = nodes

n1 = Node()
n2 = Node(n1, n1)
len_items = n2.items.Len()
`
	ev1 := NewEvaluator()
	prog1 := parser.NewParser(lexer.NewLexer(code1)).ParseProgram()
	if _, err := ev1.EvalProgram(prog1); err != nil {
		t.Fatalf("unexpected eval error in prog1: %v", err)
	}
	assertInt(ev1, "len_items", 2)

	// 2. Raw Evaluator (sDef.StructType == nil) inferring type params and copy-update
	code2 := `
struct Box[T, U = Self]:
    val: T

struct Point:
    x: Int
    y: Int

b = Box(10)
b_type = b.Type()

p1 = Point(1, 2)
p2 = Point(p1, y: 100)
p2_x = p2.x
p2_y = p2.y
`
	ev2 := NewEvaluator()
	prog2 := parser.NewParser(lexer.NewLexer(code2)).ParseProgram()
	if _, err := ev2.EvalProgram(prog2); err != nil {
		t.Fatalf("unexpected eval error in prog2: %v", err)
	}
	assertString(ev2, "b_type", "Box[Int, Box]")
	assertInt(ev2, "p2_x", 1)
	assertInt(ev2, "p2_y", 100)

	// 3. Copy-update of a struct embedding generic struct
	code3 := `
struct Meta[T = Self]:
    tag: String = "default"

struct Wrapper[T]:
    Meta[Self]
    val: T

w1 = Wrapper(42)
w2 = Wrapper(w1, val: 99)
w2_tag = w2.tag
w2_val = w2.val
`
	ev3 := NewEvaluator()
	prog3 := parser.NewParser(lexer.NewLexer(code3)).ParseProgram()
	if _, err := ev3.EvalProgram(prog3); err != nil {
		t.Fatalf("unexpected eval error in prog3: %v", err)
	}
	assertString(ev3, "w2_tag", "default")
	assertInt(ev3, "w2_val", 99)

	// 4. Generic struct instance matching interface with Self
	code4 := `
interface Tagged[T, U = Self]:
    val(): T
    clone(): U

struct Item[T]:
    v: T
    def val() -> T:
        self.v
    def clone() -> Self:
        Item(self.v)

it = Item("apple")
is_tagged_str = it is Tagged[String]
is_tagged_int = it is Tagged[Int]
`
	ev4 := NewEvaluator()
	prog4 := parser.NewParser(lexer.NewLexer(code4)).ParseProgram()
	if _, err := ev4.EvalProgram(prog4); err != nil {
		t.Fatalf("unexpected eval error in prog4: %v", err)
	}
	assertBool(ev4, "is_tagged_str", true)
	assertBool(ev4, "is_tagged_int", false)
}

func TestSelfPseudoTypePass9Eval(t *testing.T) {
	assertBool := func(ev *Evaluator, varName string, expected bool) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if b, ok := Force(v).(BoolValue); !ok || bool(b) != expected {
			t.Errorf("expected %s == %v, got %v", varName, expected, v)
		}
	}
	assertInt := func(ev *Evaluator, varName string, expected int64) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if iv, ok := Force(v).(IntValue); !ok || iv != NewIntValue(expected) {
			t.Errorf("expected %s == %d, got %v", varName, expected, v)
		}
	}
	assertString := func(ev *Evaluator, varName string, expected string) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if sv, ok := Force(v).(StringValue); !ok || string(sv) != expected {
			t.Errorf("expected %s == %q, got %v", varName, expected, v)
		}
	}

	// 1. Generic method constructing instance of generic struct with self.v
	code1 := `
struct Item[T]:
    v: T
    def clone() -> Self:
        Item(self.v)

def wrap[U](x: U):
    Item(x)

it = Item("apple")
c = it.clone()
c_type = c.Type()
is_item_str = c is Item[String]

w = wrap(42)
w_type = w.Type()
is_item_int = w is Item[Int]
`
	ev1 := NewEvaluator()
	prog1 := parser.NewParser(lexer.NewLexer(code1)).ParseProgram()
	if _, err := ev1.EvalProgram(prog1); err != nil {
		t.Fatalf("unexpected eval error in prog1: %v", err)
	}
	assertString(ev1, "c_type", "Item[String]")
	assertBool(ev1, "is_item_str", true)
	assertString(ev1, "w_type", "Item[Int]")
	assertBool(ev1, "is_item_int", true)

	// 2. Positional copy-update on Point(p1, 100) where first field is Int
	code2 := `
struct Point:
    x: Int
    y: Int

p1 = Point(1, 2)
p2 = Point(p1, 100)
p2_x = p2.x
p2_y = p2.y
`
	ev2 := NewEvaluator()
	prog2 := parser.NewParser(lexer.NewLexer(code2)).ParseProgram()
	if _, err := ev2.EvalProgram(prog2); err != nil {
		t.Fatalf("unexpected eval error in prog2: %v", err)
	}
	assertInt(ev2, "p2_x", 100)
	assertInt(ev2, "p2_y", 2)

	// 3. Raw Evaluator (sDef.StructType == nil) inferring type parameters via ParseTypeAnnotWithParams
	sDef := &StructDefValue{
		Name: "Pair",
		TypeParams: []ast.TypeParam{
			{Name: "T"},
			{Name: "U"},
		},
		FieldOrder: []string{"first", "second"},
		FieldTypes: map[string]string{
			"first":  "T",
			"second": "U",
		},
	}
	inst := &StructInstance{
		Def: sDef,
		Fields: map[string]Value{
			"first":  NewIntValue(123),
			"second": StringValue("hello"),
		},
	}
	inferStructInstanceTypeArgs(inst)
	if len(inst.TypeArgs) != 2 || inst.TypeArgs[0] != "Int" || inst.TypeArgs[1] != "String" {
		t.Errorf("expected TypeArgs [Int, String], got %v", inst.TypeArgs)
	}
}

func TestSelfPseudoTypePass10Eval(t *testing.T) {
	assertBool := func(ev *Evaluator, varName string, expected bool) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if b, ok := Force(v).(BoolValue); !ok || bool(b) != expected {
			t.Errorf("expected %s == %v, got %v", varName, expected, v)
		}
	}
	assertString := func(ev *Evaluator, varName string, expected string) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if sv, ok := Force(v).(StringValue); !ok || string(sv) != expected {
			t.Errorf("expected %s == %q, got %v", varName, expected, v)
		}
	}

	// 1. Box[T, U = Self] specialized with Box[Int] and tested with "is Box[Int]"
	code1 := `
struct Box[T, U = Self]:
    val: T

b1 = Box(10)
b2 = Box[Int](10)

b1_type = b1.Type()
b2_type = b2.Type()

is_b1_box_int = b1 is Box[Int]
is_b2_box_int = b2 is Box[Int]
`
	ev1 := NewEvaluator()
	prog1 := parser.NewParser(lexer.NewLexer(code1)).ParseProgram()
	if _, err := ev1.EvalProgram(prog1); err != nil {
		t.Fatalf("unexpected eval error in prog1: %v", err)
	}
	assertString(ev1, "b1_type", "Box[Int, Box]")
	assertString(ev1, "b2_type", "Box[Int, Box]")
	assertBool(ev1, "is_b1_box_int", true)
	assertBool(ev1, "is_b2_box_int", true)

	// 2. Function-local struct used as type argument inside function
	code2 := `
def test_local_struct():
    struct LocalPoint:
        x: Int

    struct LocalBox[T]:
        item: T
        def clone() -> Self:
            LocalBox(self.item)

    b = LocalBox(LocalPoint(42))
    c = b.clone()
    m_type = b.clone.Type()
    c_type = c.Type()
    is_box_point = c is LocalBox[LocalPoint]
    (m_type, c_type, is_box_point)

res = test_local_struct()
res_m = res[0]
res_c = res[1]
res_is = res[2]
`
	ev2 := NewEvaluator()
	prog2 := parser.NewParser(lexer.NewLexer(code2)).ParseProgram()
	if _, err := ev2.EvalProgram(prog2); err != nil {
		t.Fatalf("unexpected eval error in prog2: %v", err)
	}
	assertString(ev2, "res_m", "() -> LocalBox[LocalPoint]")
	assertString(ev2, "res_c", "LocalBox[LocalPoint]")
	assertBool(ev2, "res_is", true)

	// 3. Lazy member access in argument should not be eagerly forced
	code3 := `
struct Holder:
    x: Int

struct Consumer:
    h: Holder

# unevaluated thunk that would panic if forced
lazy_bad = (1 > 2) ? Holder(1) : nil
# Passing lazy_bad.x should not panic if laziness is preserved
c = Consumer(lazy_bad)
`
	ev3 := NewEvaluator()
	prog3 := parser.NewParser(lexer.NewLexer(code3)).ParseProgram()
	if _, err := ev3.EvalProgram(prog3); err != nil {
		t.Fatalf("unexpected eval error in prog3: %v", err)
	}
}

func TestSelfPseudoTypePass11Eval(t *testing.T) {
	assertBool := func(ev *Evaluator, varName string, expected bool) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if b, ok := Force(v).(BoolValue); !ok || bool(b) != expected {
			t.Errorf("expected %s == %v, got %v", varName, expected, v)
		}
	}
	assertString := func(ev *Evaluator, varName string, expected string) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if sv, ok := Force(v).(StringValue); !ok || string(sv) != expected {
			t.Errorf("expected %s == %q, got %v", varName, expected, v)
		}
	}
	assertInt := func(ev *Evaluator, varName string, expected int64) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if iv, ok := Force(v).(IntValue); !ok || iv != NewIntValue(expected) {
			t.Errorf("expected %s == %d, got %v", varName, expected, v)
		}
	}

	// 1. Runtime dispatch and typecheck on interface embedding with default type arguments
	code1 := `
interface Base[T = String]:
    get(): T

interface Derived:
    Base

struct Foo:
    def get() -> String:
        return "hello"

def test_derived(d: Derived) -> String:
    return d.get()

f = Foo()
res_msg = test_derived(f)
res_is = f is Derived
`
	ev1 := NewEvaluator()
	prog1 := parser.NewParser(lexer.NewLexer(code1)).ParseProgram()
	if _, err := ev1.EvalProgram(prog1); err != nil {
		t.Fatalf("unexpected eval error in prog1: %v", err)
	}
	assertString(ev1, "res_msg", "hello")
	assertBool(ev1, "res_is", true)

	// 2. Runtime dispatch on interface embedding generic interface with T = Self
	code2 := `
interface Addable[T = Self]:
    +(other: T): Self

interface Advanced:
    Addable

struct Number:
    val: Int
    def +(other: Self) -> Self:
        return Number(self.val + other.val)

n1 = Number(10)
n2 = Number(20)
n3 = n1 + n2
res_val = n3.val
res_is_adv = n3 is Advanced
`
	ev2 := NewEvaluator()
	prog2 := parser.NewParser(lexer.NewLexer(code2)).ParseProgram()
	if _, err := ev2.EvalProgram(prog2); err != nil {
		t.Fatalf("unexpected eval error in prog2: %v", err)
	}
	assertInt(ev2, "res_val", 30)
	assertBool(ev2, "res_is_adv", true)
}

func TestSelfPseudoTypePass12Eval(t *testing.T) {
	assertBool := func(ev *Evaluator, varName string, expected bool) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if b, ok := Force(v).(BoolValue); !ok || bool(b) != expected {
			t.Errorf("expected %s == %v, got %v", varName, expected, v)
		}
	}
	assertString := func(ev *Evaluator, varName string, expected string) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if sv, ok := Force(v).(StringValue); !ok || string(sv) != expected {
			t.Errorf("expected %s == %q, got %v", varName, expected, v)
		}
	}
	assertInt := func(ev *Evaluator, varName string, expected int64) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if iv, ok := Force(v).(IntValue); !ok || iv != NewIntValue(expected) {
			t.Errorf("expected %s == %d, got %v", varName, expected, v)
		}
	}

	// 1. Generic method closure specialization with Self default (pair[A, B = Self])
	code1 := `
struct Node[T]:
    val: T
    def pair[A, B = Self](a: A, b: B):
        return (a, b)

n = Node(10)
m = n.pair[Int]
m_type = m.Type()
p = m(42, n)
p_a = p[0]
p_b_val = p[1].val
`
	ev1 := NewEvaluator()
	prog1 := parser.NewParser(lexer.NewLexer(code1)).ParseProgram()
	if _, err := ev1.EvalProgram(prog1); err != nil {
		t.Fatalf("unexpected eval error in prog1: %v", err)
	}
	assertString(ev1, "m_type", "(Int, Node[Int]) -> (Int, Node[Int])")
	assertInt(ev1, "p_a", 42)
	assertInt(ev1, "p_b_val", 10)

	// Check that m's FuncType.TypeArgs is properly populated (not nils)
	mV, _ := ev1.globalEnv.Get("m")
	cl, ok := Force(mV).(*Closure)
	if !ok {
		t.Fatalf("expected m to be *Closure, got %T", Force(mV))
	}
	ft, ok := cl.FuncType.(*types.FuncType)
	if !ok || ft == nil {
		t.Fatalf("expected cl.FuncType to be *types.FuncType, got %T", cl.FuncType)
	}
	if len(ft.TypeArgs) != 2 {
		t.Fatalf("expected 2 TypeArgs, got %d", len(ft.TypeArgs))
	}
	if ft.TypeArgs[0] == nil || ft.TypeArgs[1] == nil {
		t.Fatalf("expected non-nil TypeArgs in cl.FuncType, got %v", ft.TypeArgs)
	}
	if ft.TypeArgs[0].String() != "Int" {
		t.Errorf("expected TypeArgs[0] == Int, got %s", ft.TypeArgs[0].String())
	}
	if ft.TypeArgs[1].String() != "Node[Int]" {
		t.Errorf("expected TypeArgs[1] == Node[Int], got %s", ft.TypeArgs[1].String())
	}

	// 2. Interface specialization with Self when instantiated inside method
	code2 := `
interface Transformer[T = Self]:
    transform(x: T): Self

struct Box[T]:
    val: T
    def transform(x: Self) -> Self:
        return x

    def check_transformer():
        return self is Transformer

b = Box(100)
is_tr = b.check_transformer()
`
	ev2 := NewEvaluator()
	prog2 := parser.NewParser(lexer.NewLexer(code2)).ParseProgram()
	if _, err := ev2.EvalProgram(prog2); err != nil {
		t.Fatalf("unexpected eval error in prog2: %v", err)
	}
	assertBool(ev2, "is_tr", true)
}

func TestSelfPseudoTypePass13Eval(t *testing.T) {
	assertBool := func(ev *Evaluator, varName string, expected bool) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if b, ok := Force(v).(BoolValue); !ok || bool(b) != expected {
			t.Errorf("expected %s == %v, got %v", varName, expected, v)
		}
	}
	assertString := func(ev *Evaluator, varName string, expected string) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if sv, ok := Force(v).(StringValue); !ok || string(sv) != expected {
			t.Errorf("expected %s == %q, got %v", varName, expected, v)
		}
	}

	// 1. Copy-update preserves unupdated / phantom type parameters instead of falling back to default
	code1 := `
struct Data[T = Int, U = String]:
    val: T
    name: String

d1 = Data[Float, Bool](3.14, "first")
d2 = Data(d1, name: "second")
d1_type = d1.Type()
d2_type = d2.Type()
`
	ev1 := NewEvaluator()
	prog1 := parser.NewParser(lexer.NewLexer(code1)).ParseProgram()
	if _, err := ev1.EvalProgram(prog1); err != nil {
		t.Fatalf("unexpected eval error in prog1: %v", err)
	}
	assertString(ev1, "d1_type", "Data[Float, Bool]")
	assertString(ev1, "d2_type", "Data[Float, Bool]")

	// 2. Direct Self binding in interface default resolution
	code2 := `
interface Chain[T = Self]:
    step(): T

struct Tracker:
    count: Int
    def step() -> Self:
        return Tracker(self.count + 1)

t = Tracker(0)
is_chain = t is Chain
`
	ev2 := NewEvaluator()
	prog2 := parser.NewParser(lexer.NewLexer(code2)).ParseProgram()
	if _, err := ev2.EvalProgram(prog2); err != nil {
		t.Fatalf("unexpected eval error in prog2: %v", err)
	}
	assertBool(ev2, "is_chain", true)
}

func TestModuleExportedStructTypeMatch(t *testing.T) {
	assertBool := func(ev *Evaluator, varName string, expected bool) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if b, ok := Force(v).(BoolValue); !ok || bool(b) != expected {
			t.Errorf("expected %s == %v, got %v", varName, expected, v)
		}
	}

	tempDir, err := os.MkdirTemp("", "les_eval_mod_type_match_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	boxCode := `
struct Box[T = Self]:
    val: T
`
	boxPath := filepath.Join(tempDir, "boxmod.les")
	if err := os.WriteFile(boxPath, []byte(boxCode), 0644); err != nil {
		t.Fatalf("failed to write boxmod.les: %v", err)
	}

	fml := NewFileModuleLoader(tempDir)
	ev := NewEvaluator()
	ev.SetModuleLoader(fml.Load)

	mainCode := `
import boxmod

b1 = boxmod::Box(10)
m1 = b1 is boxmod::Box
m2 = b1 is boxmod::Box[Int]

b2 = boxmod::Box(val: "hello")
m3 = b2 is boxmod::Box
m4 = b2 is boxmod::Box[String]
m5 = b2 is boxmod::Box[Int]
`
	prog := parser.NewParser(lexer.NewLexer(mainCode)).ParseProgram()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}

	assertBool(ev, "m1", true)
	assertBool(ev, "m2", true)
	assertBool(ev, "m3", true)
	assertBool(ev, "m4", true)
	assertBool(ev, "m5", false)
}

func TestIndexExprBuiltinFuncSpecialization(t *testing.T) {
	code := `
struct Container[T = Self]:
    val: T

spec = Container[Int]
c = spec(42)
is_container = c is Container
is_container_int = c is Container[Int]
`
	prog := parser.NewParser(lexer.NewLexer(code)).ParseProgram()
	ev := NewEvaluator()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}

	assertBool := func(varName string, expected bool) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if b, ok := Force(v).(BoolValue); !ok || bool(b) != expected {
			t.Errorf("expected %s == %v, got %v", varName, expected, v)
		}
	}
	assertBool("is_container", true)
	assertBool("is_container_int", true)
}

func TestTrailingBlockSelfInterfaceMethod(t *testing.T) {
	code := `
interface BlockTransformable:
    def transform(&f: (Self) -> Self): Self

struct Box:
    val: Int
    def transform(&f: (Box) -> Box): Box:
        return f(self)

b = Box(10)
res = b.transform() do |x|:
    Box(x.val * 2)

res_val = res.val
is_bt = b is BlockTransformable
is_res_bt = res is BlockTransformable
`
	p := parser.NewParser(lexer.NewLexer(code))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	ev := NewEvaluator()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("unexpected eval error: %v", err)
	}

	assertInt := func(varName string, expected int64) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if iv, ok := Force(v).(IntValue); !ok || iv != NewIntValue(expected) {
			t.Errorf("expected %s == %d, got %v", varName, expected, v)
		}
	}
	assertBool := func(varName string, expected bool) {
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("missing variable %s", varName)
		}
		if b, ok := Force(v).(BoolValue); !ok || bool(b) != expected {
			t.Errorf("expected %s == %v, got %v", varName, expected, v)
		}
	}

	assertInt("res_val", 20)
	assertBool("is_bt", true)
	assertBool("is_res_bt", true)
}

func TestExplicitIndentSemicolonsEval(t *testing.T) {
	evalCheckInt := func(name, code, varName string, expected int64) {
		t.Helper()
		p := parser.NewParser(lexer.NewLexer(code))
		prog := p.ParseProgram()
		if len(p.Errors()) > 0 {
			t.Fatalf("%s parse errors: %v", name, p.Errors())
		}
		ev := NewEvaluator()
		_, err := ev.EvalProgram(prog)
		if err != nil {
			t.Fatalf("%s eval error: %v", name, err)
		}
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("%s missing variable %s", name, varName)
		}
		if iv, ok := Force(v).(IntValue); !ok || iv != NewIntValue(expected) {
			t.Errorf("%s expected %s == %d, got %v", name, varName, expected, v)
		}
	}

	evalCheckStr := func(name, code, varName, expected string) {
		t.Helper()
		p := parser.NewParser(lexer.NewLexer(code))
		prog := p.ParseProgram()
		if len(p.Errors()) > 0 {
			t.Fatalf("%s parse errors: %v", name, p.Errors())
		}
		ev := NewEvaluator()
		_, err := ev.EvalProgram(prog)
		if err != nil {
			t.Fatalf("%s eval error: %v", name, err)
		}
		v, ok := ev.globalEnv.Get(varName)
		if !ok {
			t.Fatalf("%s missing variable %s", name, varName)
		}
		if sv, ok := Force(v).(StringValue); !ok || string(sv) != expected {
			t.Errorf("%s expected %s == %q, got %v", name, varName, expected, v)
		}
	}

	evalCheckInt(
		"one-liner def abs",
		"def abs(x): +; if x < 0: +; -x -; else: +; x;; res = abs(-42)",
		"res",
		42,
	)

	evalCheckInt(
		"one-liner for loop with if and ;;",
		"sum = 0; i = 1; for i <= 4: +; if i != 4: +; sum = sum + i -; i = i + 1;; res = sum",
		"res",
		6,
	)

	evalCheckInt(
		"one-liner struct Point",
		"struct Point: +; x: Int; y: Int;; p = Point(x: 3, y: 4); res = p.x + p.y",
		"res",
		7,
	)

	evalCheckStr(
		"one-liner match",
		"def label(v): +; match v: +; case Int: +; \"int\" -; case String: +; \"str\" -; case _: +; \"other\";; res = label(\"hi\")",
		"res",
		"str",
	)

	evalCheckStr(
		"multiline without physical whitespace",
		"def classify(n): +;\nif n > 0: +;\n\"pos\"\n-; else: +;\n\"nonpos\"\n;;\nres = classify(5)",
		"res",
		"pos",
	)

	evalCheckInt(
		"one-liner do block",
		"def apply(v, &block): +; block(v);; res = apply(5) do |x|: +; y = x * 2; y + 1;;",
		"res",
		11,
	)

	evalCheckInt(
		"block lambda inside call parens",
		"def apply(v, f): +; f(v);; res = apply(5, |x|: +; y = x * 2; y + 1 -;)",
		"res",
		11,
	)

	evalCheckInt(
		"block lambda as non-last call arg",
		"def apply2(f, v): +; f(v);; res = apply2(|x|: +; y = x * 2; y + 1 -;, 5)",
		"res",
		11,
	)

	evalCheckInt(
		";; inside parens preserves outer physical indent",
		"def outer():\n    f = (|x|: +; x + 1;;)\n    f(10)\nres = outer()",
		"res",
		11,
	)

	evalCheckInt(
		"match wrapped in parens",
		"n = 5; x = (match n: +; case Int: +; 1;;); res = x + 10",
		"res",
		11,
	)

	evalCheckInt(
		"do-block call wrapped in parens",
		"def apply(v, &block): +; block(v);; x = (apply(5) do |v|: +; v + 1;;); res = x * 2",
		"res",
		12,
	)

	evalCheckInt(
		"block lambdas inside brackets and dict braces",
		"arr = [|x|: +; x + 1;;]; d = {\"f\": |x|: +; x * 2;;}; res = arr[0](3) + d[\"f\"](4)",
		"res",
		12,
	)
}









func TestEvalInlineFuncBody(t *testing.T) {
	tests := []struct {
		name string
		code string
		want string
	}{
		{"identity", "def get_val(x): x\nprint get_val(1)", "1"},
		{"outer variable", "j = 0\ndef g(): j\nprint g()", "0"},
		{"call", "def g(x): x + 1\ndef f(x): g(x)\nprint f(1)", "2"},
		{"paren-omitted call", "def f(x): print x\nf(3)", "3"},
		{"tuple", "def f(x): (x, x)\nprint f(1)", "(1, 1)"},
		{"ternary", "def f(x): x > 0 ? x : 0\nprint f(5), f(-5)", "50"},
		{"dict", "def f(x): {\"a\": x}\nprint f(1)", "{\"a\": 1}"},
		{"lambda", "def f(x): |y|: x + y\nprint f(1)(2)", "3"},
		{"string", "def f(x): \"s\"\nprint f(1)", "s"},
		{"negative number", "def f(x): -1\nprint f(1)", "-1"},
		{"semicolon ends the body", "def f(x): x; print 9\nprint f(1)", "91"},
		{"arrow return type", "def f() -> Int: 1\nprint f()", "1"},
		{"colon return type", "def f(): Int: 1\nprint f()", "1"},
		{"generic", "def id[T](v: T) -> T: v\nprint id(3)", "3"},
		{"struct methods", "struct V:\n    n: Int\n    +(o: V): V: V(n + o.n)\n    def get(): n\n    def twice() -> Int: n * 2\nv = V(2) + V(5)\nprint v.get(), v.twice()", "714"},
		{"block bodies", "def f(a: Int, b: Int): Int:\n    a + b\ndef g(a: Int) -> Int:\n    a + 1\ndef h(x):\n    x\nprint f(1, 2), g(1), h(1)", "321"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := runLesCode(tt.code)
			if err != nil {
				t.Fatalf("run failed: %v", err)
			}
			if out != tt.want {
				t.Fatalf("expected %q, got %q", tt.want, out)
			}
		})
	}
}

func TestEvalRhsParenOmittedCalls(t *testing.T) {
	tests := []struct {
		name string
		code string
		want string
	}{
		{
			name: "assignment binds return value and bare ref keeps function",
			code: "def f(x: Int) -> Int:\n    x + 1\ny = f 42\ng = f\nprint y, \" \", g(10)",
			want: "43 11",
		},
		{
			name: "multi-arg and unpack",
			code: "def add(a: Int, b: Int) -> Int:\n    a + b\nsum = add 10, 20\nprint sum",
			want: "30",
		},
		{
			name: "inline else return with paren omitted call",
			code: "def fallback(n: Int) -> Int:\n    n * 10\ndef fail() -> Int | Error:\n    Error(\"boom\")\ndef run() -> Int:\n    x = fail() else return fallback 4\n    x\nprint run()",
			want: "40",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := runLesCode(tt.code)
			if err != nil {
				t.Fatalf("run failed: %v", err)
			}
			if out != tt.want {
				t.Fatalf("expected %q, got %q", tt.want, out)
			}
		})
	}
}
