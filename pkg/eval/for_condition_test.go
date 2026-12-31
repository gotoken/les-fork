package eval

import (
	"strings"
	"testing"
)

// Every loop here has a break, a return or a counter guard, so that a condition
// that is ignored makes the test fail instead of hang.
func TestEvalForSingleTokenCondition(t *testing.T) {
	runners := []struct {
		name string
		run  func(string) (string, error)
	}{
		{"checked", runLesChecked},
		{"unchecked", runLesCode},
	}
	for _, tc := range []struct {
		name    string
		code    string
		want    string
		wantErr string
	}{
		{
			name: "counter",
			code: `
go = true
i = 0
for go:
    i = i + 1
    go = i < 3
    if i > 10:
        break
print i
`,
			want: "3",
		},
		{
			name: "literal-false",
			code: `
for false:
    print "body"
    break
print "end"
`,
			want: "end",
		},
		{
			name: "literal-true",
			code: `
for true:
    print "body"
    break
`,
			want: "body",
		},
		{
			name: "inline-body-false",
			code: `
def f() -> Int:
    c = false
    for c: return 1
    2
print f()
`,
			want: "2",
		},
		{
			name: "not-bool",
			code: `
n = 0
for n:
    break
`,
			wantErr: "for condition must be Bool, got 0",
		},
		{
			name: "undefined-name",
			code: `
for nope:
    break
`,
			wantErr: "undefined identifier: nope",
		},
	} {
		for _, r := range runners {
			t.Run(tc.name+"/"+r.name, func(t *testing.T) {
				got, err := r.run(tc.code)
				if tc.wantErr != "" {
					if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
						t.Fatalf("error = %v, want one containing %q", err, tc.wantErr)
					}
					return
				}
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if got = strings.TrimSpace(got); got != tc.want {
					t.Errorf("output = %q, want %q", got, tc.want)
				}
			})
		}
	}
}
