package types

import "testing"

func TestIssue2MainModuleArgumentAndReturn(t *testing.T) {
	const prefix = `import m1
struct Base:
    Z: Int
def getx(b: m1::Base) -> Int:
    b.X + 1
struct Box[T]:
    val: T
`
	for _, tc := range []struct{ name, body string }{
		{"original", "v = getx(Base(Z: 1))\n"},
		{"return", "def bad() -> m1::Base:\n    Base(Z: 1)\n"},
		{"nested_forward", "x: Box[m1::Base] = Box(val: Base(Z: 1))\n"},
		{"nested_reverse", "x: Box[Base] = Box(val: m1::Base(X: 1))\n"},
	} {
		t.Run(tc.name, func(t *testing.T) { wantIdentityErr(t, identityFiles, prefix+tc.body, "mismatch") })
	}
	wantIdentityOK(t, identityFiles, prefix+"v = getx(m1::Base(X: 1))\nx: Box[m1::Base] = Box(val: m1::Base(X: 1))\n")
}

func TestIssue2AnonymousRootsAreDistinct(t *testing.T) {
	a := wantIdentityOK(t, nil, "struct Base:\n    X: Int\n")
	b := wantIdentityOK(t, nil, "struct Base:\n    X: Int\n")
	at, _ := a.Scope().Lookup("Base")
	bt, _ := b.Scope().Lookup("Base")
	if at.Equals(bt) {
		t.Fatal("different anonymous programs share a declaration")
	}
}
