package eval

import (
	"fmt"
	"io"
	"strings"

	"les/pkg/ast"
	"les/pkg/types"
)

// lesIOError wraps a Les Error value returned by custom io.Reader / io.Writer implementations.
type lesIOError struct {
	val Value
}

func (e lesIOError) Error() string {
	return e.val.String()
}

func (ev *Evaluator) unwrapIOError(err error) Value {
	if le, ok := err.(lesIOError); ok && le.val != nil {
		return le.val
	}
	return ev.newErrorValue(err.Error())
}

// initIOModule registers the built-in io module.
func (ev *Evaluator) initIOModule() {
	ioModType := types.NewBuiltinModuleType("io")
	ioExports := make(map[string]Value)

	errUnit := types.NewUnionType(&types.TupleType{Elems: []types.Type{}}, types.BuiltinErrorIface)
	readFuncType := &types.FuncType{
		Arg: &types.TupleType{Elems: []types.Type{types.TypeInt}},
		Ret: types.NewUnionType(types.TypeBytes, types.TypeNil, types.BuiltinErrorIface),
	}
	writeFuncType := &types.FuncType{
		Arg: &types.TupleType{Elems: []types.Type{types.TypeBytes}},
		Ret: types.NewUnionType(types.TypeInt, types.BuiltinErrorIface),
	}
	voidErrFuncType := &types.FuncType{
		Arg: &types.TupleType{Elems: []types.Type{}},
		Ret: errUnit,
	}

	// Reader interface definition: Read(n: Int): Bytes | Nil | Error
	readerIface := &InterfaceDefValue{
		Name:       "Reader",
		ModuleName: "io",
		Methods: map[string]ast.MethodSig{
			"Read": {
				Name:       "Read",
				Params:     []ast.FuncParam{{Name: "n", TypeAnnot: "Int"}},
				ReturnType: "Bytes | Nil | Error",
			},
		},
	}
	ioExports["Reader"] = readerIface

	// Writer interface definition: Write(b: Bytes): Int | Error, Flush(): () | Error
	writerIface := &InterfaceDefValue{
		Name:       "Writer",
		ModuleName: "io",
		Methods: map[string]ast.MethodSig{
			"Write": {
				Name:       "Write",
				Params:     []ast.FuncParam{{Name: "b", TypeAnnot: "Bytes"}},
				ReturnType: "Int | Error",
			},
			"Flush": {
				Name:       "Flush",
				Params:     []ast.FuncParam{},
				ReturnType: "() | Error",
			},
		},
	}
	ioExports["Writer"] = writerIface

	// Closer interface definition: Close(): () | Error
	closerIface := &InterfaceDefValue{
		Name:       "Closer",
		ModuleName: "io",
		Methods: map[string]ast.MethodSig{
			"Close": {
				Name:       "Close",
				Params:     []ast.FuncParam{},
				ReturnType: "() | Error",
			},
		},
	}
	ioExports["Closer"] = closerIface

	// ReadCloser interface definition: Reader, Closer
	readCloserIface := &InterfaceDefValue{
		Name:       "ReadCloser",
		ModuleName: "io",
		Embedded:   []string{"Reader", "Closer"},
		Methods:    make(map[string]ast.MethodSig),
	}
	ioExports["ReadCloser"] = readCloserIface

	// WriteCloser interface definition: Writer, Closer
	writeCloserIface := &InterfaceDefValue{
		Name:       "WriteCloser",
		ModuleName: "io",
		Embedded:   []string{"Writer", "Closer"},
		Methods:    make(map[string]ast.MethodSig),
	}
	ioExports["WriteCloser"] = writeCloserIface

	// Stdin struct definition implementing Reader & Closer
	stdinStructDef := &StructDefValue{
		Name:          "StdinType",
		FieldOrder:    []string{},
		FieldDefaults: make(map[string]ast.Expr),
		EmbeddedNames: []string{},
		Methods: map[string]*ast.FuncDef{
			"Read": {
				Name: "Read",
				Params: []ast.FuncParam{
					{Name: "self"},
					{Name: "n", TypeAnnot: "Int"},
				},
				ReturnType: "Bytes | Nil | Error",
			},
			"Close": {
				Name:       "Close",
				Params:     []ast.FuncParam{{Name: "self"}},
				ReturnType: "() | Error",
			},
		},
		Env: ev.globalEnv,
	}

	stdinInstance := &StructInstance{
		Def:      stdinStructDef,
		Fields:   make(map[string]Value),
		Embedded: make(map[string]*StructInstance),
	}

	stdinInstance.Fields["Read"] = &BuiltinFunc{
		Name:     "Read",
		FuncType: readFuncType,
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Read expects 1 argument, got %d", len(args))
			}
			forced := Force(args[0])
			iv, ok := forced.(IntValue)
			if !ok {
				return nil, fmt.Errorf("Read expects Int, got %s", typeNameOf(forced))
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
			return ev.newOpThunk(opStdinRead, func() (Value, error) {
				r := ev.globalEnv.GetStdinReader()
				allocSize := numBytes
				if allocSize > 64*1024 {
					allocSize = 64 * 1024
				}
				buf := make([]byte, allocSize)
				n, err := r.Read(buf)
				if n > 0 {
					return BytesValue(string(buf[:n])), nil
				}
				if err == io.EOF || err == io.ErrNoProgress {
					return NilValue{}, nil
				}
				if err != nil {
					return ev.newErrorValue(err.Error()), nil
				}
				return BytesValue(""), nil
			}), nil
		},
	}
	stdinInstance.Fields["Close"] = &BuiltinFunc{
		Name:     "Close",
		FuncType: voidErrFuncType,
		Fn: func(args []Value) (Value, error) {
			if len(args) != 0 {
				return nil, fmt.Errorf("Close expects 0 arguments, got %d", len(args))
			}
			return &TupleValue{Elements: []Value{}}, nil
		},
	}
	ioExports["Stdin"] = stdinInstance

	// Stdout struct definition implementing WriteCloser
	stdoutStructDef := &StructDefValue{
		Name:          "StdoutType",
		FieldOrder:    []string{},
		FieldDefaults: make(map[string]ast.Expr),
		EmbeddedNames: []string{},
		Methods: map[string]*ast.FuncDef{
			"Write": {
				Name: "Write",
				Params: []ast.FuncParam{
					{Name: "self"},
					{Name: "b", TypeAnnot: "Bytes"},
				},
				ReturnType: "Int | Error",
			},
			"Close": {
				Name:       "Close",
				Params:     []ast.FuncParam{{Name: "self"}},
				ReturnType: "() | Error",
			},
			"Flush": {
				Name:       "Flush",
				Params:     []ast.FuncParam{{Name: "self"}},
				ReturnType: "() | Error",
			},
		},
		Env: ev.globalEnv,
	}

	stdoutInstance := &StructInstance{
		Def:      stdoutStructDef,
		Fields:   make(map[string]Value),
		Embedded: make(map[string]*StructInstance),
	}
	stdoutInstance.Fields["Write"] = &BuiltinFunc{
		Name:     "Write",
		FuncType: writeFuncType,
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Write expects 1 argument, got %d", len(args))
			}
			forced := Force(args[0])
			bv, ok := forced.(BytesValue)
			if !ok {
				return nil, fmt.Errorf("Write expects Bytes, got %s", typeNameOf(forced))
			}
			// C/Ruby behavior: flush buffered stdout before writing directly
			if stdoutWriter := ev.globalEnv.GetStdoutWriter(); stdoutWriter != nil {
				if err := stdoutWriter.Flush(); err != nil {
					return ev.newErrorValue(err.Error()), nil
				}
			}
			w := ev.globalEnv.GetRawStdout()
			n, err := w.Write([]byte(string(bv)))
			if err != nil {
				return ev.newErrorValue(err.Error()), nil
			}
			return NewIntValue(int64(n)), nil
		},
	}
	stdoutInstance.Fields["Close"] = &BuiltinFunc{
		Name:     "Close",
		FuncType: voidErrFuncType,
		Fn: func(args []Value) (Value, error) {
			if len(args) != 0 {
				return nil, fmt.Errorf("Close expects 0 arguments, got %d", len(args))
			}
			if stdoutWriter := ev.globalEnv.GetStdoutWriter(); stdoutWriter != nil {
				if err := stdoutWriter.Flush(); err != nil {
					return ev.newErrorValue(err.Error()), nil
				}
			}
			return &TupleValue{Elements: []Value{}}, nil
		},
	}
	stdoutInstance.Fields["Flush"] = &BuiltinFunc{
		Name:     "Flush",
		FuncType: voidErrFuncType,
		Fn: func(args []Value) (Value, error) {
			if len(args) != 0 {
				return nil, fmt.Errorf("Flush expects 0 arguments, got %d", len(args))
			}
			if stdoutWriter := ev.globalEnv.GetStdoutWriter(); stdoutWriter != nil {
				if err := stdoutWriter.Flush(); err != nil {
					return ev.newErrorValue(err.Error()), nil
				}
			}
			return &TupleValue{Elements: []Value{}}, nil
		},
	}
	ioExports["Stdout"] = stdoutInstance

	// Stderr struct definition implementing WriteCloser (Unbuffered)
	stderrStructDef := &StructDefValue{
		Name:          "StderrType",
		FieldOrder:    []string{},
		FieldDefaults: make(map[string]ast.Expr),
		EmbeddedNames: []string{},
		Methods: map[string]*ast.FuncDef{
			"Write": {
				Name: "Write",
				Params: []ast.FuncParam{
					{Name: "self"},
					{Name: "b", TypeAnnot: "Bytes"},
				},
				ReturnType: "Int | Error",
			},
			"Close": {
				Name:       "Close",
				Params:     []ast.FuncParam{{Name: "self"}},
				ReturnType: "() | Error",
			},
			"Flush": {
				Name:       "Flush",
				Params:     []ast.FuncParam{{Name: "self"}},
				ReturnType: "() | Error",
			},
		},
		Env: ev.globalEnv,
	}

	stderrInstance := &StructInstance{
		Def:      stderrStructDef,
		Fields:   make(map[string]Value),
		Embedded: make(map[string]*StructInstance),
	}
	stderrInstance.Fields["Write"] = &BuiltinFunc{
		Name:     "Write",
		FuncType: writeFuncType,
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Write expects 1 argument, got %d", len(args))
			}
			forced := Force(args[0])
			bv, ok := forced.(BytesValue)
			if !ok {
				return nil, fmt.Errorf("Write expects Bytes, got %s", typeNameOf(forced))
			}
			// C/Ruby behavior: flush buffered stdout before writing to stderr
			if stdoutWriter := ev.globalEnv.GetStdoutWriter(); stdoutWriter != nil {
				if err := stdoutWriter.Flush(); err != nil {
					return ev.newErrorValue(err.Error()), nil
				}
			}
			w := ev.globalEnv.GetRawStderr()
			n, err := w.Write([]byte(string(bv)))
			if err != nil {
				return ev.newErrorValue(err.Error()), nil
			}
			return NewIntValue(int64(n)), nil
		},
	}
	stderrInstance.Fields["Close"] = &BuiltinFunc{
		Name:     "Close",
		FuncType: voidErrFuncType,
		Fn: func(args []Value) (Value, error) {
			if len(args) != 0 {
				return nil, fmt.Errorf("Close expects 0 arguments, got %d", len(args))
			}
			return &TupleValue{Elements: []Value{}}, nil
		},
	}
	stderrInstance.Fields["Flush"] = &BuiltinFunc{
		Name:     "Flush",
		FuncType: voidErrFuncType,
		Fn: func(args []Value) (Value, error) {
			if len(args) != 0 {
				return nil, fmt.Errorf("Flush expects 0 arguments, got %d", len(args))
			}
			return &TupleValue{Elements: []Value{}}, nil
		},
	}
	ioExports["Stderr"] = stderrInstance

	// Helper to adapt a Les io.Reader value to Go io.Reader
	wrapReader := func(val Value) (io.Reader, error) {
		forced := Force(val)
		if _, ok := forced.(*StructInstance); !ok {
			return nil, fmt.Errorf("expected io::Reader, got %s", typeNameOf(forced))
		}
		return &customReaderAdapter{ev: ev, target: forced}, nil
	}

	// Helper to adapt a Les io.Writer value to Go io.Writer
	wrapWriter := func(val Value) (io.Writer, error) {
		forced := Force(val)
		if _, ok := forced.(*StructInstance); !ok {
			return nil, fmt.Errorf("expected io::Writer, got %s", typeNameOf(forced))
		}
		return &customWriterAdapter{ev: ev, target: forced}, nil
	}

	// Shared constructor for in-memory io.Reader backed by a Go io.Reader
	memReaderDef := &StructDefValue{
		Name:          "MemoryReader",
		FieldOrder:    []string{},
		FieldDefaults: make(map[string]ast.Expr),
		EmbeddedNames: []string{},
		Methods: map[string]*ast.FuncDef{
			"Read": {
				Name:       "Read",
				Params:     []ast.FuncParam{{Name: "self"}, {Name: "n", TypeAnnot: "Int"}},
				ReturnType: "Bytes | Nil | Error",
			},
		},
		Env: ev.globalEnv,
	}
	newMemReader := func(r io.Reader) *StructInstance {
		inst := &StructInstance{
			Def:      memReaderDef,
			Fields:   make(map[string]Value),
			Embedded: make(map[string]*StructInstance),
		}
		inst.Fields["Read"] = &BuiltinFunc{
			Name:     "Read",
			FuncType: readFuncType,
			Fn: func(args []Value) (Value, error) {
				if len(args) != 1 {
					return nil, fmt.Errorf("Read expects 1 argument, got %d", len(args))
				}
				forced := Force(args[0])
				iv, ok := forced.(IntValue)
				if !ok {
					return nil, fmt.Errorf("Read expects Int, got %s", typeNameOf(forced))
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
				n, err := r.Read(buf)
				if n > 0 {
					return BytesValue(string(buf[:n])), nil
				}
				if err == io.EOF || err == io.ErrNoProgress {
					return NilValue{}, nil
				}
				if err != nil {
					return ev.unwrapIOError(err), nil
				}
				return BytesValue(""), nil
			},
		}
		return inst
	}

	ioExports["ReadAll"] = &BuiltinFunc{
		Name:     "ReadAll",
		FuncType: ioModType.Exports["ReadAll"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("ReadAll expects 1 argument, got %d", len(args))
			}
			r, err := wrapReader(args[0])
			if err != nil {
				return nil, err
			}
			data, err := io.ReadAll(r)
			if err != nil {
				return ev.unwrapIOError(err), nil
			}
			return BytesValue(string(data)), nil
		},
	}

	ioExports["Copy"] = &BuiltinFunc{
		Name:     "Copy",
		FuncType: ioModType.Exports["Copy"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("Copy expects 2 arguments, got %d", len(args))
			}
			dst, err := wrapWriter(args[0])
			if err != nil {
				return nil, err
			}
			src, err := wrapReader(args[1])
			if err != nil {
				return nil, err
			}
			n, err := io.Copy(dst, src)
			if err != nil {
				return ev.unwrapIOError(err), nil
			}
			return NewIntValue(n), nil
		},
	}

	ioExports["NewStringReader"] = &BuiltinFunc{
		Name:     "NewStringReader",
		FuncType: ioModType.Exports["NewStringReader"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("NewStringReader expects 1 argument, got %d", len(args))
			}
			s, err := expectStringArg(args, 0, "NewStringReader")
			if err != nil {
				return nil, err
			}
			return newMemReader(strings.NewReader(s)), nil
		},
	}

	ioExports["NewBytesReader"] = &BuiltinFunc{
		Name:     "NewBytesReader",
		FuncType: ioModType.Exports["NewBytesReader"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("NewBytesReader expects 1 argument, got %d", len(args))
			}
			b, err := expectBytesArg(args, 0, "NewBytesReader")
			if err != nil {
				return nil, err
			}
			return newMemReader(&bytesReaderWrapper{data: b}), nil
		},
	}

	// Register module in built-in environment
	ev.builtinsEnv.RegisterModule(&ModuleValue{
		Name:    "io",
		Exports: ioExports,
	})
}

type bytesReaderWrapper struct {
	data []byte
	pos  int
}

func (r *bytesReaderWrapper) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.pos:])
	r.pos += n
	return n, nil
}
