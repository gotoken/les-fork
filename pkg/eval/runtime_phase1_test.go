package eval

import (
	"bytes"
	"strings"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

func runPhase1Code(t *testing.T, code string) (string, error) {
	t.Helper()
	l := lexer.NewLexer(code)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	inf := types.NewInferencer()
	if err := inf.InferProgram(prog); err != nil {
		t.Fatalf("type error: %v", err)
	}
	var out bytes.Buffer
	ev := NewEvaluator()
	ev.SetInferencer(inf)
	ev.SetOutput(&out)
	if _, err := ev.EvalProgram(prog); err != nil {
		return out.String(), err
	}
	return out.String(), nil
}

func runPhase1CheckedCode(t *testing.T, code string) (string, error) {
	t.Helper()
	l := lexer.NewLexer(code)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	inf := types.NewInferencer()
	inf.EnableTypeEvidence()
	if err := inf.InferProgram(prog); err != nil {
		t.Fatalf("type error: %v", err)
	}
	var out bytes.Buffer
	ev := NewEvaluator()
	ev.SetOutput(&out)
	if _, err := ev.EvalCheckedProgram(prog, inf); err != nil {
		return out.String(), err
	}
	return out.String(), nil
}

func TestDictMethodsAndConstructor(t *testing.T) {
	code := `
d0 = Dict()
d1 = Dict((("b", 2), ("a", 1), ("n", nil)))
print d0.Len(), "|"
print d1.Has("a"), "|", d1.Has("z"), "|"
print d1.Get("a"), "|", d1.Get("z"), "|", d1.Get("z", 99), "|", d1.Get("n", 99), "|"

d2 = d1.Set("c", 3)
print d1.Has("c"), "|", d2.Has("c"), "|", d2["c"], "|"

d3 = d2.Delete("b")
print d2.Has("b"), "|", d3.Has("b"), "|"

d4 = d1.Merge({"b": 20, "d": 4})
print d1["b"], "|", d4["b"], "|", d4["d"], "|"
print d2.Keys(), "|", d2.Values(), "|", d2.Entries()
`
	out, err := runPhase1Code(t, code)
	if err != nil {
		t.Fatalf("runtime error: %v", err)
	}
	want := `0|true|false|1|nil|99|nil|false|true|3|true|false|2|20|4|(a, b, c, n)|(1, 2, 3, nil)|((a, 1), (b, 2), (c, 3), (n, nil))`
	if out != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestStringByteCursorTextAndParse(t *testing.T) {
	code := `
s = "aあb"
print s.Len(), "|", s[0], "|", s[1], "|", s[-1], "|"
print s.ByteLen(), "|", s.ByteAt(0), "|", s.ByteAt(-1), "|"
bs1 = s.ByteSlice(1, 4) else "err"
bs_bad = s.ByteSlice(1, 3) is Error
print bs1, "|", bs_bad, "|", s.ByteIndex("あ"), "|"
(ch, w) = s.RuneAt(1) else ("?", 0)
print ch, ":", w, "|", s.RuneAt(2) is Error, "|", s.RuneAt(5) is Error, "|"

print "hello world".Slice(0, 5), "|", "hello world".Slice(-5), "|"
print "hello".HasPrefix("he"), "|", "hello".HasSuffix("lo"), "|", "hello".Contains("ll"), "|"
print "あいうあ".Index("う"), "|", "あいうあ".Index("あ", 1), "|", "あいうあ".LastIndex("あ"), "|"
print "  hi \t\n".Trim(), "|", "xxhixx".Trim("x"), "|", "pre:val".TrimPrefix("pre:"), "|", "val:sfx".TrimSuffix(":sfx"), "|"
print "a,b,c".Split(","), "|", "a-a-a".Replace("a", "b"), "|", "a-a-a".Replace("a", "b", 2), "|", "a-a-a".ReplaceAll("a", "b"), "|"
print "AbC".ToLower(), "|", "AbC".ToUpper(), "|", "ab".Repeat(3), "|"

print "42".ParseInt() else -1, "|", "-0xff".ParseInt(0) else -1, "|", "0o755".ParseInt(0) else -1, "|", "0b1010".ParseInt(0) else -1, "|"
print "123a".ParseInt() is Error, "|", " 42".ParseInt() is Error, "|", "".ParseInt() is Error, "|"
big = "123456789012345678901234567890".ParseInt() else 0
print big, "|"
print "1.5e-2".ParseFloat() else -1.0, "|", "bad".ParseFloat() is Error
`
	out, err := runPhase1Code(t, code)
	if err != nil {
		t.Fatalf("runtime error: %v", err)
	}
	want := `3|a|あ|b|5|97|98|あ|true|1|あ:3|true|true|hello|world|true|true|true|2|3|3|hi|hi|val|val|(a, b, c)|b-a-a|b-b-a|b-b-b|abc|ABC|ababab|42|-255|493|10|true|true|true|123456789012345678901234567890|0.015|true`
	if out != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestBytesMethodsAndUnicodeDecoding(t *testing.T) {
	code := `
b = "hello".Bytes()
print b.Slice(1, 4).String(), "|", b.HasPrefix("he".Bytes()), "|", b.HasSuffix("lo".Bytes()), "|", b.Index("ll".Bytes()), "|"
print b.DecodeUTF8() else "err", "|"

# UTF-16BE: "A😀" -> 00 41 D8 3D DE 00
u16be = 0x00.Chr() + "A"
_ = u16be
import bytes
buf16be = bytes::Buffer()
buf16be.WriteByte(0x00); buf16be.WriteByte(0x41)
buf16be.WriteByte(0xD8); buf16be.WriteByte(0x3D)
buf16be.WriteByte(0xDE); buf16be.WriteByte(0x00)
print buf16be.Bytes().DecodeUTF16(true) else "err", "|"

# UTF-16LE: "A😀" -> 41 00 3D D8 00 DE
buf16le = bytes::Buffer()
buf16le.WriteByte(0x41); buf16le.WriteByte(0x00)
buf16le.WriteByte(0x3D); buf16le.WriteByte(0xD8)
buf16le.WriteByte(0x00); buf16le.WriteByte(0xDE)
print buf16le.Bytes().DecodeUTF16(false) else "err", "|"

# Invalid UTF-16: odd length and lone surrogate
bad16 = bytes::Buffer()
bad16.WriteByte(0x00); bad16.WriteByte(0x41); bad16.WriteByte(0x00)
print bad16.Bytes().DecodeUTF16(true) is Error, "|"
lone16 = bytes::Buffer()
lone16.WriteByte(0xD8); lone16.WriteByte(0x00)
print lone16.Bytes().DecodeUTF16(true) is Error, "|"

# UTF-32BE: "😀" -> 00 01 F6 00
buf32be = bytes::Buffer()
buf32be.WriteByte(0x00); buf32be.WriteByte(0x01); buf32be.WriteByte(0xF6); buf32be.WriteByte(0x00)
print buf32be.Bytes().DecodeUTF32(true) else "err", "|"

# Invalid UTF-8 & UTF-32 surrogate
bad8 = bytes::Buffer()
bad8.WriteByte(0xFF); bad8.WriteByte(0xFE)
print bad8.Bytes().DecodeUTF8() is Error, "|", bad8.String() is Error, "|"

bad32 = bytes::Buffer()
bad32.WriteByte(0x00); bad32.WriteByte(0x00); bad32.WriteByte(0xD8); bad32.WriteByte(0x00)
print bad32.Bytes().DecodeUTF32(true) is Error
`
	out, err := runPhase1Code(t, code)
	if err != nil {
		t.Fatalf("runtime error: %v", err)
	}
	want := "ell|true|true|2|hello|A😀|A😀|true|true|😀|true|true|true"
	if out != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestTupleRegexIntFloatAndModules(t *testing.T) {
	code := `
import strings
import math

nums = (1, 2, 3, 4)
print nums.Join("-"), "|", nums.Contains(3), "|", nums.Contains(9), "|", nums.IndexOf(3), "|", nums.Reverse(), "|"
print nums.Map(|x|: x * 10), "|", nums.Filter(|x|: x % 2 == 0), "|", nums.Fold(0, |a, x|: a + x), "|"
print nums.Any(|x|: x > 3), "|", nums.All(|x|: x > 0), "|", ().Join(","), "|"

print 65.TryChr() else "err", "|", (0xD800).TryChr() is Error, "|", (3.14159).Format("f", 2), "|"

print TryRegex("[") is Error, "|", RegexEscape("a.b+c?"), "|"
re = /(?P<num>\d+)/
src = "あ123x"
print re.MatchAt(src, 0) == nil, "|"
m = re.MatchAt(src, 3)
match m:
    case Match:
        print m.Text(), "|", m.ByteSpan("num"), "|", m.Span("num"), "|", m.ByteStart(), "|", m.ByteEnd()
    case _:
        print "nomatch"
print "|"

sb = strings::Builder()
sb.WriteString("x")
_ = sb.WriteByte(65)!
_ = sb.WriteRune(12354)!
print (sb.String() else "err"), ":", sb.Len(), ":", sb.WriteByte(256) is Error, ":", sb.WriteRune(0xD800) is Error, ":", sb is strings::Builder, "|"
sb.Reset()
print sb.Len(), "|", strings::Join(("a", 1, true), "/"), "|"

print math::IsNaN(math::NaN()), "|", math::IsInf(math::Inf(1), 1), "|", math::IsInf(math::Inf(-1), -1), "|", math::IsFinite(math::Pi), "|"
print math::Abs(-7), "|", math::Abs(-2.5), "|", math::Min(3, 9), "|", math::Max(1.5, 4.5), "|", math::Sqrt(16.0), "|", math::Pow(2.0, 5.0)
`
	out, err := runPhase1Code(t, code)
	if err != nil {
		t.Fatalf("runtime error: %v", err)
	}
	want := `1-2-3-4|true|false|2|(4, 3, 2, 1)|(10, 20, 30, 40)|(2, 4)|10|true|true||A|true|3.14|true|a\.b\+c\?|true|123|(3, 6)|(1, 4)|3|6|xAあ:5:true:true:true|0|a/1/true|true|true|true|true|7|2.5|3|4.5|4|32`
	if out != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestInfiniteTupleGuardsAndRecursionLimit(t *testing.T) {
	infCode := `
s = (1, ...)
_ = s.Reverse()!
`
	if _, err := runPhase1Code(t, infCode); err == nil || !strings.Contains(err.Error(), "infinite tuple") {
		t.Fatalf("expected infinite tuple error, got: %v", err)
	}

	recCode := `
def dive(n: Int) -> Int:
    dive(n + 1)

_ = dive(0)!
`
	if _, err := runPhase1Code(t, recCode); err == nil || !strings.Contains(err.Error(), "maximum call depth exceeded") {
		t.Fatalf("expected maximum call depth error, got: %v", err)
	}
}

func TestLinearTimeScanAndBuilderSanity(t *testing.T) {
	code := `
import strings

sb = strings::Builder()
i = 0
for i < 10000:
    sb.WriteString("k")
    i = i + 1
big = sb.String() else ""

pos = 0
hits = 0
blen = big.ByteLen()
for pos < blen:
    if big.ByteAt(pos) == 107:
        hits = hits + 1
    pos = pos + 1
print hits
`
	out, err := runPhase1Code(t, code)
	if err != nil {
		t.Fatalf("runtime error: %v", err)
	}
	if out != "10000" {
		t.Fatalf("got %q, want 10000", out)
	}
}

func TestPhase1ReviewFixes(t *testing.T) {
	// 1. ParseFloat rejects Go underscores and hex floats consistently with ParseInt
	// 2. Union dict generic methods preserve TypeParams and evaluate cleanly
	code := `
print "1_000.5".ParseFloat() is Error, "|", "0x1p4".ParseFloat() is Error, "|"
def pick(b: Bool) -> {String: Int} | {String: Bool}:
    b ? {"a": 1} : {"a": true}
du = pick(false)
print du.Get("a", "none"), "|", du.Get("missing", "none")
`
	out, err := runPhase1Code(t, code)
	if err != nil {
		t.Fatalf("runtime error: %v", err)
	}
	want := "true|true|true|none"
	if out != want {
		t.Fatalf("got %q, want %q", out, want)
	}

	// 3. String.Repeat overflow returns a catchable runtime error instead of crashing
	repeatOverflow := `_ = "ab".Repeat(9223372036854775807)!`
	if _, err := runPhase1Code(t, repeatOverflow); err == nil || !strings.Contains(err.Error(), "overflow") {
		t.Fatalf("expected Repeat overflow error, got: %v", err)
	}

	// 4. Float.Format rejects negative precision below -1
	badPrec := `_ = (3.14).Format("f", -2)!`
	if _, err := runPhase1Code(t, badPrec); err == nil || !strings.Contains(err.Error(), "precision out of range") {
		t.Fatalf("expected Format precision error, got: %v", err)
	}

	// 5. Heterogeneous Tuple Contains/IndexOf & Dict structural equality
	heteroCode := `
mix = (1, "hello", {"a": 1})
print mix.Contains("hello"), "|", mix.IndexOf("hello"), "|", mix.Contains("nope"), "|"
print mix.Contains({"a": 1}), "|", ({"a": 1} == {"a": 1}), "|", ({"a": 1} != {"a": "1"}), "|", ({"a": 1} == {"b": 1})
`
	hOut, err := runPhase1Code(t, heteroCode)
	if err != nil {
		t.Fatalf("runtime error in heterogeneous/dict equality test: %v", err)
	}
	if hOut != "true|1|false|true|true|true|false" {
		t.Fatalf("got %q, want %q", hOut, "true|1|false|true|true|true|false")
	}

	// 6. Float.Format rejects unsupported uppercase 'F' verb
	badVerbF := `_ = (3.14).Format("F", 2)!`
	if _, err := runPhase1Code(t, badVerbF); err == nil || !strings.Contains(err.Error(), "unsupported verb") {
		t.Fatalf("expected Format unsupported verb error for 'F', got: %v", err)
	}

	// 7. strings::Builder.String() validates UTF-8, ParseFloat rejects Inf/NaN, Dict NaN self-equality is false
	reviewRound3 := `
import strings
import math

bad_sb = strings::Builder()
_ = bad_sb.WriteByte(0xFF)!
good_sb = strings::Builder()
_ = good_sb.WriteByte(0xE3)!
_ = good_sb.WriteByte(0x81)!
_ = good_sb.WriteByte(0x82)!
print bad_sb.String() is Error, "|", (good_sb.String() else "err"), "|"
print "Inf".ParseFloat() is Error, "|", "-Inf".ParseFloat() is Error, "|", "Infinity".ParseFloat() is Error, "|", "NaN".ParseFloat() is Error, "|"
print "10".ParseInt(3) is Error, "|", "10".ParseInt(100000000000000000000) is Error, "|"
dn = {"a": math::NaN()}
print (dn == dn), "|", (dn != dn)
`
	r3Out, err := runPhase1Code(t, reviewRound3)
	if err != nil {
		t.Fatalf("runtime error in round 3 review test: %v", err)
	}
	if r3Out != "true|あ|true|true|true|true|true|true|false|true" {
		t.Fatalf("got %q, want %q", r3Out, "true|あ|true|true|true|true|true|true|false|true")
	}

	// 8. Dict == non-Dict is symmetric (both raise unsupported binary operation)
	dictEqInt := `
u1: {String: Int} | Int = {"a": 1}
u2: {String: Int} | Int = 1
_ = (u1 == u2)!
`
	if _, err := runPhase1Code(t, dictEqInt); err == nil || !strings.Contains(err.Error(), "unsupported binary operation") {
		t.Fatalf("expected unsupported binary operation for Dict == Int, got: %v", err)
	}
	intEqDict := `
u1: {String: Int} | Int = {"a": 1}
u2: {String: Int} | Int = 1
_ = (u2 == u1)!
`
	if _, err := runPhase1Code(t, intEqDict); err == nil || !strings.Contains(err.Error(), "unsupported binary operation") {
		t.Fatalf("expected unsupported binary operation for Int == Dict, got: %v", err)
	}

	// 9. EvalCheckedProgram (elaborated type evidence path) compatibility
	checkedCode := `
import strings
import bytes

sb = strings::Builder()
sb.WriteString("ok")
buf = bytes::Buffer("hi")
bad_sb = strings::Builder()
_ = bad_sb.WriteByte(0xFF)!

def make_outer():
    struct S:
        x: Int
    (S(42),)

def read_outer() -> (Int, ...):
    ts = make_outer()
    struct S:
        y: String
    _ = S("shadow")
    ts.Map(|s|: s.x)

print (sb is strings::Builder), "|", (buf is bytes::Buffer), "|", (bad_sb.String() is Error), "|"
print (strings::Builder(),).Map(|b|: b.Len()), "|", read_outer()
`
	chkOut, err := runPhase1CheckedCode(t, checkedCode)
	if err != nil {
		t.Fatalf("runtime error in EvalCheckedProgram test: %v", err)
	}
	if chkOut != "true|true|true|(0,)|(42,)" {
		t.Fatalf("got %q, want %q", chkOut, "true|true|true|(0,)|(42,)")
	}
}
