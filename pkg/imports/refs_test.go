package imports

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/parser"
)

var qualifier = regexp.MustCompile(`([\p{L}_][\p{L}\p{N}_]*)::`)

// reflectRefs finds the same names by visiting every field of the AST, so that
// a construct missing in collector is noticed.
func reflectRefs(stmt ast.Stmt) (names map[string]bool, nested int) {
	names = map[string]bool{}
	var visit func(v reflect.Value)
	visit = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Interface, reflect.Pointer:
			if v.IsNil() {
				return
			}
			switch n := v.Interface().(type) {
			case *ast.ImportStmt:
				nested++
				return
			case *ast.ModuleAccessExpr:
				names[n.Module] = true
				return
			case *ast.StringLit, *ast.RegexLit:
				return
			}
			visit(v.Elem())
		case reflect.Struct:
			for i := range v.NumField() {
				if v.Type().Field(i).IsExported() {
					visit(v.Field(i))
				}
			}
		case reflect.Slice:
			for i := range v.Len() {
				visit(v.Index(i))
			}
		case reflect.String:
			for _, m := range qualifier.FindAllStringSubmatch(v.String(), -1) {
				names[m[1]] = true
			}
		}
	}
	visit(reflect.ValueOf(stmt))
	return names, nested
}

// Every name is used once, each at a different kind of place.
const everyPlace = `
v: a01::T = a02::F(1, k: (a03::V, ...a04::W))
(p, ...q) = a05::V
def f[U: a06::C](p: a07::T = a08::V, *r: a09::T, &b: a10::T) -> (Int, a11::T):
    return a12::V
struct S[U: a13::C = a14::D]:
    a15::E[a16::T]
    x: {String: a17::T} = a18::V
    def init(self, y: a19::T):
        self.x = a20::V
interface I[U = a21::T]:
    a22::J[a23::T]
    def M[W: a24::C](self, p: a25::T, &b: a26::T): a27::T
if a28::V:
    import n1
    for a29::V:
        break a30::V
else:
    print a31::V[a32::V], a33::F[a34::T](1), a35::F[(Int, a36::T), a37::T](1)
g = |p: a38::T|: a39::V + a40::V
h = |p|:
    import n2
    a41::V
a42::F(1) do |e: a43::T|:
    a44::V
w = (a45::V, -a46::V, a47::V!, a48::V + 1, {a49::V: a50::V}, a51::V ?? a52::V)
z = a53::V ? a54::V : a55::V
o = a56::V?.m(a57::V)?.[a58::V].n
t = a59::V is a60::T | [a61::T]
e = a62::V else a63::V
m = match a64::V:
    case a65::T as c:
        a66::V
    case /k/:
        import n3
        "a98::V"
    case _:
        1
k = w |> a67::F
`

func compare(t *testing.T, file, src string) (int, int) {
	t.Helper()
	p := parser.NewParser(lexer.NewLexer(src))
	p.SetFilename(file)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("%s: %v", file, p.Errors())
	}
	total, imports := 0, 0
	for _, stmt := range prog.Body {
		used, nested := refs(stmt)
		got := map[string]bool{}
		for _, r := range used {
			got[r.Name] = true
			if r.Pos.Line == 0 {
				t.Errorf("%s: %s has no position", file, r.Name)
			}
		}
		want, wantNested := reflectRefs(stmt)
		if !reflect.DeepEqual(got, want) || len(nested) != wantNested {
			t.Errorf("%s:%d: refs = %v, %d imports; want %v, %d", file, stmt.Pos().Line, got, len(nested), want, wantNested)
		}
		total += len(got)
		imports += len(nested)
	}
	return total, imports
}

func TestRefsCoverEveryConstruct(t *testing.T) {
	if names, nested := compare(t, "every.les", everyPlace); names != 67 || nested != 3 {
		t.Errorf("found %d names and %d imports, want 67 and 3", names, nested)
	}
	for _, pattern := range []string{"../../examples/*.les", "../../examples/*/*.les", "../../stdlib/*.les"} {
		files, _ := filepath.Glob(pattern)
		for _, f := range files {
			src, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			compare(t, f, string(src))
		}
	}
}

func TestTextIsNotAModuleName(t *testing.T) {
	src := "r = /a::V/\nprint \"b::V\"\nq = r is /c::V/\nmatch q:\n    case /d::V/:\n        1\n    case _:\n        2\n"
	prog := parser.NewParser(lexer.NewLexer(src)).ParseProgram()
	for _, stmt := range prog.Body {
		if used, _ := refs(stmt); len(used) != 0 {
			t.Errorf("line %d: refs = %v, want none", stmt.Pos().Line, used)
		}
	}
}

// The body and the expression of a one-line lambda are one tree: each name in
// it is used once, and an import in it is reported once.
func TestOneLineLambdaIsWalkedOnce(t *testing.T) {
	src := "g = " + strings.Repeat("|a|: ", 12) + "b::V\n"
	if used, _ := refs(program(t, "", src).Body[0]); len(used) != 1 {
		t.Errorf("%d uses, want 1", len(used))
	}
	if errs := CheckPlacement(program(t, "", "f = |a|: |b|:\n    import x\n")); len(errs) != 1 {
		t.Errorf("errors %v, want one", errs)
	}
}
