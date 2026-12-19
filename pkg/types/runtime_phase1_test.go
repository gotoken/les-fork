package types

import (
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
)

func inferStrictCheck(t *testing.T, code string) (*Inferencer, error) {
	t.Helper()
	l := lexer.NewLexer(code)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	inf := NewInferencer()
	err := inf.InferProgram(prog)
	return inf, err
}

func TestRuntimePhase1TypeInferenceValid(t *testing.T) {
	code := `
import strings
import bytes
import math

# Dict methods and constructor
d0 = Dict()
d1: {String: Int} = Dict((("a", 1), ("b", 2)))
hasA: Bool = d1.Has("a")
v1: Int | Nil = d1.Get("a")
v2: Int = d1.Get("a", 0)
v3: Int | String = d1.Get("a", "none")
d2: {String: Int} = d1.Set("c", 3)
d3: {String: Int | String} = d1.Set("x", "hi")
d4: {String: Int} = {}.Set("k", 10)
d5: {String: Int} = d1.Delete("a")
d6: {String: Int} = d1.Merge({})
d7: {String: Int | Bool} = d1.Merge({"ok": true})
ks: (String, ...) = d1.Keys()
vs: (Int, ...) = d1.Values()
es: ((String, Int), ...) = d1.Entries()

# String byte cursor, text methods, strict Parse*
s = "hello"
bl: Int = s.ByteLen()
ba: Int = s.ByteAt(0)
bs: String | Error = s.ByteSlice(0, 3)
bi: Int = s.ByteIndex("ll")
ra: (String, Int) | Error = s.RuneAt(0)
sl: String = s.Slice(1, 4)
hp: Bool = s.HasPrefix("he")
hs: Bool = s.HasSuffix("lo")
ct: Bool = s.Contains("ell")
idx: Int = s.Index("l")
lidx: Int = s.LastIndex("l")
tr: String = s.Trim()
tr2: String = s.Trim("ho")
sp: (String, ...) = s.Split(",")
rp: String = s.Replace("l", "L")
rpa: String = s.ReplaceAll("l", "L")
lo: String = s.ToLower()
up: String = s.ToUpper()
rep: String = s.Repeat(2)

def parse_num(raw: String) -> Int | Error:
    n = raw.ParseInt(10) else |err|: return err
    n

def parse_flt(raw: String) -> Float | Error:
    f = raw.ParseFloat() else |err|: return err
    f

# Bytes slice & decode
b = "hi".Bytes()
bsl: Bytes = b.Slice(0, 1)
bhp: Bool = b.HasPrefix("h".Bytes())
bhs: Bool = b.HasSuffix("i".Bytes())
bidx: Int = b.Index("i".Bytes())
u8: String | Error = b.DecodeUTF8()
u16: String | Error = b.DecodeUTF16(true)
u32: String | Error = b.DecodeUTF32(false)

# Tuple helpers & higher-order lambda param inference (no lambda annotations needed)
nums: (Int, Int, Int) = (1, 2, 3)
joined: String = nums.Join(",")
has2: Bool = nums.Contains(2)
pos2: Int = nums.IndexOf(2)
rev_fixed: (String, Int) = (1, "a").Reverse()
mapped: (String, ...) = nums.Map(|x|: x.String())
filtered: (Int, ...) = nums.Filter(|x|: x > 1)
folded: Int = nums.Fold(0, |acc, x|: acc + x)
any_gt: Bool = nums.Any(|x|: x > 2)
all_gt: Bool = nums.All(|x|: x > 0)

# Int, Float, Regex, Match
ch_ok: String | Error = 65.TryChr()
f_fmt: String = (3.14159).Format("f", 2)
re: Regex | Error = TryRegex("[a-z]+")
esc: String = RegexEscape("a.b+c")
m: Match | Nil = /(?P<n>\d+)/.MatchAt("x12", 1)
m_bs: Int = m?.ByteStart("n") ?? -1
m_be: Int = m?.ByteEnd("n") ?? -1
m_sp: (Int, Int) = m?.ByteSpan() ?? (-1, -1)

# strings, bytes, math built-in modules
sb: strings::Builder = strings::Builder()
sb.WriteString("a")
sb_len: Int = sb.Len()
sb_out: String | Error = sb.String()
j_mod: String = strings::Join(("x", 1), ":")
sb_lens: (Int, ...) = (strings::Builder(),).Map(|b|: b.Len())

buf: bytes::Buffer = bytes::Buffer("xy")
buf_n: Int = buf.WriteString("z")
buf_b: Bytes = buf.Bytes()
buf_s: String | Error = buf.String()

pi: Float = math::Pi
nan_v: Float = math::NaN()
inf_v: Float = math::Inf(-1)
is_n: Bool = math::IsNaN(nan_v)
is_i: Bool = math::IsInf(inf_v, -1)
is_f: Bool = math::IsFinite(pi)
ai: Int = math::Abs(-5)
af: Float = math::Abs(-2.5)
mn: Int = math::Min(3, 7)
mx: Float = math::Max(1.5, 2.5)
sq: Float = math::Sqrt(9.0)
pw: Float = math::Pow(2.0, 3.0)

# Generic built-in methods on Union receiver preserve TypeParams
def union_dict_ops(flag: Bool) -> Int | Bool | String:
    du: {String: Int} | {String: Bool} = flag ? {"a": 1} : {"a": true}
    got: Int | Bool | String = du.Get("a", "none")
    merged: {String: Int | Bool} = du.Merge({})
    updated: {String: Int | Bool} = du.Set("b", 2)
    _ = merged
    _ = updated
    got

# Lambda parameter propagation preserves nominal identity across shadowed local structs
def make_outer_tuple():
    struct S:
        x: Int
    (S(1),)

def map_outer_tuple() -> (Int, ...):
    ts = make_outer_tuple()
    struct S:
        y: String
    _ = S("hi")
    ts.Map(|s|: s.x)
`
	inf, err := inferStrictCheck(t, code)
	if err != nil {
		t.Fatalf("unexpected type inference error: %v", err)
	}
	for _, w := range inf.Warnings() {
		t.Errorf("unexpected type warning: %s", w.String())
	}
}

