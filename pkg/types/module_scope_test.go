package types

import (
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
)

func TestRegisteredModuleIsFoundByPath(t *testing.T) {
	str := &ModuleType{Name: "host", Exports: map[string]Type{"V": TypeString}}
	num := &ModuleType{Name: "x", Exports: map[string]Type{"V": TypeInt}}
	for _, tc := range []struct {
		src string
		ok  bool
	}{
		{"import \"a/x\" as host\nimport host as h\nn: String = h::V\n", true},
		{"import \"a/x\" as host\nn: Int = host::V\n", true},
		{"import \"a/x\" as host\nimport host\nn: Int = host::V\n", false},
		{"def f() -> Int:\n    import \"a/x\" as host\n    host::V\nn: String = host::V\n", true},
		// The own name "host" of this module comes before the registered one,
		// and an import that writes "host" comes before both.
		{"import other\nn: Int = host::V\n", true},
		{"import other\nimport host\nn: String = host::V\n", true},
	} {
		inf := NewInferencer()
		inf.RegisterModule("host", str)
		inf.SetModuleLoader(func(path string) (*ModuleType, error) {
			if path == "other" {
				return &ModuleType{Name: "host", Exports: num.Exports}, nil
			}
			return num, nil
		})
		err := inf.InferProgram(parser.NewParser(lexer.NewLexer(tc.src)).ParseProgram())
		if (err == nil) != tc.ok {
			t.Errorf("%q: %v", tc.src, err)
		}
	}
}
