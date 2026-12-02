package eval

import (
	"strings"
	"testing"
)

func TestIsErrorFollowsStructuralRule(t *testing.T) {
	tests := []struct {
		name string
		code string
		want string
	}{
		{
			name: "Message and Inspect returning String",
			code: "struct E:\n    def Message() -> String:\n        \"m\"\n    def Inspect() -> String:\n        \"i\"\nprint E() is Error\n",
			want: "true",
		},
		{
			name: "Message without Inspect",
			code: "struct E:\n    def Message() -> String:\n        \"m\"\nprint E() is Error\n",
			want: "false",
		},
		{
			name: "Message returning Int",
			code: "struct E:\n    def Message() -> Int:\n        1\n    def Inspect() -> String:\n        \"i\"\nprint E() is Error\n",
			want: "false",
		},
		{
			name: "overridden Message returning Int on embedding struct",
			code: "struct Base:\n    def Message() -> String:\n        \"b\"\n    def Inspect() -> String:\n        \"i\"\nstruct Outer:\n    Base\n    def Message() -> Int:\n        1\nprint Outer(Base: Base()) is Error\n",
			want: "false",
		},
		{
			name: "promoted Message and Inspect",
			code: "struct Base:\n    def Message() -> String:\n        \"b\"\n    def Inspect() -> String:\n        \"i\"\nstruct Outer:\n    Base\nprint Outer(Base: Base()) is Error\n",
			want: "true",
		},
		{
			name: "plain struct",
			code: "struct P:\n    x: Int\nprint P(x: 1) is Error\n",
			want: "false",
		},
		{
			name: "match case Error rejects Message-only struct",
			code: "struct E:\n    def Message() -> String:\n        \"m\"\ndef d(x: E | Int) -> String:\n    match x:\n        case Error:\n            \"error\"\n        case _:\n            \"other\"\nprint d(E())\n",
			want: "other",
		},
		{
			name: "match case Error accepts conforming struct",
			code: "struct E:\n    def Message() -> String:\n        \"m\"\n    def Inspect() -> String:\n        \"i\"\ndef d(x: E | Int) -> String:\n    match x:\n        case Error:\n            \"error\"\n        case _:\n            \"other\"\nprint d(E())\n",
			want: "error",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := runLesCode(tt.code)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := strings.TrimSpace(out); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}