func TestRuntimePhase1TypeErrors(t *testing.T) {
	badCases := []struct {
		name string
		code string
	}{
		{
			name: "dict key type mismatch in Has",
			code: `d: {String: Int} = {"a": 1}; _ = d.Has(123)`,
		},
		{
			name: "tuple Contains type mismatch",
			code: `t: (Int, ...) = (1, 2); _ = t.Contains("x")`,
		},
		{
			name: "math Min non-numeric rejected",
			code: `import math; _ = math::Min(1, "x")`,
		},
		{
			name: "strings Builder WriteString expects String",
			code: `import strings; b = strings::Builder(); b.WriteString(123)`,
		},
		{
			name: "tuple Join rejects non-Show struct elements",
			code: "struct Raw:\n    v: Int\n_ = (Raw(1),).Join(\",\")\n",
		},
		{
			name: "math Min rejects mixed Int and Float",
			code: `import math; _ = math::Min(1, 2.5)`,
		},
		{
			name: "math Max rejects mixed Float and Int",
			code: `import math; _ = math::Max(1.5, 2)`,
		},
		{
			name: "math Abs rejects custom Numeric struct",
			code: `import math
struct Num:
    v: Int
    def ==(self, o: Num) -> Bool: self.v == o.v
    def <(self, o: Num) -> Bool: self.v < o.v
    def Int(self) -> Int: self.v
    def Float(self) -> Float: self.v.Float()
    def Abs(self) -> Num: Num(self.v.Abs())
    def +(self, o: Num) -> Num: Num(self.v + o.v)
    def -(self, o: Num) -> Num: Num(self.v - o.v)
    def *(self, o: Num) -> Num: Num(self.v * o.v)
    def /(self, o: Num) -> Num: Num(self.v / o.v)
_ = math::Abs(Num(-3))
`,
		},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := inferStrictCheck(t, tc.code); err == nil {
				t.Fatalf("expected type error for %s, got nil", tc.name)
			}
		})
	}
}
