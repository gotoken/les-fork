package eval

import (
	"bytes"
	"fmt"
	"unicode/utf8"

	"les/pkg/ast"
	"les/pkg/types"
)

// initBytesModule registers the built-in bytes module.
func (ev *Evaluator) initBytesModule() {
	modType := types.NewBuiltinModuleType("bytes")
	bufferStructType := modType.Types["Buffer"].(*types.StructType)
	exports := make(map[string]Value)

	bufferDef := &StructDefValue{
		Name:          "Buffer",
		FieldOrder:    []string{},
		FieldDefaults: make(map[string]ast.Expr),
		EmbeddedNames: []string{},
		Methods: map[string]*ast.FuncDef{
			"Write":       {Name: "Write", Params: []ast.FuncParam{{Name: "self"}, {Name: "b", TypeAnnot: "Bytes"}}, ReturnType: "Int"},
			"WriteByte":   {Name: "WriteByte", Params: []ast.FuncParam{{Name: "self"}, {Name: "b", TypeAnnot: "Int"}}, ReturnType: "() | Error"},
			"WriteString": {Name: "WriteString", Params: []ast.FuncParam{{Name: "self"}, {Name: "s", TypeAnnot: "String"}}, ReturnType: "Int"},
			"Len":         {Name: "Len", Params: []ast.FuncParam{{Name: "self"}}, ReturnType: "Int"},
			"Bytes":       {Name: "Bytes", Params: []ast.FuncParam{{Name: "self"}}, ReturnType: "Bytes"},
			"String":      {Name: "String", Params: []ast.FuncParam{{Name: "self"}}, ReturnType: "String | Error"},
			"Reset":       {Name: "Reset", Params: []ast.FuncParam{{Name: "self"}}, ReturnType: "()"},
			"Inspect":     {Name: "Inspect", Params: []ast.FuncParam{{Name: "self"}}, ReturnType: "String"},
			"Type":        {Name: "Type", Params: []ast.FuncParam{{Name: "self"}}, ReturnType: "String"},
		},
		Env:        ev.globalEnv,
		StructType: bufferStructType,
	}

	newBufferInstance := func(initial []byte) *StructInstance {
		var buf bytes.Buffer
		if len(initial) > 0 {
			buf.Write(initial)
		}
		inst := &StructInstance{
			Def:      bufferDef,
			Fields:   make(map[string]Value),
			Embedded: make(map[string]*StructInstance),
		}
		inst.Fields["Write"] = &BuiltinFunc{
			Name:     "Write",
			FuncType: bufferStructType.Methods["Write"],
			Fn: func(args []Value) (Value, error) {
				if len(args) != 1 {
					return nil, fmt.Errorf("Write expects 1 argument, got %d", len(args))
				}
				b, err := expectBytesArg(args, 0, "Write")
				if err != nil {
					return nil, err
				}
				n, _ := buf.Write(b)
				return NewIntValue(int64(n)), nil
			},
		}
		inst.Fields["WriteByte"] = &BuiltinFunc{
			Name:     "WriteByte",
			FuncType: bufferStructType.Methods["WriteByte"],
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
				_ = buf.WriteByte(byte(n))
				return &TupleValue{Elements: []Value{}}, nil
			},
		}
		inst.Fields["WriteString"] = &BuiltinFunc{
			Name:     "WriteString",
			FuncType: bufferStructType.Methods["WriteString"],
			Fn: func(args []Value) (Value, error) {
				if len(args) != 1 {
					return nil, fmt.Errorf("WriteString expects 1 argument, got %d", len(args))
				}
				s, err := expectStringArg(args, 0, "WriteString")
				if err != nil {
					return nil, err
				}
				n, _ := buf.WriteString(s)
				return NewIntValue(int64(n)), nil
			},
		}
		inst.Fields["Len"] = &BuiltinFunc{
			Name:     "Len",
			FuncType: bufferStructType.Methods["Len"],
			Fn: func(args []Value) (Value, error) {
				if len(args) != 0 {
					return nil, fmt.Errorf("Len expects 0 arguments, got %d", len(args))
				}
				return NewIntValue(int64(buf.Len())), nil
			},
		}
		inst.Fields["Bytes"] = &BuiltinFunc{
			Name:     "Bytes",
			FuncType: bufferStructType.Methods["Bytes"],
			Fn: func(args []Value) (Value, error) {
				if len(args) != 0 {
					return nil, fmt.Errorf("Bytes expects 0 arguments, got %d", len(args))
				}
				return BytesValue(buf.String()), nil
			},
		}
		inst.Fields["String"] = &BuiltinFunc{
			Name:     "String",
			FuncType: bufferStructType.Methods["String"],
			Fn: func(args []Value) (Value, error) {
				if len(args) != 0 {
					return nil, fmt.Errorf("String expects 0 arguments, got %d", len(args))
				}
				b := buf.Bytes()
				if !utf8.Valid(b) {
					return ev.newErrorValue("invalid UTF-8 byte sequence in bytes::Buffer.String()"), nil
				}
				return StringValue(string(b)), nil
			},
		}
		inst.Fields["Reset"] = &BuiltinFunc{
			Name:     "Reset",
			FuncType: bufferStructType.Methods["Reset"],
			Fn: func(args []Value) (Value, error) {
				if len(args) != 0 {
					return nil, fmt.Errorf("Reset expects 0 arguments, got %d", len(args))
				}
				buf.Reset()
				return &TupleValue{Elements: []Value{}}, nil
			},
		}
		bindOpaqueInstanceMethods(inst, "bytes.Buffer", func() string {
			return fmt.Sprintf("bytes::Buffer(len=%d)", buf.Len())
		}, bufferStructType.Methods["Inspect"])
		return inst
	}

	exports["Buffer"] = &BuiltinFunc{
		Name:     "Buffer",
		FuncType: modType.Exports["Buffer"].(*types.FuncType),
		TypeDef:  bufferDef,
		Fn: func(args []Value) (Value, error) {
			if len(args) > 1 {
				return nil, fmt.Errorf("Buffer expects 0 or 1 argument, got %d", len(args))
			}
			var initBytes []byte
			if len(args) == 1 {
				v := Force(args[0])
				switch val := v.(type) {
				case BytesValue:
					initBytes = []byte(val)
				case StringValue:
					initBytes = []byte(string(val))
				default:
					return nil, fmt.Errorf("Buffer expects Bytes or String, got %s", typeNameOf(v))
				}
			}
			return newBufferInstance(initBytes), nil
		},
	}

	ev.builtinsEnv.RegisterModule(&ModuleValue{
		Name:    "bytes",
		Exports: exports,
	})
}
