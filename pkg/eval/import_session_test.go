package eval

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

// Inputs given one by one to one Evaluator. want is the output, with each
// failed input shown as <input N error: ...> and, for a custom loader, the
// paths it was asked for. The file of input N is N.les, or main.les when
// there is only one input.
var sessionCases = []struct {
	name   string
	loader string // "" file loader, "wrap" the same as a function, "path" and "name" custom
	inputs []string
	files  map[string]string // added to importFiles
	links  map[string]string
	want   string
}{
	{name: "a later input rebinds a name used by a function", loader: "path", inputs: []string{"import \"a/x\"\ndef f(): x::V\n", "import \"b/x\"\nprint f()\n"}, want: `<input 2 error: 2.les:1: 'x' already names module "a/x" imported at 1.les:1 (input 1); use 'as' to give "b/x" another name at col 1> <loader calls: ["a/x" "b/x"]>`},
	{name: "the same after blank lines", loader: "path", inputs: []string{"import \"a/x\"\ndef f(): x::V\n", "\n\n\n\n\n\nimport \"b/x\"\nprint f()\n"}, want: `<input 2 error: 2.les:7: 'x' already names module "a/x" imported at 1.les:1 (input 1); use 'as' to give "b/x" another name at col 1> <loader calls: ["a/x" "b/x"]>`},
	{name: "same import again", inputs: []string{"import x\nprint x::V()\n", "import x\nprint x::V()\n"}, want: "[x]ss"},
	{name: "a module first imported later", inputs: []string{"import a\nprint a::V()\n", "import b\nprint b::V()\n"}, want: "[a]1[b]2"},
	{name: "import after a statement of a later input", inputs: []string{"import a\n", "print a::V()\nimport b\nprint b::V()\n"}, want: "[a]1[b]2"},
	{name: "statement, import and use in separate inputs", inputs: []string{"n = 1\n", "import b\n", "print n, b::V()\n"}, want: "[b]12"},
	{name: "use accepted unchecked, import later", inputs: []string{"def f(): b::V()\n", "import b\nprint f()\n"}, want: "<input 2 error: 2.les:1: module 'b' is used at 1.les:1 (input 1), before its import at col 1>"},
	{name: "the same split in three", inputs: []string{"def f(): b::V()\n", "import b\n", "print f()\n"}, want: "<input 2 error: 2.les:1: module 'b' is used at 1.les:1 (input 1), before its import at col 1><input 3 error: 3.les:1: module 'b' not found or not imported at col 10>"},
	{name: "the name stays unusable, an alias works", inputs: []string{"def f(): b::V()\n", "import b\n", "import b as c\nprint c::V()\n"}, want: "<input 2 error: 2.les:1: module 'b' is used at 1.les:1 (input 1), before its import at col 1>[b]2"},
	{name: "failed lookup does not take the name", inputs: []string{"print b::V()\n", "import b\nprint b::V()\n"}, want: "<input 1 error: 1.les:1: module 'b' not found or not imported at col 7>[b]2"},
	{name: "a function that failed keeps no unresolved name", inputs: []string{"def f(): b::V()\nprint f()\n", "import b\nprint f()\n"}, want: "<input 1 error: 1.les:1: module 'b' not found or not imported at col 10><input 2 error: 2.les:1: module 'b' is used at 1.les:1 (input 1), before its import at col 1>"},
	{name: "rejected block leaves no name", inputs: []string{"import a\nif true:\n    import b\n", "import b\nprint b::V()\n", "import a\nprint a::V()\n"}, want: "<input 1 error: 1.les:3: import must be at the top level of a file at col 5>[b]2[a]1"},
	{name: "rejected clash leaves no name", inputs: []string{"import \"p/x\" as m\n", "import \"q/x\" as m\nimport \"q/x\" as n\n", "import \"q/x\" as n\nprint m::V(), n::V()\n"}, want: `[p]<input 2 error: 2.les:1: 'm' already names module "p/x" imported at 1.les:1 (input 1); use 'as' to give "q/x" another name at col 1>[q]pq`},
	{name: "rejected input leaves no use", inputs: []string{"print json::Stringify([1])!\nimport q as z\nimport \"a/x\" as z\n", "import \"a/json\"\nprint json::V()\n"}, files: map[string]string{"q.les": "print \"[q]\"\ndef V() -> String: \"q\"\n"}, want: `<input 1 error: 1.les:3: 'z' already names module "q" imported at 1.les:2; use 'as' to give "a/x" another name at col 1>1`},
	{name: "inputs are one file", inputs: []string{"import \"p/x\" as db\nprint db::V()\n", "import \"q/x\" as db\nprint db::V()\n"}, want: `[p]p<input 2 error: 2.les:1: 'db' already names module "p/x" imported at 1.les:1 (input 1); use 'as' to give "q/x" another name at col 1>`},
	{name: "import before a failed statement stays", inputs: []string{"import \"p/x\" as db\nprint 1 / 0\n", "import \"q/x\" as db\nprint db::V()\n"}, want: `[p]<input 1 error: 1.les:2: division by zero at col 9><input 2 error: 2.les:1: 'db' already names module "p/x" imported at 1.les:1 (input 1); use 'as' to give "q/x" another name at col 1>`},
	{name: "same import after a failed statement", inputs: []string{"import \"p/x\" as db\nprint 1 / 0\n", "import \"p/x\" as db\nprint db::V()\n"}, want: "[p]<input 1 error: 1.les:2: division by zero at col 9>p"},
	{name: "built-in used by a failed statement stays", inputs: []string{"print 1 / 0, json::Stringify([1])!\n", "import \"a/json\"\nprint json::V()\n"}, want: `<input 1 error: 1.les:1: division by zero at col 9><input 2 error: 2.les:1: 'json' was already used for the built-in module at 1.les:1 (input 1); use 'as' to give "a/json" another name at col 1>`},
	{name: "failed import leaves no name", inputs: []string{"import \"nox\" as m\n", "import x as m\nprint m::V()\n"}, want: "<input 1 error: 1.les:1: failed to import module 'nox': module file not found: 'nox.les' or 'nox/module.les' at col 1>[x]s"},
	{name: "failed initialization leaves no name", inputs: []string{"import e as m\n", "import x as m\nprint m::V()\n"}, files: map[string]string{"e.les": "print 1 / 0\n"}, want: "<input 1 error: e.les:1: division by zero at col 9>[x]s"},
	{name: "built-in used by a function of an earlier input", inputs: []string{"def f(): json::Stringify([1])!\n", "import \"a/json\"\nprint f()\n"}, files: map[string]string{"a/json.les": "def Stringify(v): \"mine\"\n"}, want: `<input 2 error: 2.les:1: 'json' was already used for the built-in module at 1.les:1 (input 1); use 'as' to give "a/json" another name at col 1>`},
	{name: "built-in used by an earlier input", inputs: []string{"print math::Abs(-1)\n", "import \"a/json\" as math\n", "print math::Abs(-2)\n"}, want: `1<input 2 error: 2.les:1: 'math' was already used for the built-in module at 1.les:1 (input 1); use 'as' to give "a/json" another name at col 1>2`},
	// custom loaders
	{name: "one load for a repeated path", loader: "path", inputs: []string{"import x\nimport x as y\nprint x::V, y::V\n"}, want: `xx <loader calls: ["x"]>`},
	{name: "two spellings are two modules", loader: "path", inputs: []string{"import x\nimport \"./x\"\nprint x::V\n"}, want: `<input 1 error: main.les:2: 'x' already names module "x" imported at main.les:1; use 'as' to give "./x" another name at col 1> <loader calls: ["x" "./x"]>`},
	{name: "two spellings under two names", loader: "path", inputs: []string{"import x\nimport \"./x\" as y\nprint x::V, y::V\n"}, want: `x./x <loader calls: ["x" "./x"]>`},
	{name: "paths with the same last element", loader: "path", inputs: []string{"import \"p/foo\" as m\nimport foo\nprint m::V, \" \", foo::V\n"}, want: `p/foo foo <loader calls: ["p/foo" "foo"]>`},
	{name: "declared name known after loading", loader: "name", inputs: []string{"import \"p/jso\"\nprint 1\n"}, want: `1 <loader calls: ["p/jso"]>`},
	{name: "name used before a late declared name", loader: "name", inputs: []string{"import \"p/foo\"\nprint foo2::V\nimport foo2\n"}, want: `p/foo<input 1 error: main.les:3: 'foo2' already names module "p/foo" imported at main.les:1; use 'as' to give "foo2" another name at col 1> <loader calls: ["p/foo" "foo2"]>`},
	{name: "late declared name is taken", loader: "name", inputs: []string{"import \"p/foo\"\n", "import foo2\n", "print foo2::V\n"}, want: `<input 2 error: 2.les:1: 'foo2' already names module "p/foo" imported at 1.les:1 (input 1); use 'as' to give "foo2" another name at col 1>p/foo <loader calls: ["p/foo"]>`},
	{name: "late conflict keeps the earlier binding", loader: "name", inputs: []string{"import foo2\nprint foo2::V\n", "import \"p/foo\"\n", "print foo2::V, \"\\n\"\nimport \"p/foo\" as g\nprint g::V\n"}, want: "foo2<input 2 error: 2.les:1: 'foo2' already names module \"foo2\" imported at 1.les:1 (input 1); \"p/foo\" declares module foo2, use 'as' to give it another name at col 1>foo2\np/foo <loader calls: [\"foo2\" \"p/foo\"]>"},
	{name: "no load to check", loader: "path", inputs: []string{"import a\nimport \"b\" as a\n"}, want: `<input 1 error: main.les:2: 'a' already names module "a" imported at main.les:1; use 'as' to give "b" another name at col 1> <loader calls: []>`},
	{name: "no load to reject a nested import", loader: "path", inputs: []string{"print \"in \"\nif false:\n    import a\n"}, want: "<input 1 error: main.les:3: import must be at the top level of a file at col 5> <loader calls: []>"},
	{name: "file loader passed as a function", loader: "wrap", inputs: []string{"import x\nimport \"lk/x\"\nprint x::V()\n"}, links: map[string]string{"lk/x.les": "../x.les"}, want: "[x]s"},
}

