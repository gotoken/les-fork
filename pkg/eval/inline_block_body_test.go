package eval

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

// TestInlineBlockBody checks that a body written after the colon behaves like
// the same body on the next line, indented. Each case runs in its own process
// so that a program which does not terminate (an inline `for` body that was
// dropped) is killed by a deadline instead of hanging the test run.
func TestInlineBlockBody(t *testing.T) {
	tests := []struct {
		name string
		code string
		want string
	}{
		{"if_false_skips_body", "if false: print \"unexpected\"", ""},
		{"if_true_runs_body_once", "if true: print \"ran\"\nprint \"|after\"", "ran|after"},
		{"if_false_runs_following_statement", "if false: print \"unexpected\"\nprint \"after\"", "after"},
		{"else_inline_skipped_when_true", "x = 0\nif x == 0:\n    print \"then\"\nelse: print \"|inline-else\"\nprint \"|after\"", "then|after"},
		{"else_inline_runs_when_false", "x = 1\nif x == 0:\n    print \"then\"\nelse: print \"inline-else\"\nprint \"|after\"", "inline-else|after"},
		{"both_inline_true", "if true: print \"then\"\nelse: print \"|else\"\nprint \"|after\"", "then|after"},
		{"both_inline_false", "if false: print \"then\"\nelse: print \"else\"\nprint \"|after\"", "else|after"},
		{"for_condition", "i = 0\nfor i < 3: i = i + 1\nprint \"i=\", i", "i=3"},
		{"for_infinite_break", "for: break\nprint \"done\"", "done"},
		{"for_inline_body_with_comment", "i = 0\nfor i < 3: i = i + 1 # step\nprint i", "3"},
		{"match_value", "v = match 1:\n    case Int: \"int\"\nprint v", "int"},
		{"match_second_case", "v = match \"s\":\n    case Int: \"int\"\n    case String: \"str\"\nprint v", "str"},
		{"match_side_effect_then_after", "match 1:\n    case Int: print \"matched\"\nprint \"|after\"", "matched|after"},
		{"match_mixed_inline_and_block", "v = match nil:\n    case Int: \"int\"\n    case String:\n        \"str\"\n    case _: \"other\"\nprint v", "other"},
		{"match_function_tail", "def f(x: Int | String) -> String:\n    match x:\n        case Int: \"int\"\n        case String: \"str\"\nprint f(1), f(\"a\")", "intstr"},
		{"if_inline_inside_function", "def sign(n: Int) -> String:\n    if n < 0: return \"neg\"\n    \"nonneg\"\nprint sign(-1), sign(1)", "negnonneg"},
		{"nested_inline_outer_false", "if false: if true: print \"a\"\nelse: print \"b\"", "b"},
		{"nested_indented_outer_false", "if false:\n    if true: print \"a\"\nelse: print \"b\"", "b"},
		{"nested_inline_outer_true_inner_false", "if true: if false: print \"a\"\nelse: print \"b\"", ""},
		{"nested_indented_outer_true_inner_false", "if true:\n    if false: print \"a\"\nelse: print \"b\"", ""},
		{"nested_through_inline_for_outer_false", "if false: for true: if true: print \"a\"\nelse: print \"b\"", "b"},
		{"nested_through_inline_def_outer_false", "if false: def f(): if true: print \"a\"\nelse: print \"b\"", "b"},
		{"nested_through_indented_def_outer_false", "if false:\n    def f(): if true: print \"a\"\nelse: print \"b\"", "b"},
		{"nested_through_inline_def_outer_true", "if true: def f(): if true: print \"a\"\nelse: print \"b\"", ""},
		{"nested_inner_indented_else", "if true:\n    if false: print \"a\"\n    else: print \"in\"\nelse: print \"b\"", "in"},
		{"error_else_in_inline_if_body", "def g() -> Int | Error:\n    Error(\"e\")\nif true: v = g() else: 7\nprint \"ok\"", "ok"},
		{"error_else_in_inline_case_body", "def g() -> Int | Error:\n    Error(\"e\")\nv = match 1:\n    case Int: g() else: 7\nprint v", "7"},
		{"case_trailing_semicolon", "match 1:\n    case Int: print \"A\";\n    case _: print \"N\"\nprint \"C\"", "AC"},
		// Forms that already worked, as controls.
		{"control_block_if", "if false:\n    print \"unexpected\"\nprint \"after\"", "after"},
		{"control_inline_def", "def f(x): x + 1\nprint f(1)", "2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if runInlineBodySubprocess(t) {
				return
			}
			p := parser.NewParser(lexer.NewLexer(tt.code))
			prog := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatalf("parser errors: %v", p.Errors())
			}
			inf := types.NewInferencer()
			if err := inf.InferProgram(prog); err != nil {
				t.Fatalf("type error: %v", err)
			}
			ev := NewEvaluator()
			ev.SetInferencer(inf)
			var out strings.Builder
			ev.SetOutput(&out)
			if _, err := ev.EvalProgram(prog); err != nil {
				t.Fatalf("evaluation error: %v", err)
			}
			if got := out.String(); got != tt.want {
				t.Fatalf("output = %q, want %q", got, tt.want)
			}
		})
	}
}

func runInlineBodySubprocess(t *testing.T) bool {
	t.Helper()
	const childEnv = "LES_TEST_INLINE_BLOCK_BODY_CHILD"
	if os.Getenv(childEnv) == t.Name() {
		return false
	}
	const deadline = 10 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()
	parts := strings.Split(t.Name(), "/")
	for i, part := range parts {
		parts[i] = "^" + regexp.QuoteMeta(part) + "$"
	}
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run", strings.Join(parts, "/"), "-test.v")
	cmd.Env = append(os.Environ(), childEnv+"="+t.Name())
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("program did not terminate within %s", deadline)
	}
	if err != nil {
		t.Fatalf("subprocess failed: %v\n%s", err, out)
	}
	passPrefix := "--- PASS: " + t.Name() + " ("
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), passPrefix) {
			return true
		}
	}
	t.Fatalf("subprocess did not report PASS for %s:\n%s", t.Name(), out)
	return true
}
