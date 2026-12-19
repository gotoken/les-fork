package eval

import (
	"fmt"
	"unicode"
	"unicode/utf8"

	"les/pkg/types"
)

// initUnicodeModule registers the built-in unicode module.
func (ev *Evaluator) initUnicodeModule() {
	modType := types.NewBuiltinModuleType("unicode")
	exports := make(map[string]Value)

	extractRune := func(args []Value, fnName string) (rune, IntValue, bool, error) {
		if len(args) != 1 {
			return 0, IntValue{}, false, fmt.Errorf("%s expects 1 argument, got %d", fnName, len(args))
		}
		v := Force(args[0])
		iv, ok := v.(IntValue)
		if !ok {
			return 0, IntValue{}, false, fmt.Errorf("%s expects Int code point, got %s", fnName, typeNameOf(v))
		}
		n, ok := iv.ToInt()
		if !ok || n < 0 || n > 0x10FFFF || !utf8.ValidRune(rune(n)) {
			return 0, iv, false, nil
		}
		return rune(n), iv, true, nil
	}

	predFn := func(name string, fn func(rune) bool) *BuiltinFunc {
		return &BuiltinFunc{
			Name:     name,
			FuncType: modType.Exports[name].(*types.FuncType),
			Fn: func(args []Value) (Value, error) {
				r, _, valid, err := extractRune(args, name)
				if err != nil {
					return nil, err
				}
				if !valid {
					return BoolValue(false), nil
				}
				return BoolValue(fn(r)), nil
			},
		}
	}

	convFn := func(name string, fn func(rune) rune) *BuiltinFunc {
		return &BuiltinFunc{
			Name:     name,
			FuncType: modType.Exports[name].(*types.FuncType),
			Fn: func(args []Value) (Value, error) {
				r, raw, valid, err := extractRune(args, name)
				if err != nil {
					return nil, err
				}
				if !valid {
					return raw, nil
				}
				return NewIntValue(int64(fn(r))), nil
			},
		}
	}

	exports["IsSpace"] = predFn("IsSpace", unicode.IsSpace)
	exports["IsDigit"] = predFn("IsDigit", unicode.IsDigit)
	exports["IsNumber"] = predFn("IsNumber", unicode.IsNumber)
	exports["IsLetter"] = predFn("IsLetter", unicode.IsLetter)
	exports["IsUpper"] = predFn("IsUpper", unicode.IsUpper)
	exports["IsLower"] = predFn("IsLower", unicode.IsLower)
	exports["IsTitle"] = predFn("IsTitle", unicode.IsTitle)
	exports["IsControl"] = predFn("IsControl", unicode.IsControl)
	exports["IsPrint"] = predFn("IsPrint", unicode.IsPrint)
	exports["IsPunct"] = predFn("IsPunct", unicode.IsPunct)
	exports["IsSymbol"] = predFn("IsSymbol", unicode.IsSymbol)
	exports["IsMark"] = predFn("IsMark", unicode.IsMark)
	exports["IsHexDigit"] = predFn("IsHexDigit", func(r rune) bool {
		return (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
	})
	exports["IsASCIIDigit"] = predFn("IsASCIIDigit", func(r rune) bool {
		return r >= '0' && r <= '9'
	})
	exports["IsValidRune"] = &BuiltinFunc{
		Name:     "IsValidRune",
		FuncType: modType.Exports["IsValidRune"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			_, _, valid, err := extractRune(args, "IsValidRune")
			if err != nil {
				return nil, err
			}
			return BoolValue(valid), nil
		},
	}

	exports["ToLower"] = convFn("ToLower", unicode.ToLower)
	exports["ToUpper"] = convFn("ToUpper", unicode.ToUpper)
	exports["ToTitle"] = convFn("ToTitle", unicode.ToTitle)

	ev.builtinsEnv.RegisterModule(&ModuleValue{
		Name:    "unicode",
		Exports: exports,
	})
}