// pathLoader is a custom loader: every path is a module whose V is the path.
// With numbered, the module of "p/<n>" is called <n>2.
func pathLoader(numbered bool, calls *[]string) func(string) (*ModuleValue, error) {
	return func(p string) (*ModuleValue, error) {
		*calls = append(*calls, p)
		name := path.Base(p)
		if numbered && path.Dir(p) == "p" {
			name += "2"
		}
		return &ModuleValue{Name: name, Exports: map[string]Value{"V": StringValue(p)}}, nil
	}
}

// runInputs gives the inputs to ev and returns the diagnostics. Failed inputs
// are also written to out.
func runInputs(t *testing.T, ev *Evaluator, out *bytes.Buffer, inputs []string, filename func(int) string) (errs []string) {
	t.Helper()
	for i, src := range inputs {
		p := parser.NewParser(lexer.NewLexer(src))
		p.SetFilename(filename(i))
		prog := p.ParseProgram()
		if len(p.Errors()) > 0 {
			t.Fatalf("parse %q: %v", src, p.Errors())
		}
		if _, err := ev.EvalProgram(prog); err != nil {
			fmt.Fprintf(out, "<input %d error: %v>", i+1, err)
			errs = append(errs, err.Error())
		}
	}
	return errs
}

func TestImportSessions(t *testing.T) {
	for _, tc := range sessionCases {
		t.Run(tc.name, func(t *testing.T) {
			files := maps.Clone(importFiles)
			maps.Copy(files, tc.files)
			writeFiles(t, files)
			if !makeLinks(t, tc.links) {
				t.Skip("symbolic links are not available")
			}
			var out bytes.Buffer
			var calls []string
			ev := NewEvaluator()
			ev.SetOutput(&out)
			switch tc.loader {
			case "path", "name":
				ev.SetModuleLoader(pathLoader(tc.loader == "name", &calls))
			default:
				fml := NewFileModuleLoader(".")
				ev.SetFileModuleLoader(fml)
				if tc.loader == "wrap" {
					ev.SetModuleLoader(fml.Load)
				}
			}
			runInputs(t, ev, &out, tc.inputs, func(i int) string {
				if len(tc.inputs) == 1 {
					return "main.les"
				}
				return fmt.Sprintf("%d.les", i+1)
			})
			if tc.loader == "path" || tc.loader == "name" {
				fmt.Fprintf(&out, " <loader calls: %q>", calls)
			}
			if out.String() != tc.want {
				t.Fatalf("got  %q\nwant %q", out.String(), tc.want)
			}
		})
	}
}

