package eval

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"les/pkg/ast"
	"les/pkg/types"
)

// initStringsModule registers the built-in strings module.
func (ev *Evaluator) initStringsModule() {
	modType := types.NewBuiltinModuleType("strings")
	builderStructType := modType.Types["Builder"].(*types.StructType)
	exports := make(map[string]Value)

	builderDef := &StructDefValue{
		Name:          "Builder",
		FieldOrder:    []string{},
		FieldDefaults: make(map[string]ast.Expr),
		EmbeddedNames: []string{},
		Methods: map[string]*ast.FuncDef{
			"WriteString": {Name: "WriteString", Params: []ast.FuncParam{{Name: "self"}, {Name: "s", TypeAnnot: "String"}}, ReturnType: "()"},
			"WriteByte":   {Name: "WriteByte", Params: []ast.FuncParam{{Name: "self"}, {Name: "b", TypeAnnot: "Int"}}, ReturnType: "() | Error"},
			"WriteRune":   {Name: "WriteRune", Params: []ast.FuncParam{{Name: "self"}, {Name: "cp", TypeAnnot: "Int"}}, ReturnType: "() | Error"},
			"Len":         {Name: "Len", Params: []ast.FuncParam{{Name: "self"}}, ReturnType: "Int"},
			"String":      {Name: "String", Params: []ast.FuncParam{{Name: "self"}}, ReturnType: "String | Error"},
			"Reset":       {Name: "Reset", Params: []ast.FuncParam{{Name: "self"}}, ReturnType: "()"},
			"Inspect":     {Name: "Inspect", Params: []ast.FuncParam{{Name: "self"}}, ReturnType: "String"},
			"Type":        {Name: "Type", Params: []ast.FuncParam{{Name: "self"}}, ReturnType: "String"},
		},
		Env:        ev.globalEnv,
		StructType: builderStructType,
	}

	newBuilderInstance := func() *StructInstance {
		var sb strings.Builder
		inst := &StructInstance{
			Def:      builderDef,
			Fields:   make(map[string]Value),
			Embedded: make(map[string]*StructInstance),
		}
		inst.Fields["WriteString"] = &BuiltinFunc{
			Name:     "WriteString",
			FuncType: builderStructType.Methods["WriteString"],
			Fn: func(args []Value) (Value, error) {
				if len(args) != 1 {
					return nil, fmt.Errorf("WriteString expects 1 argument, got %d", len(args))
				}
				s, err := expectStringArg(args, 0, "WriteString")
				if err != nil {
					return nil, err
				}
				sb.WriteString(s)
				return &TupleValue{Elements: []Value{}}, nil
			},
		}
		inst.Fields["WriteByte"] = &BuiltinFunc{
			Name:     "WriteByte",
			FuncType: builderStructType.Methods["WriteByte"],
			Fn: func(args []Value) (Value, error) {
				if len(args) != 1 {
					return nil, fmt.Errorf("WriteByte expects 1 argument, got %d", len(args))
				}
				v := Force(args[0])
				iv, ok := v.(IntValue)
				if !ok {
					return nil, fmt.Errorf("WriteByte expects Int, got %s", typeNameOf(v))
				}
				n, ok := iv.ToInt()
				if !ok || n < 0 || n > 255 {
					return ev.newErrorValue(fmt.Sprintf("WriteByte value out of byte range (0..255): %s", iv.String())), nil
				}
				sb.WriteByte(byte(n))
				return &TupleValue{Elements: []Value{}}, nil
			},
		}
		inst.Fields["WriteRune"] = &BuiltinFunc{
			Name:     "WriteRune",
			FuncType: builderStructType.Methods["WriteRune"],
			Fn: func(args []Value) (Value, error) {
				if len(args) != 1 {
					return nil, fmt.Errorf("WriteRune expects 1 argument, got %d", len(args))
				}
				v := Force(args[0])
				iv, ok := v.(IntValue)
				if !ok {
					return nil, fmt.Errorf("WriteRune expects Int, got %s", typeNameOf(v))
				}
				n, ok := iv.ToInt()
				if !ok || n < 0 || n > 0x10FFFF || !utf8.ValidRune(rune(n)) {
					return ev.newErrorValue(fmt.Sprintf("WriteRune code point out of valid Unicode scalar range: %s", iv.String())), nil
				}
				sb.WriteRune(rune(n))
				return &TupleValue{Elements: []Value{}}, nil
			},
		}
		inst.Fields["Len"] = &BuiltinFunc{
			Name:     "Len",
			FuncType: builderStructType.Methods["Len"],
			Fn: func(args []Value) (Value, error) {
				if len(args) != 0 {
					return nil, fmt.Errorf("Len expects 0 arguments, got %d", len(args))
				}
				return NewIntValue(int64(sb.Len())), nil
			},
		}
		inst.Fields["String"] = &BuiltinFunc{
			Name:     "String",
			FuncType: builderStructType.Methods["String"],
			Fn: func(args []Value) (Value, error) {
				if len(args) != 0 {
					return nil, fmt.Errorf("String expects 0 arguments, got %d", len(args))
				}
				s := sb.String()
				if !utf8.ValidString(s) {
					return ev.newErrorValue("invalid UTF-8 byte sequence in strings::Builder.String()"), nil
				}
				return StringValue(s), nil
			},
		}
		inst.Fields["Reset"] = &BuiltinFunc{
			Name:     "Reset",
			FuncType: builderStructType.Methods["Reset"],
			Fn: func(args []Value) (Value, error) {
				if len(args) != 0 {
					return nil, fmt.Errorf("Reset expects 0 arguments, got %d", len(args))
				}
				sb.Reset()
				return &TupleValue{Elements: []Value{}}, nil
			},
		}
		bindOpaqueInstanceMethods(inst, "strings.Builder", func() string {
			return fmt.Sprintf("strings::Builder(len=%d)", sb.Len())
		}, builderStructType.Methods["Inspect"])
		return inst
	}

	exports["Builder"] = &BuiltinFunc{
		Name:     "Builder",
		FuncType: modType.Exports["Builder"].(*types.FuncType),
		TypeDef:  builderDef,
		Fn: func(args []Value) (Value, error) {
			if len(args) != 0 {
				return nil, fmt.Errorf("Builder expects 0 arguments, got %d", len(args))
			}
			return newBuilderInstance(), nil
		},
	}

	exports["Join"] = &BuiltinFunc{
		Name:     "Join",
		FuncType: modType.Exports["Join"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) < 1 || len(args) > 2 {
				return nil, fmt.Errorf("Join expects 1 or 2 arguments, got %d", len(args))
			}
			tv, ok := Force(args[0]).(*TupleValue)
			if !ok {
				return nil, fmt.Errorf("Join expects Tuple as first argument, got %s", typeNameOf(Force(args[0])))
			}
			if tv.IsVariadic {
				return nil, fmt.Errorf("cannot call Join on infinite tuple")
			}
			sep := ""
			if len(args) == 2 {
				s, err := expectStringArg(args, 1, "Join")
				if err != nil {
					return nil, err
				}
				sep = s
			}
			var sb strings.Builder
			for i, el := range tv.Elements {
				if i > 0 && sep != "" {
					sb.WriteString(sep)
				}
				forced := Force(el)
				if !checkValueMatchesType(forced, "Show", ev.globalEnv) {
					return nil, fmt.Errorf("Join element %d of type %s does not implement Show", i, typeNameOf(forced))
				}
				sb.WriteString(forced.String())
			}
			return StringValue(sb.String()), nil
		},
	}

	ev.builtinsEnv.RegisterModule(&ModuleValue{
		Name:    "strings",
		Exports: exports,
	})
}
