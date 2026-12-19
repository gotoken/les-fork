package eval

import (
	"fmt"
	"io"
	"os"
	"unicode/utf8"

	"les/pkg/ast"
	"les/pkg/types"
)

// initFsModule registers the built-in fs module.
func (ev *Evaluator) initFsModule() {
	modType := types.NewBuiltinModuleType("fs")
	fileStructType := modType.Types["File"].(*types.StructType)
	dirEntryStructType := modType.Types["DirEntry"].(*types.StructType)
	fileInfoStructType := modType.Types["FileInfo"].(*types.StructType)
	exports := make(map[string]Value)

	fileDef := &StructDefValue{
		Name:          "File",
		FieldOrder:    []string{},
		FieldDefaults: make(map[string]ast.Expr),
		EmbeddedNames: []string{},
		Methods: map[string]*ast.FuncDef{
			"Read":    {Name: "Read", Params: []ast.FuncParam{{Name: "self"}, {Name: "n", TypeAnnot: "Int"}}, ReturnType: "Bytes | Nil | Error"},
			"Write":   {Name: "Write", Params: []ast.FuncParam{{Name: "self"}, {Name: "b", TypeAnnot: "Bytes"}}, ReturnType: "Int | Error"},
			"Flush":   {Name: "Flush", Params: []ast.FuncParam{{Name: "self"}}, ReturnType: "() | Error"},
			"Close":   {Name: "Close", Params: []ast.FuncParam{{Name: "self"}}, ReturnType: "() | Error"},
			"Name":    {Name: "Name", Params: []ast.FuncParam{{Name: "self"}}, ReturnType: "String"},
			"Inspect": {Name: "Inspect", Params: []ast.FuncParam{{Name: "self"}}, ReturnType: "String"},
			"Type":    {Name: "Type", Params: []ast.FuncParam{{Name: "self"}}, ReturnType: "String"},
		},
		Env:        ev.globalEnv,
		StructType: fileStructType,
	}

	dirEntryDef := &StructDefValue{
		Name:          "DirEntry",
		FieldOrder:    []string{"Name", "IsDir"},
		FieldDefaults: make(map[string]ast.Expr),
		EmbeddedNames: []string{},
		Methods: map[string]*ast.FuncDef{
			"Inspect": {Name: "Inspect", Params: []ast.FuncParam{{Name: "self"}}, ReturnType: "String"},
			"Type":    {Name: "Type", Params: []ast.FuncParam{{Name: "self"}}, ReturnType: "String"},
		},
		Env:        ev.globalEnv,
		StructType: dirEntryStructType,
	}

	fileInfoDef := &StructDefValue{
		Name:          "FileInfo",
		FieldOrder:    []string{"Name", "Size", "IsDir", "ModTime"},
		FieldDefaults: make(map[string]ast.Expr),
		EmbeddedNames: []string{},
		Methods: map[string]*ast.FuncDef{
			"Inspect": {Name: "Inspect", Params: []ast.FuncParam{{Name: "self"}}, ReturnType: "String"},
			"Type":    {Name: "Type", Params: []ast.FuncParam{{Name: "self"}}, ReturnType: "String"},
		},
		Env:        ev.globalEnv,
		StructType: fileInfoStructType,
	}

	newFileInstance := func(f *os.File) *StructInstance {
		closed := false
		inst := &StructInstance{
			Def:      fileDef,
			Fields:   make(map[string]Value),
			Embedded: make(map[string]*StructInstance),
		}
		inst.Fields["Read"] = &BuiltinFunc{
			Name:     "Read",
			FuncType: fileStructType.Methods["Read"],
			Fn: func(args []Value) (Value, error) {
				if len(args) != 1 {
					return nil, fmt.Errorf("Read expects 1 argument, got %d", len(args))
				}
				forced := Force(args[0])
				iv, ok := forced.(IntValue)
				if !ok {
					return nil, fmt.Errorf("Read expects Int, got %s", typeNameOf(forced))
				}
				if closed {
					return ev.newErrorValue(fmt.Sprintf("file %q is closed", f.Name())), nil
				}
				if iv.Cmp(NewIntValue(0)) < 0 {
					return ev.newErrorValue(fmt.Sprintf("Read: negative byte count %s", iv.String())), nil
				}
				numBytes, ok := iv.Int64()
				if !ok {
					return ev.newErrorValue(fmt.Sprintf("Read: byte count too large %s", iv.String())), nil
				}
				if numBytes == 0 {
					return BytesValue(""), nil
				}
				allocSize := numBytes
				if allocSize > 64*1024 {
					allocSize = 64 * 1024
				}
				buf := make([]byte, allocSize)
				n, err := f.Read(buf)
				if n > 0 {
					return BytesValue(string(buf[:n])), nil
				}
				if err == io.EOF {
					return NilValue{}, nil
				}
				if err != nil {
					return ev.newErrorValue(err.Error()), nil
				}
				return BytesValue(""), nil
			},
		}
		inst.Fields["Write"] = &BuiltinFunc{
			Name:     "Write",
			FuncType: fileStructType.Methods["Write"],
			Fn: func(args []Value) (Value, error) {
				if len(args) != 1 {
					return nil, fmt.Errorf("Write expects 1 argument, got %d", len(args))
				}
				data, err := expectBytesArg(args, 0, "Write")
				if err != nil {
					return nil, err
				}
				if closed {
					return ev.newErrorValue(fmt.Sprintf("file %q is closed", f.Name())), nil
				}
				n, err := f.Write(data)
				if err != nil {
					return ev.newErrorValue(err.Error()), nil
				}
				return NewIntValue(int64(n)), nil
			},
		}
		inst.Fields["Flush"] = &BuiltinFunc{
			Name:     "Flush",
			FuncType: fileStructType.Methods["Flush"],
			Fn: func(args []Value) (Value, error) {
				if len(args) != 0 {
					return nil, fmt.Errorf("Flush expects 0 arguments, got %d", len(args))
				}
				if closed {
					return ev.newErrorValue(fmt.Sprintf("file %q is closed", f.Name())), nil
				}
				return &TupleValue{Elements: []Value{}}, nil
			},
		}
		inst.Fields["Close"] = &BuiltinFunc{
			Name:     "Close",
			FuncType: fileStructType.Methods["Close"],
			Fn: func(args []Value) (Value, error) {
				if len(args) != 0 {
					return nil, fmt.Errorf("Close expects 0 arguments, got %d", len(args))
				}
				if closed {
					return ev.newErrorValue(fmt.Sprintf("file %q is already closed", f.Name())), nil
				}
				closed = true
				if err := f.Close(); err != nil {
					return ev.newErrorValue(err.Error()), nil
				}
				return &TupleValue{Elements: []Value{}}, nil
			},
		}
		inst.Fields["Name"] = &BuiltinFunc{
			Name:     "Name",
			FuncType: fileStructType.Methods["Name"],
			Fn: func(args []Value) (Value, error) {
				if len(args) != 0 {
					return nil, fmt.Errorf("Name expects 0 arguments, got %d", len(args))
				}
				return StringValue(f.Name()), nil
			},
		}
		bindOpaqueInstanceMethods(inst, "fs.File", func() string {
			return fmt.Sprintf("fs::File(%q)", f.Name())
		}, fileStructType.Methods["Inspect"])
		return inst
	}

	exports["ReadFile"] = &BuiltinFunc{
		Name:     "ReadFile",
		FuncType: modType.Exports["ReadFile"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("ReadFile expects 1 argument, got %d", len(args))
			}
			p, err := expectStringArg(args, 0, "ReadFile")
			if err != nil {
				return nil, err
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return ev.newErrorValue(err.Error()), nil
			}
			return BytesValue(string(data)), nil
		},
	}

	exports["ReadTextFile"] = &BuiltinFunc{
		Name:     "ReadTextFile",
		FuncType: modType.Exports["ReadTextFile"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("ReadTextFile expects 1 argument, got %d", len(args))
			}
			p, err := expectStringArg(args, 0, "ReadTextFile")
			if err != nil {
				return nil, err
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return ev.newErrorValue(err.Error()), nil
			}
			if !utf8.Valid(data) {
				return ev.newErrorValue(fmt.Sprintf("invalid UTF-8 in file %q", p)), nil
			}
			return StringValue(string(data)), nil
		},
	}

	exports["WriteFile"] = &BuiltinFunc{
		Name:     "WriteFile",
		FuncType: modType.Exports["WriteFile"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("WriteFile expects 2 arguments, got %d", len(args))
			}
			p, err := expectStringArg(args, 0, "WriteFile")
			if err != nil {
				return nil, err
			}
			v := Force(args[1])
			var data []byte
			switch d := v.(type) {
			case BytesValue:
				data = []byte(d)
			case StringValue:
				data = []byte(string(d))
			default:
				return nil, fmt.Errorf("WriteFile argument 2 must be Bytes or String, got %s", typeNameOf(v))
			}
			if err := os.WriteFile(p, data, 0o644); err != nil {
				return ev.newErrorValue(err.Error()), nil
			}
			return &TupleValue{Elements: []Value{}}, nil
		},
	}

	exports["Open"] = &BuiltinFunc{
		Name:     "Open",
		FuncType: modType.Exports["Open"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Open expects 1 argument, got %d", len(args))
			}
			p, err := expectStringArg(args, 0, "Open")
			if err != nil {
				return nil, err
			}
			f, err := os.Open(p)
			if err != nil {
				return ev.newErrorValue(err.Error()), nil
			}
			return newFileInstance(f), nil
		},
	}

	exports["Create"] = &BuiltinFunc{
		Name:     "Create",
		FuncType: modType.Exports["Create"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Create expects 1 argument, got %d", len(args))
			}
			p, err := expectStringArg(args, 0, "Create")
			if err != nil {
				return nil, err
			}
			f, err := os.Create(p)
			if err != nil {
				return ev.newErrorValue(err.Error()), nil
			}
			return newFileInstance(f), nil
		},
	}

	exports["Exists"] = &BuiltinFunc{
		Name:     "Exists",
		FuncType: modType.Exports["Exists"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Exists expects 1 argument, got %d", len(args))
			}
			p, err := expectStringArg(args, 0, "Exists")
			if err != nil {
				return nil, err
			}
			_, err = os.Stat(p)
			return BoolValue(err == nil), nil
		},
	}

	exports["Remove"] = &BuiltinFunc{
		Name:     "Remove",
		FuncType: modType.Exports["Remove"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Remove expects 1 argument, got %d", len(args))
			}
			p, err := expectStringArg(args, 0, "Remove")
			if err != nil {
				return nil, err
			}
			if err := os.Remove(p); err != nil {
				return ev.newErrorValue(err.Error()), nil
			}
			return &TupleValue{Elements: []Value{}}, nil
		},
	}

	exports["RemoveAll"] = &BuiltinFunc{
		Name:     "RemoveAll",
		FuncType: modType.Exports["RemoveAll"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("RemoveAll expects 1 argument, got %d", len(args))
			}
			p, err := expectStringArg(args, 0, "RemoveAll")
			if err != nil {
				return nil, err
			}
			if err := os.RemoveAll(p); err != nil {
				return ev.newErrorValue(err.Error()), nil
			}
			return &TupleValue{Elements: []Value{}}, nil
		},
	}

	exports["MkdirAll"] = &BuiltinFunc{
		Name:     "MkdirAll",
		FuncType: modType.Exports["MkdirAll"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("MkdirAll expects 1 argument, got %d", len(args))
			}
			p, err := expectStringArg(args, 0, "MkdirAll")
			if err != nil {
				return nil, err
			}
			if err := os.MkdirAll(p, 0o755); err != nil {
				return ev.newErrorValue(err.Error()), nil
			}
			return &TupleValue{Elements: []Value{}}, nil
		},
	}

	exports["Stat"] = &BuiltinFunc{
		Name:     "Stat",
		FuncType: modType.Exports["Stat"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Stat expects 1 argument, got %d", len(args))
			}
			p, err := expectStringArg(args, 0, "Stat")
			if err != nil {
				return nil, err
			}
			info, err := os.Stat(p)
			if err != nil {
				return ev.newErrorValue(err.Error()), nil
			}
			inst := &StructInstance{
				Def: fileInfoDef,
				Fields: map[string]Value{
					"Name":    StringValue(info.Name()),
					"Size":    NewIntValue(info.Size()),
					"IsDir":   BoolValue(info.IsDir()),
					"ModTime": NewIntValue(info.ModTime().Unix()),
				},
				Embedded: make(map[string]*StructInstance),
			}
			bindOpaqueInstanceMethods(inst, "fs.FileInfo", func() string {
				return fmt.Sprintf("fs::FileInfo(Name: %q, Size: %d, IsDir: %t, ModTime: %d)", info.Name(), info.Size(), info.IsDir(), info.ModTime().Unix())
			}, fileInfoStructType.Methods["Inspect"])
			return inst, nil
		},
	}

	exports["ReadDir"] = &BuiltinFunc{
		Name:     "ReadDir",
		FuncType: modType.Exports["ReadDir"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("ReadDir expects 1 argument, got %d", len(args))
			}
			p, err := expectStringArg(args, 0, "ReadDir")
			if err != nil {
				return nil, err
			}
			entries, err := os.ReadDir(p)
			if err != nil {
				return ev.newErrorValue(err.Error()), nil
			}
			elems := make([]Value, len(entries))
			for i, entry := range entries {
				entryName := entry.Name()
				entryIsDir := entry.IsDir()
				inst := &StructInstance{
					Def: dirEntryDef,
					Fields: map[string]Value{
						"Name":  StringValue(entryName),
						"IsDir": BoolValue(entryIsDir),
					},
					Embedded: make(map[string]*StructInstance),
				}
				bindOpaqueInstanceMethods(inst, "fs.DirEntry", func() string {
					return fmt.Sprintf("fs::DirEntry(Name: %q, IsDir: %t)", entryName, entryIsDir)
				}, dirEntryStructType.Methods["Inspect"])
				elems[i] = inst
			}
			return &TupleValue{Elements: elems}, nil
		},
	}

	ev.builtinsEnv.RegisterModule(&ModuleValue{
		Name:    "fs",
		Exports: exports,
		Types: map[string]Value{
			"File":     fileDef,
			"DirEntry": dirEntryDef,
			"FileInfo": fileInfoDef,
		},
	})
}