// A module registered from Go is visible without import, like a built-in one.
func TestImportRulesRegisteredModule(t *testing.T) {
	for _, tc := range []struct{ name, module, want, err string }{
		{"without import", "def G(): host::V\n", "host", ""},
		{"imported", "import host\ndef G(): host::V\n", "host", ""},
		{"alias then import", "import \"a/h\" as host\nimport host as k\ndef G(): k::V\n", "host", ""},
		{"alias beside the module", "import host\nimport \"a/h\" as h\nimport host as host2\ndef G(): host2::V + \"1\"\n", "host1", ""},
		{"import and alias", "import host\nimport \"a/h\" as host\ndef G(): host::V\n", "", "'host' already names module \"host\""},
		{"use then alias", "def G(): host::V\nimport \"a/h\" as host\n", "", "'host' was already used for the built-in module"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeFiles(t, map[string]string{"a/h.les": "def V(): 1\n", "m.les": tc.module})
			var out bytes.Buffer
			ev := NewEvaluator()
			ev.SetOutput(&out)
			ev.builtinsEnv.RegisterModule(&ModuleValue{Name: "host", Exports: map[string]Value{"V": StringValue("host")}})
			ev.SetFileModuleLoader(NewFileModuleLoader("."))
			_, err := ev.EvalProgram(parseMain(t, "import m\nprint m::G()\n"))
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("error %v; want %q", err, tc.err)
				}
			} else if err != nil || out.String() != tc.want {
				t.Fatalf("output %q, error %v; want %q", out.String(), err, tc.want)
			}
		})
	}
}

var (
	ruleDiagnostic = regexp.MustCompile(`top level of a file|already names module|was already used for the built-in|before its import`)
	missingName    = regexp.MustCompile(`not found or not imported|unknown type '.*::|undefined embedded`)
	mainPosition   = regexp.MustCompile(`main\.les:\d+( \(input \d+\))?`)
)

// splits cuts src before its top-level statements: into one input per
// statement, and in two in the middle. Each plan is returned with and without
// blank lines before the later inputs.
func splits(t *testing.T, src string) (plans [][]string) {
	t.Helper()
	lines := strings.SplitAfter(src, "\n")
	var cuts []int
	for _, stmt := range parseMain(t, src).Body {
		if line := stmt.Pos().Line - 1; line > 0 && !slices.Contains(cuts, line) {
			cuts = append(cuts, line)
		}
	}
	if len(cuts) == 0 {
		return nil
	}
	choices := [][]int{cuts}
	if len(cuts) > 1 {
		choices = append(choices, []int{cuts[len(cuts)/2]})
	}
	for _, choice := range choices {
		for _, blank := range []int{0, 6} {
			var inputs []string
			prev := 0
			for _, c := range append(slices.Clone(choice), len(lines)) {
				inputs = append(inputs, strings.Repeat("\n", blank*len(inputs))+strings.Join(lines[prev:c], ""))
				prev = c
			}
			plans = append(plans, inputs)
		}
	}
	return plans
}

// Where a program is cut into inputs, and the blank lines before them, do not
// change what it prints or which rule it breaks, for EvalProgram and for
// InferProgram.
func TestImportRulesSplitIntoInputs(t *testing.T) {
	// record keeps the first diagnostic, without positions in main.les.
	record := func(first *string, err error) {
		if err != nil && *first == "" {
			*first = mainPosition.ReplaceAllString(err.Error(), "@")
		}
	}
	// An input that already fails on the missing name is rejected too.
	sameRejection := func(got, want string) bool {
		return got == want || ruleDiagnostic.MatchString(want) && missingName.MatchString(got)
	}
	for _, tc := range importCases {
		t.Run(tc.name, func(t *testing.T) {
			run := func(inputs []string) (string, string) {
				if !tc.setup(t) {
					t.Skip("symbolic links are not available")
				}
				var out bytes.Buffer
				ev := NewEvaluator()
				ev.SetOutput(&out)
				ev.SetInput(strings.NewReader(tc.stdin))
				ev.SetFileModuleLoader(NewFileModuleLoader("."))
				var first string
				for _, src := range inputs {
					_, err := ev.EvalProgram(parseMain(t, src))
					record(&first, err)
					var exit *ExitError
					if errors.As(err, &exit) {
						break
					}
				}
				return out.String(), first
			}
			infer := func(inputs []string) (first string) {
				if !tc.setup(t) {
					t.Skip("symbolic links are not available")
				}
				inf := types.NewInferencer()
				inf.SetModuleLoader(types.NewFileModuleLoader(".").Load)
				for _, src := range inputs {
					record(&first, inf.InferProgram(parseMain(t, src)))
				}
				return first
			}
			plans := splits(t, tc.src)
			if plans == nil {
				return
			}
			out, diag := run([]string{tc.src})
			checked := infer([]string{tc.src})
			for _, inputs := range plans {
				o, d := run(inputs)
				if !sameRejection(d, diag) || diag == "" && o != out {
					t.Errorf("EvalProgram, inputs %q\n got %q %q\nwant %q %q", inputs, o, d, out, diag)
				}
				if d := infer(inputs); !sameRejection(d, checked) {
					t.Errorf("InferProgram, inputs %q\n got %q\nwant %q", inputs, d, checked)
				}
			}
		})
	}
}

// A module file rewritten after the check is still bound by the rules when it
// is loaded, and the diagnostic names the file.
func TestImportRulesAtRunTime(t *testing.T) {
	const src = "import x\nimport fs\nfs::WriteFile(\"g.les\", \"module x\\n\")!\nimport g\n"
	for _, mode := range runModes {
		t.Run(mode.name, func(t *testing.T) {
			writeFiles(t, map[string]string{"x.les": "V = 1\n", "g.les": "V = 2\n"})
			_, err := runFiles(t, src, "", mode.checked)
			if err == nil || !strings.Contains(err.Error(), "main.les:4: 'x' already names module") {
				t.Fatalf("error %v", err)
			}
		})
	}
}
