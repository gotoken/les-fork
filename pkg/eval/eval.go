package eval

import (
	"bufio"
	"fmt"
	"io"
	"maps"
	"math"
	"math/big"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"les/pkg/ast"
	"les/pkg/elab"
	"les/pkg/typerep"
	"les/pkg/types"
)

var callIDCounter uint64

func nextCallID() uint64 {
	return atomic.AddUint64(&callIDCounter, 1)
}

// Evaluator runs Les AST nodes.
type Evaluator struct {
	builtinsEnv            *Environment
	globalEnv              *Environment
	inferencer             *types.Inferencer
	checkedRun             bool
	fileModuleLoader       *FileModuleLoader
	stdlibLoader           *FileModuleLoader
	errorStructDef         *StructDefValue
	termBackend            termBackend
	termReader             *termByteReader
	termMu                 sync.Mutex
	activeTermStates       []*termRawState
	cursorHiddenDepth      int
	ctrl                   *evalControl
	disableOSSignals       bool
	disableEmergencyOSExit bool
}

func NewEvaluator() *Evaluator {
	ctrl := newEvalControl()
	bEnv := NewEnvironment(nil)
	bEnv.ctrl = ctrl
	ev := &Evaluator{
		builtinsEnv: bEnv,
		globalEnv:   NewEnvironment(bEnv),
		ctrl:        ctrl,
	}
	ev.initErrorStructDef()
	ctrl.errorDef = ev.errorStructDef
	ev.initIOModule()
	ev.initBufioModule()
	ev.initTimeModule()
	ev.initRandModule()
	ev.initOSModule()
	ev.initFsModule()
	ev.initPathModule()
	ev.initTermModule()
	ev.initSignalModule()
	ev.initStringsModule()
	ev.initBytesModule()
	ev.initMathModule()
	ev.initUnicodeModule()
	ev.initJsonModule()
	ev.registerBuiltins()
	return ev
}

func (ev *Evaluator) SetInferencer(inf *types.Inferencer) {
	ev.inferencer = inf
	ev.setElaboration(nil)
	if ev.builtinsEnv != nil {
		ev.builtinsEnv.Inferencer = inf
	}
	if ev.globalEnv != nil {
		ev.globalEnv.Inferencer = inf
	}
}

// setElaboration attaches optional resolved type evidence for this exact AST.
// SetInferencer/SetExprTypes invalidate it; install it after setting inference.
// A checked evaluation uses a fresh evaluator for one program.
// Nominal patterns prefer this evidence; unsupported patterns retain legacy behavior.
func (ev *Evaluator) setElaboration(info *elab.Info) {
	if ev.globalEnv != nil {
		ev.globalEnv.setTypeInfo(info)
	}
}

func (ev *Evaluator) SetExprTypes(exprTypes map[ast.Expr]types.Type) {
	ev.setElaboration(nil)
	if ev.inferencer == nil {
		ev.inferencer = types.NewInferencer()
		ev.inferencer.UseLegacyEvaluation()
	}
	ev.inferencer.ExprTypes = exprTypes
	if ev.builtinsEnv != nil {
		ev.builtinsEnv.Inferencer = ev.inferencer
	}
	if ev.globalEnv != nil {
		ev.globalEnv.Inferencer = ev.inferencer
	}
}

func (ev *Evaluator) newThunk(expr ast.Expr, env *Environment) *Thunk {
	thunk := NewThunk(expr, env)
	if expr != nil && ev != nil && ev.inferencer != nil && ev.inferencer.ExprTypes != nil {
		if t, ok := ev.inferencer.ExprTypes[expr]; ok {
			thunk.InferredType = t
		}
	}
	return thunk
}

func (ev *Evaluator) SetOutput(w io.Writer) {
	if oldBW := ev.builtinsEnv.StdoutWriter; oldBW != nil {
		_ = oldBW.Flush()
		oldBW.Reset(io.Discard)
		ev.builtinsEnv.UnregisterBufioWriter(oldBW)
	}
	ev.builtinsEnv.RawStdout = w
	if w != nil {
		bw := bufio.NewWriter(w)
		ev.builtinsEnv.StdoutWriter = bw
		ev.builtinsEnv.RegisterBufioWriter(bw, w)
	} else {
		ev.builtinsEnv.StdoutWriter = nil
	}
}

func (ev *Evaluator) SetErrorOutput(w io.Writer) {
	ev.builtinsEnv.RawStderr = w
}

func (ev *Evaluator) SetInput(r io.Reader) {
	ev.builtinsEnv.RawStdin = r
	if ev.termReader != nil {
		ev.termReader.close()
		ev.termReader = nil
	}
	if r != nil {
		ev.builtinsEnv.StdinReader = bufio.NewReader(r)
	} else {
		ev.builtinsEnv.StdinReader = nil
	}
}

func (ev *Evaluator) callValue(calleeVal Value, args []Value) (Value, error) {
	forced := Force(calleeVal)
	switch fn := forced.(type) {
	case *BuiltinFunc:
		return fn.Fn(args)
	case *Closure:
		return ev.globalEnv.invokeClosure(fn, args)
	default:
		return nil, fmt.Errorf("cannot call non-function value: %v", forced)
	}
}

func (ev *Evaluator) SetModuleLoader(loader func(path string) (*ModuleValue, error)) {
	ev.builtinsEnv.Loader = loader
	ev.globalEnv.Loader = loader
}

func (ev *Evaluator) SetFileModuleLoader(fml *FileModuleLoader) {
	ev.fileModuleLoader = fml
	if fml != nil {
		fml.SetParentEnv(ev.builtinsEnv)
		ev.builtinsEnv.Loader = fml.Load
		ev.globalEnv.Loader = fml.Load
	} else {
		ev.builtinsEnv.Loader = nil
		ev.globalEnv.Loader = nil
	}
}

// initErrorStructDef initializes the shared SimpleError struct definition on ev.
func (ev *Evaluator) initErrorStructDef() {
	errorMethodFuncType := &types.FuncType{
		Arg: &types.TupleType{Elems: []types.Type{}},
		Ret: types.TypeString,
	}
	ev.errorStructDef = &StructDefValue{
		Name:          "SimpleError",
		FieldOrder:    []string{"message"},
		FieldDefaults: make(map[string]ast.Expr),
		EmbeddedNames: []string{},
		Methods: map[string]*ast.FuncDef{
			"Message": {
				Name: "Message",
				Body: []ast.Stmt{
					&ast.ReturnStmt{Value: &ast.Identifier{Name: "message"}},
				},
			},
			"Inspect": {
				Name: "Inspect",
				Body: []ast.Stmt{
					&ast.ReturnStmt{
						Value: &ast.BinaryExpr{
							Op:    "+",
							Left:  &ast.StringLit{Value: "Error: "},
							Right: &ast.Identifier{Name: "message"},
						},
					},
				},
			},
			"Error": {
				Name: "Error",
				Body: []ast.Stmt{
					&ast.ReturnStmt{Value: &ast.Identifier{Name: "message"}},
				},
			},
		},
		Env: ev.builtinsEnv,
		StructType: &types.StructType{
			Name: "SimpleError",
			Fields: map[string]types.Type{
				"message": types.TypeString,
			},
			FieldOrder: []string{"message"},
			Methods: map[string]*types.FuncType{
				"Message": errorMethodFuncType,
				"Inspect": errorMethodFuncType,
				"Error":   errorMethodFuncType,
			},
		},
	}
}

// newErrorValue constructs a SimpleError instance satisfying interface Error.
func (ev *Evaluator) newErrorValue(msg string) Value {
	return &StructInstance{
		Def: ev.errorStructDef,
		Fields: map[string]Value{
			"message": StringValue(msg),
		},
		Embedded: make(map[string]*StructInstance),
	}
}

func (ev *Evaluator) registerBuiltins() {
	// print: built-in effect boundary. Demands evaluation of its arguments without automatic newline.
	ev.builtinsEnv.Set("print", &BuiltinFunc{
		Name:     "print",
		FuncType: types.BuiltinPrintFuncType,
		Fn: func(args []Value) (Value, error) {
			parts := make([]string, len(args))
			for i, a := range args {
				val := Force(a)
				if !checkValueMatchesType(val, "Show", ev.globalEnv) {
					return nil, fmt.Errorf("type error in print: argument %d of type %s does not implement Show interface", i+1, typeNameOf(val))
				}
				parts[i] = val.String()
			}
			out := strings.Join(parts, "")
			w := ev.globalEnv.GetStdoutWriter()
			if _, err := w.WriteString(out); err != nil {
				return nil, err
			}
			if err := w.Flush(); err != nil {
				return nil, err
			}
			return &TupleValue{Elements: []Value{}}, nil
		},
	})

	// exit: terminates process with exit code (0 or 1 arg, Bool or Int).
	ev.builtinsEnv.Set("exit", &BuiltinFunc{
		Name:     "exit",
		FuncType: types.BuiltinExitFuncType,
		Fn: func(args []Value) (Value, error) {
			code := 0
			if len(args) == 0 {
				code = 0
			} else if len(args) == 1 {
				val := Force(args[0])
				switch v := val.(type) {
				case IntValue:
					if c, ok := v.ToInt(); ok {
						code = c
					} else {
						// Preserve non-zero exit status for out-of-range integers
						low := int(v.ToBig().Int64())
						if low != 0 {
							code = low
						} else {
							code = 1
						}
					}
				case BoolValue:
					if bool(v) {
						code = 0
					} else {
						code = 1
					}
				default:
					return nil, fmt.Errorf("exit expects Int or Bool, got %v", val)
				}
			} else {
				return nil, fmt.Errorf("exit expects 0 or 1 argument, got %d", len(args))
			}
			panic(&ExitError{Code: code})
		},
	})

	// Bytes: creates Bytes from String or empty if 0 args
	ev.builtinsEnv.Set("Bytes", &BuiltinFunc{
		Name:     "Bytes",
		FuncType: types.BuiltinBytesFuncType,
		Fn: func(args []Value) (Value, error) {
			if len(args) == 0 {
				return BytesValue(""), nil
			}
			if len(args) == 1 {
				forced := Force(args[0])
				switch v := forced.(type) {
				case StringValue:
					return BytesValue(string(v)), nil
				case BytesValue:
					return v, nil
				default:
					return nil, fmt.Errorf("Bytes constructor expects String or Bytes, got %s", typeNameOf(forced))
				}
			}
			return nil, fmt.Errorf("Bytes expects 0 or 1 arguments, got %d", len(args))
		},
	})

	// Global standard I/O streams
	bufioMod, _ := ev.builtinsEnv.GetModule("bufio")
	ioMod, _ := ev.builtinsEnv.GetModule("io")

	stdinConstructor := bufioMod.Exports["Reader"].(*BuiltinFunc)
	stdoutConstructor := bufioMod.Exports["Writer"].(*BuiltinFunc)

	stdinInst, _ := stdinConstructor.Fn([]Value{ioMod.Exports["Stdin"]})
	stdoutInst, _ := stdoutConstructor.Fn([]Value{ioMod.Exports["Stdout"]})
	stderrInst := ioMod.Exports["Stderr"]

	ev.builtinsEnv.Set("Stdin", stdinInst)
	ev.builtinsEnv.Set("Stdout", stdoutInst)
	ev.builtinsEnv.Set("Stderr", stderrInst)

	// gets: reads a single line from standard input, returning String or Nil on EOF.
	// Returns a lazy ActionThunk that only blocks when demanded.
	ev.builtinsEnv.Set("gets", &BuiltinFunc{
		Name:     "gets",
		FuncType: types.BuiltinGetsFuncType,
		Fn: func(args []Value) (Value, error) {
			if len(args) != 0 {
				return nil, fmt.Errorf("gets expects 0 arguments, got %d", len(args))
			}
			si := stdinInst.(*StructInstance)
			rlFn := si.Fields["ReadLine"].(*BuiltinFunc)
			rawThunk, err := rlFn.Fn([]Value{})
			if err != nil {
				return nil, err
			}
			return NewActionThunk(func() (Value, error) {
				v := Force(rawThunk)
				if checkValueMatchesType(v, "Error", ev.globalEnv) {
					if si, ok := v.(*StructInstance); ok {
						if msgVal, ok := si.Fields["message"]; ok {
							return nil, fmt.Errorf("%s", Force(msgVal).String())
						}
					}
					return nil, fmt.Errorf("%s", strings.TrimPrefix(v.String(), "Error: "))
				}
				return v, nil
			}), nil
		},
	})

	// Default CLI arguments & program name
	ev.builtinsEnv.Set("Args", &TupleValue{Elements: []Value{}})
	ev.builtinsEnv.Set("ProgramName", StringValue(""))
	ev.builtinsEnv.Set("scriptName", StringValue(""))

	// Built-in Regex constructor: (pattern: String, [flags: String]) -> Regex
	ev.builtinsEnv.Set("Regex", &BuiltinFunc{
		Name:     "Regex",
		FuncType: types.BuiltinRegexFuncType,
		Fn: func(args []Value) (Value, error) {
			if len(args) < 1 || len(args) > 2 {
				return nil, fmt.Errorf("Regex takes 1 or 2 arguments, got %d", len(args))
			}
			pVal := Force(args[0])
			ps, ok := pVal.(StringValue)
			if !ok {
				return nil, fmt.Errorf("Regex pattern must be String, got %s", typeNameOf(pVal))
			}
			flags := ""
			if len(args) == 2 {
				fVal := Force(args[1])
				fs, ok := fVal.(StringValue)
				if !ok {
					return nil, fmt.Errorf("Regex flags must be String, got %s", typeNameOf(fVal))
				}
				flags = string(fs)
			}
			return CompileRegex(string(ps), flags)
		},
	})

	// Built-in TryRegex constructor: (pattern: String, [flags: String]) -> Regex | Error
	ev.builtinsEnv.Set("TryRegex", &BuiltinFunc{
		Name:     "TryRegex",
		FuncType: types.BuiltinTryRegexFuncType,
		Fn: func(args []Value) (Value, error) {
			if len(args) < 1 || len(args) > 2 {
				return nil, fmt.Errorf("TryRegex takes 1 or 2 arguments, got %d", len(args))
			}
			ps, err := expectStringArg(args, 0, "TryRegex")
			if err != nil {
				return nil, err
			}
			flags := ""
			if len(args) == 2 {
				fs, err := expectStringArg(args, 1, "TryRegex")
				if err != nil {
					return nil, err
				}
				flags = fs
			}
			rv, err := CompileRegex(ps, flags)
			if err != nil {
				return ev.newErrorValue(err.Error()), nil
			}
			return rv, nil
		},
	})

	// Built-in RegexEscape: (s: String) -> String
	ev.builtinsEnv.Set("RegexEscape", &BuiltinFunc{
		Name:     "RegexEscape",
		FuncType: types.BuiltinRegexEscapeFuncType,
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("RegexEscape takes 1 argument, got %d", len(args))
			}
			s, err := expectStringArg(args, 0, "RegexEscape")
			if err != nil {
				return nil, err
			}
			return StringValue(regexp.QuoteMeta(s)), nil
		},
	})

	// Built-in Dict constructor: ([entries: ((K, V), ...)]) -> {K: V}
	ev.builtinsEnv.Set("Dict", &BuiltinFunc{
		Name:     "Dict",
		FuncType: types.BuiltinDictFuncType,
		Fn: func(args []Value) (Value, error) {
			if len(args) > 1 {
				return nil, fmt.Errorf("Dict expects 0 or 1 argument, got %d", len(args))
			}
			if len(args) == 0 {
				return NewEmptyDict(), nil
			}
			tv, ok := Force(args[0]).(*TupleValue)
			if !ok {
				return nil, fmt.Errorf("Dict entries argument must be Tuple, got %s", typeNameOf(Force(args[0])))
			}
			if tv.IsVariadic {
				return nil, fmt.Errorf("Dict entries tuple cannot be infinite")
			}
			d := NewEmptyDict()
			for i, el := range tv.Elements {
				pair, ok := Force(el).(*TupleValue)
				if !ok || pair.IsVariadic || len(pair.Elements) != 2 {
					return nil, fmt.Errorf("Dict entry %d must be a 2-element (key, value) tuple", i)
				}
				kVal := Force(pair.Elements[0])
				dk, err := TryMakeDictKey(kVal)
				if err != nil {
					return nil, err
				}
				d = d.Set(dk, kVal, pair.Elements[1])
			}
			return d, nil
		},
	})

	// Built-in Error constructor using shared SimpleError struct definition
	ev.builtinsEnv.Set("Error", &BuiltinFunc{
		Name: "Error",
		FuncType: &types.FuncType{
			Arg:      &types.TupleType{Elems: []types.Type{types.BuiltinShowIface}},
			MinArity: 0,
			MaxArity: 1,
			Ret:      types.BuiltinErrorIface,
		},
		Fn: func(args []Value) (Value, error) {
			msg := "error"
			if len(args) > 0 {
				msg = Force(args[0]).String()
			}
			return ev.newErrorValue(msg), nil
		},
	})

	// Built-in Show interface definition: Inspect(): String, Type(): String
	ev.builtinsEnv.Set("Show", &InterfaceDefValue{
		Name: "Show",
		Methods: map[string]ast.MethodSig{
			"Inspect": {
				Name:   "Inspect",
				Params: []ast.FuncParam{},
			},
			"Type": {
				Name:   "Type",
				Params: []ast.FuncParam{},
			},
		},
	})

	// Built-in Equatable interface definition: ==(other: T): Bool
	ev.builtinsEnv.Set("Equatable", &InterfaceDefValue{
		Name: "Equatable",
		TypeParams: []ast.TypeParam{
			{Name: "T", Default: "Self"},
		},
		Methods: map[string]ast.MethodSig{
			"==": {
				Name: "==",
				Params: []ast.FuncParam{
					{Name: "other", TypeAnnot: "T"},
				},
				ReturnType: "Bool",
			},
		},
	})

	// Built-in Comparable interface definition: ==(other: T): Bool, <(other: T): Bool
	ev.builtinsEnv.Set("Comparable", &InterfaceDefValue{
		Name: "Comparable",
		TypeParams: []ast.TypeParam{
			{Name: "T", Default: "Self"},
		},
		Embedded: []string{"Equatable[T]"},
		Methods: map[string]ast.MethodSig{
			"==": {
				Name: "==",
				Params: []ast.FuncParam{
					{Name: "other", TypeAnnot: "T"},
				},
				ReturnType: "Bool",
			},
			"<": {
				Name: "<",
				Params: []ast.FuncParam{
					{Name: "other", TypeAnnot: "T"},
				},
				ReturnType: "Bool",
			},
		},
	})

	// Built-in Indexable interface definition: [](key: K): V, Len(): Int
	ev.builtinsEnv.Set("Indexable", &InterfaceDefValue{
		Name: "Indexable",
		TypeParams: []ast.TypeParam{
			{Name: "K"},
			{Name: "V"},
		},
		Methods: map[string]ast.MethodSig{
			"[]": {
				Name: "[]",
				Params: []ast.FuncParam{
					{Name: "key", TypeAnnot: "K"},
				},
				ReturnType: "V",
			},
			"Len": {
				Name:       "Len",
				Params:     []ast.FuncParam{},
				ReturnType: "Int",
			},
		},
	})

	// Built-in Numeric interface definition: Int(): Int, Float(): Float, Abs(): Self, +: Self, -: Self, *: Self, /: Self
	ev.builtinsEnv.Set("Numeric", &InterfaceDefValue{
		Name: "Numeric",
		TypeParams: []ast.TypeParam{
			{Name: "T", Default: "Self"},
		},
		Embedded: []string{"Comparable[T]"},
		Methods: map[string]ast.MethodSig{
			"==": {
				Name: "==",
				Params: []ast.FuncParam{
					{Name: "other", TypeAnnot: "T"},
				},
				ReturnType: "Bool",
			},
			"<": {
				Name: "<",
				Params: []ast.FuncParam{
					{Name: "other", TypeAnnot: "T"},
				},
				ReturnType: "Bool",
			},
			"Int": {
				Name:       "Int",
				Params:     []ast.FuncParam{},
				ReturnType: "Int",
			},
			"Float": {
				Name:       "Float",
				Params:     []ast.FuncParam{},
				ReturnType: "Float",
			},
			"Abs": {
				Name:       "Abs",
				Params:     []ast.FuncParam{},
				ReturnType: "Self",
			},
			"+": {
				Name: "+",
				Params: []ast.FuncParam{
					{Name: "other", TypeAnnot: "T"},
				},
				ReturnType: "Self",
			},
			"-": {
				Name: "-",
				Params: []ast.FuncParam{
					{Name: "other", TypeAnnot: "T"},
				},
				ReturnType: "Self",
			},
			"*": {
				Name: "*",
				Params: []ast.FuncParam{
					{Name: "other", TypeAnnot: "T"},
				},
				ReturnType: "Self",
			},
			"/": {
				Name: "/",
				Params: []ast.FuncParam{
					{Name: "other", TypeAnnot: "T"},
				},
				ReturnType: "Self",
			},
		},
	})
}

func (ev *Evaluator) SetArgs(args []string) {
	elems := make([]Value, len(args))
	for i, a := range args {
		elems[i] = StringValue(a)
	}
	ev.builtinsEnv.Set("Args", &TupleValue{Elements: elems})
}

func (ev *Evaluator) SetProgramName(name string) {
	ev.builtinsEnv.Set("ProgramName", StringValue(name))
	if ev.builtinsEnv.Filename == "" {
		ev.builtinsEnv.Filename = name
	}
}

func (ev *Evaluator) SetScriptName(name string) {
	ev.globalEnv.Set("scriptName", StringValue(name))
	if ev.globalEnv.Filename == "" {
		ev.globalEnv.Filename = name
	}
}

// ExitError indicates that exit() was called to terminate execution.
type ExitError struct {
	Code int
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("exit with code %d", e.Code)
}

// typeArgsMemo holds the type arguments inferred while a type name is computed
// for a caller that must not modify existing instances. A nil entry means that
// they could not all be determined, or are still being inferred. With a nil
// typeArgsMemo they are recorded on the instances instead.
type typeArgsMemo map[*StructInstance][]string

// typeArgs returns the type arguments of si, inferring them if it has none.
func (memo typeArgsMemo) typeArgs(si *StructInstance) []string {
	if len(si.TypeArgs) > 0 || si.Def == nil || len(si.Def.TypeParams) == 0 {
		return si.TypeArgs
	}
	if memo == nil {
		inferStructInstanceTypeArgs(si)
		return si.TypeArgs
	}
	args, seen := memo[si]
	if !seen {
		memo[si] = nil // cuts cycles
		if inferred, ok := inferredTypeArgs(si, memo); ok {
			args = inferred
			memo[si] = args
		}
	}
	return args
}

func typeNameOf(val Value) string {
	return typeNameWithDepth(val, 0, nil)
}

func valueOrThunkTypeNameWithDepth(val Value, depth int, memo typeArgsMemo) string {
	if evaluated, ok := PeekEvaluated(val); ok {
		return typeNameWithDepth(evaluated, depth, memo)
	}
	if thunk, ok := val.(*Thunk); ok {
		if thunk.InferredType != nil {
			if t, ok := thunk.InferredType.(types.Type); ok && t != types.TypeUnknown && !types.ContainsSelfOrParam(t) {
				return t.String()
			}
		}
		return "Unknown"
	}
	return typeNameWithDepth(Force(val), depth, memo)
}

func joinSortedTypeSet(typeSet map[string]bool) string {
	typesList := make([]string, 0, len(typeSet))
	for t := range typeSet {
		typesList = append(typesList, t)
	}
	sort.Strings(typesList)
	return strings.Join(typesList, " | ")
}

func typeNameWithDepth(val Value, depth int, memo typeArgsMemo) string {
	if depth > 10 {
		return "..."
	}
	switch v := val.(type) {
	case IntValue:
		return "Int"
	case FloatValue:
		return "Float"
	case StringValue:
		return "String"
	case BytesValue:
		return "Bytes"
	case BoolValue:
		return "Bool"
	case NilValue:
		return "Nil"
	case *RegexValue:
		return "Regex"
	case *MatchValue:
		return "Match"
	case *TupleValue:
		if len(v.Elements) == 0 {
			if v.IsVariadic {
				return "(...)"
			}
			return "()"
		}
		parts := make([]string, len(v.Elements))
		for i, el := range v.Elements {
			parts[i] = valueOrThunkTypeNameWithDepth(el, depth+1, memo)
		}
		if v.IsVariadic {
			return "(" + strings.Join(parts, ", ") + ", ...)"
		}
		return "(" + strings.Join(parts, ", ") + ")"
	case *DictValue:
		if v.Len() == 0 {
			return "{Unknown: Unknown}"
		}
		keyTypesSet := make(map[string]bool)
		valTypesSet := make(map[string]bool)

		v.ForEach(func(dk DictKey, actualKey Value, entryVal Value) bool {
			var kType string
			if actualKey != nil {
				kType = valueOrThunkTypeNameWithDepth(actualKey, depth+1, memo)
			}
			if kType == "" {
				kType = dk.Type
			}
			keyTypesSet[kType] = true

			vType := valueOrThunkTypeNameWithDepth(entryVal, depth+1, memo)
			valTypesSet[vType] = true
			return true
		})

		keyTypeStr := joinSortedTypeSet(keyTypesSet)
		valTypeStr := joinSortedTypeSet(valTypesSet)
		return fmt.Sprintf("{%s: %s}", keyTypeStr, valTypeStr)
	case *StructInstance:
		if typeArgs := memo.typeArgs(v); len(typeArgs) > 0 {
			return fmt.Sprintf("%s[%s]", v.Def.Name, strings.Join(typeArgs, ", "))
		}
		return v.Def.Name
	case *StructDefValue:
		if v.StructType != nil {
			if st, ok := v.StructType.(*types.StructType); ok {
				if initFn, ok := st.Methods["init"]; ok {
					return initFn.String()
				}
			}
		}
		if len(v.TypeArgs) > 0 {
			return fmt.Sprintf("() -> %s[%s]", v.Name, strings.Join(v.TypeArgs, ", "))
		}
		return "() -> " + v.Name

	case *Closure:
		if v.FuncType != nil {
			if t, ok := v.FuncType.(*types.FuncType); ok {
				return t.String()
			}
		}
		return "Function"
	case *BuiltinFunc:
		if v.FuncType != nil {
			if t, ok := v.FuncType.(*types.FuncType); ok {
				return t.String()
			}
		}
		return "Function"
	default:
		return "Unknown"
	}
}

func parseTypeAnnotInEnv(annot string, env *Environment) (types.Type, error) {
	annot = strings.TrimSpace(annot)
	if annot == "" {
		return types.TypeUnknown, nil
	}
	var inf *types.Inferencer
	if env != nil && env.Inferencer != nil {
		if i, ok := env.Inferencer.(*types.Inferencer); ok {
			inf = i
		}
	}
	if inf != nil {
		if t, err := inf.ParseTypeAnnot(annot); err == nil {
			return t, nil
		}
	} else {
		if t, err := types.ParseTypeAnnot(annot); err == nil {
			return t, nil
		}
	}
	if env != nil {
		extraTypes := make(map[string]types.Type)
		for cur := env; cur != nil; cur = cur.parent {
			for name, val := range cur.store {
				if _, exists := extraTypes[name]; exists {
					continue
				}
				v := val
				if evaluated, isEval := PeekEvaluated(val); isEval {
					v = evaluated
				}
				if sDef, ok := v.(*StructDefValue); ok {
					if sDef.StructType != nil {
						if st, ok := sDef.StructType.(types.Type); ok {
							extraTypes[name] = st
							continue
						}
					}
					extraTypes[name] = &types.StructType{Name: sDef.Name}
				} else if iDef, ok := v.(*InterfaceDefValue); ok {
					extraTypes[name] = &types.InterfaceType{Name: iDef.Name}
				}
			}
		}
		if len(extraTypes) > 0 {
			return types.ParseTypeAnnotWithEnv(annot, inf, extraTypes)
		}
	}
	if inf != nil {
		return inf.ParseTypeAnnot(annot)
	}
	return types.ParseTypeAnnot(annot)
}

func resolveTypeParamFromEnv(t types.Type, env *Environment, inf *types.Inferencer) types.Type {
	if t == nil || !types.ContainsSelfOrParam(t) || env == nil {
		return t
	}
	// Type parameters bound by enclosing generic function calls and methods of
	// generic structs; inner scopes shadow outer ones.
	bindings := make(map[string]types.Type)
	for name, arg := range env.visibleTypeArgs() {
		if argT, err := parseTypeAnnotInEnv(arg, env); err == nil && argT != nil {
			bindings[name] = argT
		}
	}
	if selfVal, found := env.Get("self"); found && selfVal != nil {
		selfToUse := selfVal
		if evaluated, isEval := PeekEvaluated(selfVal); isEval {
			selfToUse = evaluated
		}
		if si, ok := selfToUse.(*StructInstance); ok && len(si.TypeArgs) > 0 && si.Def != nil {
			for i, tp := range si.Def.TypeParams {
				if _, bound := bindings[tp.Name]; bound {
					continue
				}
				if i < len(si.TypeArgs) {
					if argT, err := parseTypeAnnotInEnv(si.TypeArgs[i], env); err == nil && argT != nil {
						bindings[tp.Name] = argT
					}
				}
			}
			selfTypeName := fmt.Sprintf("%s[%s]", si.Def.Name, strings.Join(si.TypeArgs, ", "))
			if selfT, err := parseTypeAnnotInEnv(selfTypeName, env); err == nil && selfT != nil {
				bindings["Self"] = selfT
			}
		}
	}
	if len(bindings) > 0 {
		subT := types.Substitute(t, bindings)
		if selfT, ok := bindings["Self"]; ok {
			subT = types.SubstituteSelf(subT, selfT)
		}
		return subT
	}
	return t
}

func safeFieldTypeName(val Value, memo typeArgsMemo) string {
	return safeFieldTypeNameWithDepth(val, 0, memo)
}

func safeFieldTypeNameWithDepth(val Value, depth int, memo typeArgsMemo) string {
	if depth > 16 {
		return ""
	}
	if evaluated, ok := PeekEvaluated(val); ok {
		return typeNameWithDepth(evaluated, 0, memo)
	}
	if thunk, ok := val.(*Thunk); ok {
		if thunk.InferredType != nil {
			if t, ok := thunk.InferredType.(types.Type); ok && t != types.TypeUnknown {
				if types.ContainsSelfOrParam(t) {
					var inf *types.Inferencer
					if thunk.Env != nil && thunk.Env.Inferencer != nil {
						if i, ok := thunk.Env.Inferencer.(*types.Inferencer); ok {
							inf = i
						}
					}
					t = resolveTypeParamFromEnv(t, thunk.Env, inf)
				}
				if t != nil && t != types.TypeUnknown && !types.ContainsSelfOrParam(t) {
					return t.String()
				}
			}
		}
		if thunk.Expr != nil {
			if litVal, ok := evalLiteral(thunk.Expr); ok {
				return typeNameWithDepth(litVal, 0, memo)
			}
			if id, ok := thunk.Expr.(*ast.Identifier); ok && thunk.Env != nil {
				if v, found := thunk.Env.Get(id.Name); found && v != nil && v != val {
					if tName := safeFieldTypeNameWithDepth(v, depth+1, memo); tName != "" && tName != "Unknown" {
						return tName
					}
				}
			}
			if mem, ok := thunk.Expr.(*ast.MemberAccessExpr); ok && thunk.Env != nil {
				if id, ok := mem.Target.(*ast.Identifier); ok {
					if objVal, found := thunk.Env.Get(id.Name); found && objVal != nil {
						if evaluated, ok := PeekEvaluated(objVal); ok {
							if si, ok := evaluated.(*StructInstance); ok {
								if fv, ok := si.Fields[mem.Member]; ok {
									if tName := safeFieldTypeNameWithDepth(fv, depth+1, memo); tName != "" && tName != "Unknown" {
										return tName
									}
								}
							}
						}
					}
				}
			}
			if tup, ok := thunk.Expr.(*ast.TupleLit); ok {
				if len(tup.Elements) == 0 {
					if tup.IsVariadic {
						return "(...)"
					}
					return "()"
				}
				hasSpread := false
				for _, el := range tup.Elements {
					if _, isSp := el.(*ast.SpreadExpr); isSp {
						hasSpread = true
						break
					}
				}
				if !hasSpread {
					parts := make([]string, len(tup.Elements))
					for i, el := range tup.Elements {
						if lv, ok := evalLiteral(el); ok {
							parts[i] = typeNameWithDepth(lv, 0, memo)
						} else {
							parts[i] = "Unknown"
						}
					}
					if tup.IsVariadic {
						return "(" + strings.Join(parts, ", ") + ", ...)"
					}
					return "(" + strings.Join(parts, ", ") + ")"
				}
			}
		}
	}
	return ""
}

func matchTypeStringToField(declaredType types.Type, valTypeStr string, bindings map[string]string) {
	if declaredType == nil || valTypeStr == "" || valTypeStr == "Unknown" {
		return
	}
	switch dt := declaredType.(type) {
	case *types.TypeParamType:
		if _, ok := bindings[dt.Name]; !ok {
			bindings[dt.Name] = valTypeStr
		}
	case *types.TupleType:
		if strings.HasPrefix(valTypeStr, "(") && strings.HasSuffix(valTypeStr, ")") {
			inner := strings.TrimSpace(valTypeStr[1 : len(valTypeStr)-1])
			if inner != "" && inner != "..." {
				parts := splitTopLevelCommas(inner)
				if len(parts) > 0 && parts[len(parts)-1] == "..." {
					parts = parts[:len(parts)-1]
				}
				if dt.IsVariadic && len(dt.Elems) > 0 {
					varElem := dt.Elems[len(dt.Elems)-1]
					for _, p := range parts {
						matchTypeStringToField(varElem, p, bindings)
					}
				} else {
					for i := 0; i < len(dt.Elems) && i < len(parts); i++ {
						matchTypeStringToField(dt.Elems[i], parts[i], bindings)
					}
				}
			}
		}
	case *types.DictType:
		if strings.HasPrefix(valTypeStr, "{") && strings.HasSuffix(valTypeStr, "}") {
			inner := strings.TrimSpace(valTypeStr[1 : len(valTypeStr)-1])
			colonIdx := -1
			pDepth := 0
			bDepth := 0
			brDepth := 0
			for i, r := range inner {
				if r == '(' {
					pDepth++
				} else if r == ')' {
					pDepth--
				} else if r == '[' {
					bDepth++
				} else if r == ']' {
					bDepth--
				} else if r == '{' {
					brDepth++
				} else if r == '}' {
					brDepth--
				} else if r == ':' && pDepth == 0 && bDepth == 0 && brDepth == 0 {
					if i+1 < len(inner) && inner[i+1] == ':' {
						i++ // skip '::' scope resolution operator
						continue
					}
					colonIdx = i
					break
				}
			}
			if colonIdx != -1 {
				kStr := strings.TrimSpace(inner[:colonIdx])
				vStr := strings.TrimSpace(inner[colonIdx+1:])
				matchTypeStringToField(dt.Key, kStr, bindings)
				matchTypeStringToField(dt.Value, vStr, bindings)
			}
		}
	case *types.StructType:
		base, args, isGen := parseGenericTypeAnnot(valTypeStr)
		baseName := base
		if strings.Contains(baseName, "::") {
			parts := strings.Split(baseName, "::")
			baseName = parts[len(parts)-1]
		}
		if isGen && (dt.Name == base || dt.Name == baseName) {
			for i := 0; i < len(dt.TypeArgs) && i < len(args); i++ {
				matchTypeStringToField(dt.TypeArgs[i], args[i], bindings)
			}
		}
	}
}

func inferStructInstanceTypeArgs(inst *StructInstance) {
	if inst.Def == nil || len(inst.Def.TypeParams) == 0 {
		return
	}
	if len(inst.TypeArgs) > 0 {
		return
	}
	if args, ok := inferredTypeArgs(inst, nil); ok {
		inst.TypeArgs = args
	}
}

// inferredTypeArgs infers type arguments from the fields of inst without
// changing it. It reports whether every type argument was determined; those
// that were not are "Unknown". See typeArgsMemo for the instances held by the
// fields.
func inferredTypeArgs(inst *StructInstance, memo typeArgsMemo) ([]string, bool) {
	bindings := make(map[string]string)
	if inst.Def.StructType != nil {
		if st, ok := inst.Def.StructType.(*types.StructType); ok {
			for fName, fType := range st.Fields {
				if fVal, ok := inst.Fields[fName]; ok {
					tName := safeFieldTypeName(fVal, memo)
					if tName != "" && tName != "Unknown" {
						matchTypeStringToField(fType, tName, bindings)
					}
				}
			}
		}
	} else if len(inst.Def.FieldTypes) > 0 {
		var selfType types.Type
		if inst.Def != nil && inst.Def.Name != "" {
			selfType = &types.StructType{Name: inst.Def.Name}
		}
		for fName, fAnnot := range inst.Def.FieldTypes {
			if fVal, ok := inst.Fields[fName]; ok {
				tName := safeFieldTypeName(fVal, memo)
				if tName != "" && tName != "Unknown" {
					if parsedT, err := types.ParseTypeAnnotWithParams(fAnnot, inst.Def.TypeParams, selfType); err == nil {
						matchTypeStringToField(parsedT, tName, bindings)
					}
				}
			}
		}
	}
	res := make([]string, len(inst.Def.TypeParams))
	allFound := true
	for i, tp := range inst.Def.TypeParams {
		if inst.Def != nil && inst.Def.Name != "" {
			bindings["Self"] = inst.Def.Name
		}
		if b, ok := bindings[tp.Name]; ok {
			res[i] = b
		} else if tp.Default != "" {
			res[i] = substituteTypeString(tp.Default, bindings)
			bindings[tp.Name] = res[i]
		} else {
			allFound = false
			res[i] = "Unknown"
			bindings[tp.Name] = res[i]
		}
	}
	return res, allFound
}

// bindEmbeddedTypeArgs adds to bindings the substitution for the type arguments
// of the structs embedded in def. Type parameters without an argument are
// "Unknown". The caller allocates the map so that it can stay on its stack.
func bindEmbeddedTypeArgs(bindings map[string]string, def *StructDefValue, typeArgs []string) {
	args := make([]string, len(def.TypeParams))
	for i, tp := range def.TypeParams {
		args[i] = "Unknown"
		if i < len(typeArgs) {
			args[i] = typeArgs[i]
		}
		bindings[tp.Name] = args[i]
	}
	bindings["Self"] = def.Name
	if len(args) > 0 {
		bindings["Self"] = fmt.Sprintf("%s[%s]", def.Name, strings.Join(args, ", "))
	}
}

// hasUnknownTypeArg reports whether the type string contains "Unknown".
func hasUnknownTypeArg(s string) bool {
	return strings.Contains(s, "Unknown") && substituteTypeString(s, map[string]string{"Unknown": ""}) != s
}

// fillEmbeddedTypeArgs gives the undetermined type arguments of the structs
// embedded in inst the ones that the declaration of inst specifies. Determined
// type arguments belong to the embedded value and are kept. The embedded value
// may be shared, so no existing instance is modified, not even to record what
// is inferred here: inst gets a copy sharing the fields of the embedded value.
func fillEmbeddedTypeArgs(inst *StructInstance) {
	for _, embName := range inst.Def.EmbeddedNames {
		lookupName, declared, isGen := parseGenericTypeAnnot(embName)
		sub := inst.Embedded[lookupName]
		if !isGen || sub == nil || sub.Def == nil || len(sub.Def.TypeParams) == 0 {
			continue
		}
		typeArgs := sub.TypeArgs
		if len(typeArgs) == 0 {
			typeArgs, _ = inferredTypeArgs(sub, typeArgsMemo{})
		} else if len(sub.typeArgsRep) == len(sub.Def.TypeParams) {
			// Evidence exists only if the type checker determined every
			// argument, even when one of them is a user type named Unknown.
			continue
		}
		if !slices.ContainsFunc(typeArgs, hasUnknownTypeArg) {
			continue
		}
		bindings := make(map[string]string)
		bindEmbeddedTypeArgs(bindings, inst.Def, inst.TypeArgs)
		for i, a := range declared {
			declared[i] = substituteTypeString(a, bindings)
		}
		declaredArgs := typeParamBindings(sub.Def.TypeParams, declared, nil)
		filled := slices.Clone(typeArgs)
		for i, tp := range sub.Def.TypeParams {
			if i >= len(filled) || !hasUnknownTypeArg(filled[i]) {
				continue
			}
			// A partly known argument is only replaced by a fully known one.
			if arg := declaredArgs[tp.Name]; filled[i] == "Unknown" || !hasUnknownTypeArg(arg) {
				filled[i] = arg
			}
		}
		if slices.Equal(filled, typeArgs) {
			continue
		}
		specialized := *sub
		specialized.TypeArgs = filled
		specialized.typeArgsRep = nil // defensive: must not contradict TypeArgs
		specialized.initializing = nil
		replaceEmbedded(inst.Fields, inst.Embedded, lookupName, &specialized)
	}
}

// replaceEmbedded makes si the struct embedded as lookupName, in embedded and
// in the entries of fields that hold the current one.
func replaceEmbedded(fields map[string]Value, embedded map[string]*StructInstance, lookupName string, si *StructInstance) {
	old := embedded[lookupName]
	embedded[lookupName] = si
	_, fName := embeddedKeys(lookupName)
	for _, name := range []string{lookupName, fName} {
		if v, ok := PeekEvaluated(fields[name]); ok && v == Value(old) {
			fields[name] = si
		}
	}
}

// embeddedKeys returns, for an entry of StructDefValue.EmbeddedNames, its key in
// StructInstance.Embedded, which has no type arguments, and the name of the
// embedded field, which has no module either.
func embeddedKeys(embName string) (lookupName, fName string) {
	lookupName = embName
	if base, _, isGen := parseGenericTypeAnnot(embName); isGen {
		lookupName = base
	}
	return lookupName, lookupName[strings.LastIndex(lookupName, ":")+1:]
}

// embeddedStructDef returns the definition of the struct that sDef embeds as
// lookupName, without type arguments, or nil if it is not found.
func (env *Environment) embeddedStructDef(sDef *StructDefValue, lookupName string) *StructDefValue {
	searchEnv := env
	if sDef.Env != nil {
		searchEnv = sDef.Env
	}
	var embDefVal Value
	var ok bool
	if strings.Contains(lookupName, "::") {
		parts := strings.SplitN(lookupName, "::", 2)
		if mod, modOk := searchEnv.GetModule(parts[0]); modOk {
			embDefVal, ok = mod.Exports[parts[1]]
		} else if mod, modOk := env.GetModule(parts[0]); modOk {
			embDefVal, ok = mod.Exports[parts[1]]
		}
	} else {
		embDefVal, ok = searchEnv.Get(lookupName)
		if !ok && searchEnv != env {
			embDefVal, ok = env.Get(lookupName)
		}
	}
	if !ok {
		return nil
	}
	forcedEmb := Force(embDefVal)
	if bf, isBF := forcedEmb.(*BuiltinFunc); isBF && bf.TypeDef != nil {
		forcedEmb = Force(bf.TypeDef)
	}
	embDef, _ := forcedEmb.(*StructDefValue)
	return embDef
}

// promotedFrom returns the entry of sDef.EmbeddedNames that the field name is
// promoted from, or "" if name is not a promoted field or is ambiguous. It
// follows the rules of StructInstance.LookupMember.
func (env *Environment) promotedFrom(sDef *StructDefValue, name string) string {
	type embedding struct {
		def  *StructDefValue
		from string            // the entry of sDef.EmbeddedNames that leads to def
		path []*StructDefValue // the definitions down to def, to end cycles
	}
	if slices.Contains(sDef.FieldOrder, name) || len(sDef.AllMethods[name]) > 0 {
		return ""
	}
	visited := map[*StructDefValue]bool{sDef: true}
	for level := []embedding{{def: sDef, path: []*StructDefValue{sDef}}}; len(level) > 0; {
		var next []embedding
		found, candidates := "", 0
		for _, e := range level {
			for _, embName := range e.def.EmbeddedNames {
				lookupName, _, isGen := parseGenericTypeAnnot(embName)
				if !isGen {
					lookupName = embName
				}
				def := env.embeddedStructDef(e.def, lookupName)
				if def == nil || visited[def] || slices.Contains(e.path, def) {
					continue
				}
				// Each specialization of a generic struct is a definition of its own.
				visited[def] = !isGen
				from := e.from
				if from == "" {
					from = embName
				}
				if slices.Contains(def.FieldOrder, name) {
					found = from
					candidates++
				} else if len(def.AllMethods[name]) > 0 {
					candidates++
				}
				next = append(next, embedding{def: def, from: from, path: append(slices.Clip(e.path), def)})
			}
		}
		if candidates > 0 {
			if candidates > 1 {
				return ""
			}
			return found
		}
		level = next
	}
	return ""
}

// takePromoted removes the promoted fields of sDef from fields and returns them
// by the entry of sDef.EmbeddedNames that they are promoted from. A promoted
// field is stored in the embedded value only, where the outer value finds it.
func (env *Environment) takePromoted(sDef *StructDefValue, fields map[string]Value) map[string]map[string]Value {
	if len(sDef.EmbeddedNames) == 0 {
		return nil
	}
	var promoted map[string]map[string]Value
	for name, v := range fields {
		embName := env.promotedFrom(sDef, name)
		if embName == "" {
			continue
		}
		if promoted == nil {
			promoted = make(map[string]map[string]Value)
		}
		if promoted[embName] == nil {
			promoted[embName] = make(map[string]Value)
		}
		promoted[embName][name] = v
		delete(fields, name)
	}
	return promoted
}

func specializeGenericValue(val Value, typeArgs []string, env *Environment) (Value, error) {
	parseArgType := func(s string) types.Type {
		if env != nil {
			if t, err := parseTypeAnnotInEnv(s, env); err == nil && t != nil {
				return t
			}
		}
		if cl, ok := val.(*Closure); ok && cl.Env != nil && cl.Env != env {
			if t, err := parseTypeAnnotInEnv(s, cl.Env); err == nil && t != nil {
				return t
			}
		}
		return types.TypeUnknown
	}

	var selfTypeName string
	if env != nil {
		if selfVal, found := env.Get("self"); found && selfVal != nil {
			forcedSelf := Force(selfVal)
			selfTypeName = typeNameOf(forcedSelf)
			if si, ok := forcedSelf.(*StructInstance); ok && len(si.TypeArgs) > 0 {
				selfTypeName = fmt.Sprintf("%s[%s]", si.Def.Name, strings.Join(si.TypeArgs, ", "))
			}
			if selfTypeName != "" && selfTypeName != "Unknown" && len(typeArgs) > 0 {
				resolvedArgs := make([]string, len(typeArgs))
				for i, a := range typeArgs {
					resolvedArgs[i] = substituteTypeString(a, map[string]string{"Self": selfTypeName})
				}
				typeArgs = resolvedArgs
			}
		}
		// Type arguments may refer to type parameters of the enclosing generic
		// function or struct (e.g. inner[T](x) inside def outer[T]).
		if len(typeArgs) > 0 && env.hasTypeArgs() {
			resolvedArgs := make([]string, len(typeArgs))
			for i, a := range typeArgs {
				resolvedArgs[i] = env.substituteTypeParams(a)
			}
			typeArgs = resolvedArgs
		}
	}

	switch v := val.(type) {
	case *StructDefValue:
		newDef := *v
		if v.Origin != nil {
			newDef.Origin = v.Origin
		} else {
			newDef.Origin = v
		}
		fullArgs := make([]string, len(v.TypeParams))
		strBindings := make(map[string]string)
		strBindings["Self"] = v.Name
		for i, tp := range v.TypeParams {
			if i < len(typeArgs) {
				fullArgs[i] = typeArgs[i]
			} else if tp.Default != "" {
				fullArgs[i] = substituteTypeString(tp.Default, strBindings)
			} else {
				fullArgs[i] = "Unknown"
			}
			strBindings[tp.Name] = fullArgs[i]
		}
		newDef.TypeArgs = fullArgs
		if v.StructType != nil {
			if st, ok := v.StructType.(*types.StructType); ok && len(st.TypeParams) > 0 {
				argTypes := make([]types.Type, len(fullArgs))
				bindings := make(map[string]types.Type)
				for i, argStr := range fullArgs {
					argT := parseArgType(argStr)
					argTypes[i] = argT
					if i < len(st.TypeParams) {
						bindings[st.TypeParams[i].Name] = argT
					}
				}
				if len(argTypes) == len(st.TypeParams) {
					newDef.StructType = types.InstantiateStruct(st, argTypes)
				} else {
					newDef.StructType = types.Substitute(st, bindings)
				}
			}
		}
		return &newDef, nil

	case *Closure:
		newClosure := *v
		fullArgs := make([]string, len(v.TypeParams))
		strBindings := make(map[string]string)
		closureSelfTypeName := selfTypeName
		if closureSelfTypeName == "" && v.Env != nil {
			if selfVal, found := v.Env.Get("self"); found && selfVal != nil {
				forcedSelf := Force(selfVal)
				closureSelfTypeName = typeNameOf(forcedSelf)
				if si, ok := forcedSelf.(*StructInstance); ok && len(si.TypeArgs) > 0 {
					closureSelfTypeName = fmt.Sprintf("%s[%s]", si.Def.Name, strings.Join(si.TypeArgs, ", "))
				}
			}
		}
		if closureSelfTypeName != "" && closureSelfTypeName != "Unknown" {
			strBindings["Self"] = closureSelfTypeName
		}
		for i, tp := range v.TypeParams {
			if i < len(typeArgs) {
				fullArgs[i] = typeArgs[i]
			} else if tp.Default != "" {
				fullArgs[i] = substituteTypeString(tp.Default, strBindings)
			} else {
				fullArgs[i] = "Unknown"
			}
			strBindings[tp.Name] = fullArgs[i]
		}
		newClosure.TypeArgs = fullArgs
		if v.FuncType != nil {
			if ft, ok := v.FuncType.(*types.FuncType); ok && len(ft.TypeParams) > 0 {
				argTypes := make([]types.Type, len(fullArgs))
				bindings := make(map[string]types.Type)
				for i, argStr := range fullArgs {
					argT := parseArgType(argStr)
					argTypes[i] = argT
					if i < len(ft.TypeParams) {
						bindings[ft.TypeParams[i].Name] = argT
					}
				}
				if len(bindings) > 0 {
					instFn := types.Substitute(ft, bindings)
					if ifn, ok := instFn.(*types.FuncType); ok {
						if len(fullArgs) == len(ft.TypeParams) {
							ifn.TypeParams = nil
							ifn.TypeArgs = argTypes
						}
						newClosure.FuncType = ifn
					}
				}
			}
		}
		return &newClosure, nil

	case *InterfaceDefValue:
		strBindings := make(map[string]string)
		if selfTypeName != "" && selfTypeName != "Unknown" {
			strBindings["Self"] = selfTypeName
		}
		return substituteInterfaceDef(v, typeArgs, strBindings), nil

	case *BuiltinFunc:
		if v.TypeDef != nil {
			specTypeDef, err := specializeGenericValue(v.TypeDef, typeArgs, env)
			if err != nil {
				return nil, err
			}
			newBf := *v
			newBf.TypeDef = specTypeDef
			return &newBf, nil
		}
		return val, nil

	default:
		return val, nil
	}
}

func parseGenericTypeAnnot(annot string) (string, []string, bool) {
	annot = strings.TrimSpace(annot)
	if !strings.HasSuffix(annot, "]") {
		return annot, nil, false
	}
	depth := 0
	pDepth := 0
	brDepth := 0
	bracketIdx := -1
	runes := []rune(annot)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '/' {
			nextIdx := ast.SkipRegexInTypeAnnot(runes, i)
			if nextIdx > i {
				i = nextIdx - 1
				continue
			}
		}
		if r == '(' {
			pDepth++
		} else if r == ')' {
			pDepth--
		} else if r == '{' {
			brDepth++
		} else if r == '}' {
			brDepth--
		} else if pDepth == 0 && brDepth == 0 {
			if r == '[' {
				if depth == 0 {
					bracketIdx = i
				}
				depth++
			} else if r == ']' {
				depth--
				if depth == 0 && i < len(runes)-1 {
					bracketIdx = -1
				}
			}
		}
	}
	if bracketIdx <= 0 || depth != 0 || pDepth != 0 || brDepth != 0 {
		return annot, nil, false
	}
	base := strings.TrimSpace(string(runes[:bracketIdx]))
	baseCheck := strings.ReplaceAll(base, "::", "")
	if strings.ContainsAny(baseCheck, "->()[]{}:|, \t\n") {
		return annot, nil, false
	}
	inner := strings.TrimSpace(string(runes[bracketIdx+1 : len(runes)-1]))
	if inner == "" {
		return annot, nil, false
	}
	args := splitTopLevelCommas(inner)
	return base, args, true
}

func substituteInterfaceDef(iface *InterfaceDefValue, typeArgs []string, initialMap ...map[string]string) *InterfaceDefValue {
	substMap := make(map[string]string)
	if len(initialMap) > 0 && initialMap[0] != nil {
		for k, v := range initialMap[0] {
			substMap[k] = v
		}
	}
	fullArgs := make([]string, len(iface.TypeParams))
	for i, tp := range iface.TypeParams {
		if i < len(typeArgs) {
			fullArgs[i] = typeArgs[i]
		} else if tp.Default != "" {
			fullArgs[i] = substituteTypeString(tp.Default, substMap)
		}
		if fullArgs[i] != "" {
			substMap[tp.Name] = fullArgs[i]
		}
	}
	var newEmbedded []string
	for _, emb := range iface.Embedded {
		newEmbedded = append(newEmbedded, substituteTypeString(emb, substMap))
	}
	res := &InterfaceDefValue{
		Name:       iface.Name,
		ModuleName: iface.ModuleName,
		TypeParams: iface.TypeParams,
		TypeArgs:   fullArgs,
		Embedded:   newEmbedded,
		Methods:    make(map[string]ast.MethodSig),
	}
	for mName, sig := range iface.Methods {
		newSig := sig
		newSig.ReturnType = substituteTypeString(sig.ReturnType, substMap)
		newParams := make([]ast.FuncParam, len(sig.Params))
		for i, p := range sig.Params {
			newP := p
			newP.TypeAnnot = substituteTypeString(p.TypeAnnot, substMap)
			newParams[i] = newP
		}
		newSig.Params = newParams
		res.Methods[mName] = newSig
	}
	return res
}

func isIdentStart(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_'
}

func isIdentPart(r rune) bool {
	return isIdentStart(r) || (r >= '0' && r <= '9')
}

func substituteTypeString(annot string, substMap map[string]string) string {
	if annot == "" || len(substMap) == 0 {
		return annot
	}
	var b strings.Builder
	runes := []rune(annot)
	for i := 0; i < len(runes); {
		if isIdentStart(runes[i]) {
			start := i
			for i < len(runes) && isIdentPart(runes[i]) {
				i++
			}
			word := string(runes[start:i])
			if repl, ok := substMap[word]; ok {
				b.WriteString(repl)
			} else {
				b.WriteString(word)
			}
		} else {
			b.WriteRune(runes[i])
			i++
		}
	}
	return b.String()
}

// selfTypeNameInEnv returns the type name of the receiver bound to self in
// env (e.g. "Box[Int]"), or "" if there is none.
func selfTypeNameInEnv(env *Environment) string {
	if env == nil {
		return ""
	}
	selfVal, found := env.Get("self")
	if !found || selfVal == nil {
		return ""
	}
	forcedSelf := Force(selfVal)
	name := typeNameOf(forcedSelf)
	if si, ok := forcedSelf.(*StructInstance); ok && len(si.TypeArgs) > 0 {
		name = fmt.Sprintf("%s[%s]", si.Def.Name, strings.Join(si.TypeArgs, ", "))
	}
	if name == "Unknown" {
		return ""
	}
	return name
}

// typeParamBindings pairs typeParams with their runtime type arguments:
// args[i] when given, otherwise the parameter's default (with earlier
// parameters and Self substituted), otherwise "Unknown", the same fallback
// the type checker uses for a type argument it cannot infer.
func typeParamBindings(typeParams []ast.TypeParam, args []string, env *Environment) map[string]string {
	res := make(map[string]string, len(typeParams))
	strBindings := make(map[string]string, len(typeParams)+1)
	if selfName := selfTypeNameInEnv(env); selfName != "" {
		strBindings["Self"] = selfName
	}
	for i, tp := range typeParams {
		arg := ""
		if i < len(args) {
			arg = strings.TrimSpace(args[i])
		}
		if arg == "" {
			if tp.Default != "" {
				arg = substituteTypeString(tp.Default, strBindings)
			} else {
				arg = "Unknown"
			}
		}
		strBindings[tp.Name] = arg
		res[tp.Name] = arg
	}
	return res
}

// substituteTypeParams replaces the type parameters bound in env occurring in
// the type annotation annot with their runtime type arguments. Regex literals
// and module-qualified names are left untouched. A type argument with a
// top-level union or function arrow is parenthesized when it replaces part of
// a larger annotation.
func (env *Environment) substituteTypeParams(annot string) string {
	if env == nil || annot == "" || !env.hasTypeArgs() {
		return annot
	}
	if arg, ok := env.lookupTypeArg(strings.TrimSpace(annot)); ok {
		return arg
	}
	runes := []rune(annot)
	var b strings.Builder
	changed := false
	for i := 0; i < len(runes); {
		r := runes[i]
		if r == '/' {
			if next := ast.SkipRegexInTypeAnnot(runes, i); next > i {
				b.WriteString(string(runes[i:next]))
				i = next
				continue
			}
		}
		if !isIdentStart(r) {
			b.WriteRune(r)
			i++
			continue
		}
		start := i
		for i < len(runes) && isIdentPart(runes[i]) {
			i++
		}
		word := string(runes[start:i])
		qualified := (start >= 2 && runes[start-1] == ':' && runes[start-2] == ':') ||
			(i+1 < len(runes) && runes[i] == ':' && runes[i+1] == ':')
		if !qualified {
			if arg, ok := env.lookupTypeArg(word); ok {
				if hasTopLevelUnionOrArrow(arg) {
					arg = "(" + arg + ")"
				}
				b.WriteString(arg)
				changed = true
				continue
			}
		}
		b.WriteString(word)
	}
	if !changed {
		return annot
	}
	return b.String()
}

// hasTopLevelUnionOrArrow reports whether the type annotation contains a '|'
// or '->' outside of parentheses, brackets, braces and regex literals.
func hasTopLevelUnionOrArrow(annot string) bool {
	runes := []rune(annot)
	depth := 0
	for i := 0; i < len(runes); i++ {
		switch r := runes[i]; r {
		case '/':
			if next := ast.SkipRegexInTypeAnnot(runes, i); next > i {
				i = next - 1
			}
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case '|':
			if depth == 0 {
				return true
			}
		case '-':
			if depth == 0 && i+1 < len(runes) && runes[i+1] == '>' {
				return true
			}
		}
	}
	return false
}

// inferredCallTypeArgs returns the type arguments the type checker inferred
// for call, a call of a generic function written without explicit type
// arguments, as type annotation strings. Type parameters and Self occurring
// in them are resolved against env; whatever stays unresolved becomes
// "Unknown". It returns nil when no inferred type arguments are recorded.
func (env *Environment) inferredCallTypeArgs(call ast.Expr, n int) []string {
	if env == nil || env.Inferencer == nil {
		return nil
	}
	inf, ok := env.Inferencer.(*types.Inferencer)
	if !ok || inf.CallTypeArgs == nil {
		return nil
	}
	staticArgs, ok := inf.CallTypeArgs[call]
	if !ok || len(staticArgs) != n {
		return nil
	}
	res := make([]string, n)
	for i, t := range staticArgs {
		if t != nil && types.ContainsSelfOrParam(t) {
			t = resolveTypeParamFromEnv(t, env, inf)
		}
		if t == nil || t == types.TypeUnknown || types.ContainsSelfOrParam(t) {
			res[i] = "Unknown"
		} else {
			res[i] = t.String()
		}
	}
	return res
}

func (ev *Evaluator) ensureStdlibLoader(cat *elab.Catalog) {
	if ev.fileModuleLoader != nil || ev.builtinsEnv.Loader != nil || ev.globalEnv.Loader != nil {
		return
	}
	ev.stdlibLoader = NewStdlibModuleLoader()
	ev.stdlibLoader.SetParentEnv(ev.builtinsEnv)
	if cat != nil {
		ev.stdlibLoader.setTypeCatalog(cat)
	}
	ev.builtinsEnv.Loader = ev.stdlibLoader.Load
	ev.globalEnv.Loader = ev.stdlibLoader.Load
}

// EvalCheckedProgram evaluates a single, successfully checked AST. The caller
// must enable type evidence before inference and must not mutate the AST or
// inference snapshot afterward. Use a fresh evaluator and module loader.
// Registry and module elaboration are managed here, not by the caller.
func (ev *Evaluator) EvalCheckedProgram(prog *ast.Program, inf *types.Inferencer) (Value, error) {
	if !inf.CheckedProgram(prog) {
		return nil, fmt.Errorf("checked evaluation requires a successful inference snapshot of this program with type evidence enabled")
	}
	if ev.checkedRun || ev.inferencer != nil || (ev.fileModuleLoader != nil && len(ev.fileModuleLoader.cache) != 0) {
		return nil, fmt.Errorf("checked evaluation requires a fresh evaluator and module loader")
	}
	cat := elab.NewCatalog()
	ev.SetInferencer(inf)
	ev.setElaboration(cat.Elaborate(inf))
	if ev.fileModuleLoader != nil {
		ev.fileModuleLoader.setTypeCatalog(cat)
	} else {
		ev.ensureStdlibLoader(cat)
	}
	ev.checkedRun = true
	return ev.evalProgram(prog)
}

// EvalProgram retains the unchecked evaluation contract, including best-effort
// internal inference. A checked evaluator is a separate single-program session.
func (ev *Evaluator) EvalProgram(prog *ast.Program) (Value, error) {
	if ev.checkedRun {
		return nil, fmt.Errorf("checked evaluator cannot be reused")
	}
	return ev.evalProgram(prog)
}

func (ev *Evaluator) evalProgram(prog *ast.Program) (val Value, err error) {
	if prog != nil && prog.Filename != "" {
		if ev.globalEnv != nil {
			ev.globalEnv.Filename = prog.Filename
		}
		if ev.builtinsEnv != nil {
			ev.builtinsEnv.Filename = prog.Filename
		}
	}
	ev.ensureStdlibLoader(nil)
	if ev.inferencer == nil {
		inf := types.NewInferencer()
		inf.UseLegacyEvaluation()
		if ev.fileModuleLoader != nil {
			tl := types.NewFileModuleLoader(ev.fileModuleLoader.baseDir)
			tl.UseLegacyEvaluation()
			inf.SetModuleLoader(tl.Load)
		} else {
			tl := types.NewStdlibModuleLoader()
			tl.UseLegacyEvaluation()
			inf.SetModuleLoader(tl.Load)
		}
		_ = inf.InferProgram(prog)
		ev.SetInferencer(inf)
	}
	if ev.ctrl != nil {
		ev.ctrl.resetForRun()
	}
	stopSignals := ev.startSignalWatcher()
	defer func() {
		stopSignals()
		ev.cleanupTerminal(true)
	}()
	defer func() {
		if r := recover(); r != nil {
			if exitErr, ok := r.(*ExitError); ok {
				// Normal termination via exit() or top-level return: flush all bufio writers
				flushErr := ev.globalEnv.FlushAllBufioWriters()
				if flushErr != nil {
					ev.globalEnv.ResetBufioWritersOnError()
					if exitErr.Code == 0 {
						err = flushErr
						return
					}
				}
				err = exitErr
				return
			}
			ev.globalEnv.ResetBufioWritersOnError()
			if retSig, ok := r.(*ReturnSignal); ok {
				err = FormatRuntimeError(retSig.Filename, retSig.Pos, fmt.Errorf("return outside of function"))
				return
			}
			if brkSig, ok := r.(*BreakSignal); ok {
				err = FormatRuntimeError(brkSig.Filename, brkSig.Pos, fmt.Errorf("break outside of closure"))
				return
			}
			// Runtime error (panic): A3: do NOT flush on runtime error
			rawMsg := fmt.Sprintf("%v", r)
			const thunkPrefix = "runtime error in thunk: "
			if strings.HasPrefix(rawMsg, thunkPrefix) {
				rawMsg = strings.TrimPrefix(rawMsg, thunkPrefix)
			}
			err = fmt.Errorf("%s", rawMsg)
			return
		}
		// Normal completion without panic/exit
		if err == nil {
			if flushErr := ev.globalEnv.FlushAllBufioWriters(); flushErr != nil {
				ev.globalEnv.ResetBufioWritersOnError()
				err = flushErr
			}
		} else {
			ev.globalEnv.ResetBufioWritersOnError()
		}
	}()

	var lastVal Value = &TupleValue{Elements: []Value{}}
	for _, stmt := range prog.Body {
		v, e := ev.globalEnv.evalStmt(stmt)
		if e != nil {
			return nil, FormatRuntimeError(ev.globalEnv.Filename, stmt.Pos(), e)
		}
		if v != nil {
			lastVal = v
		}
	}
	return lastVal, nil
}

func (env *Environment) isForceDemand(expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	switch expr.(type) {
	case *ast.ForceExpr:
		return true
	}
	return containsImmediateElseExpr(expr)
}

func containsImmediateElseExpr(expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	switch e := expr.(type) {
	case *ast.ElseExpr:
		return true
	case *ast.ForceExpr:
		return containsImmediateElseExpr(e.Expr)
	case *ast.MemberAccessExpr:
		return containsImmediateElseExpr(e.Target)
	case *ast.SafeMemberAccessExpr:
		return containsImmediateElseExpr(e.Target)
	case *ast.NamedArgExpr:
		return containsImmediateElseExpr(e.Value)
	case *ast.TupleLit:
		for _, el := range e.Elements {
			if containsImmediateElseExpr(el) {
				return true
			}
		}
		return false
	case *ast.SpreadExpr:
		return containsImmediateElseExpr(e.Expr)
	case *ast.DictLit:
		for _, entry := range e.Entries {
			if containsImmediateElseExpr(entry.Key) || containsImmediateElseExpr(entry.Value) {
				return true
			}
		}
		return false
	case *ast.IndexExpr:
		return containsImmediateElseExpr(e.Target) || containsImmediateElseExpr(e.Index)
	case *ast.SafeIndexExpr:
		return containsImmediateElseExpr(e.Target) || containsImmediateElseExpr(e.Index)
	case *ast.TypeInstExpr:
		return containsImmediateElseExpr(e.Target)
	case *ast.BinaryExpr:
		return containsImmediateElseExpr(e.Left) || containsImmediateElseExpr(e.Right)
	case *ast.CoalesceExpr:
		return containsImmediateElseExpr(e.Left) || containsImmediateElseExpr(e.Right)
	case *ast.UnaryExpr:
		return containsImmediateElseExpr(e.Expr)
	case *ast.TernaryExpr:
		return containsImmediateElseExpr(e.Cond) || containsImmediateElseExpr(e.Then) || containsImmediateElseExpr(e.Else)
	case *ast.IsExpr:
		return containsImmediateElseExpr(e.Expr)
	case *ast.MatchExpr:
		if containsImmediateElseExpr(e.Target) {
			return true
		}
		for _, mc := range e.Cases {
			if stmtsContainImmediateElseExpr(mc.Body) {
				return true
			}
		}
		return false
	case *ast.CallExpr:
		if containsImmediateElseExpr(e.Callee) {
			return true
		}
		for _, a := range e.Args {
			if containsImmediateElseExpr(a) {
				return true
			}
		}
		return false
	case *ast.SafeCallExpr:
		if containsImmediateElseExpr(e.Callee) {
			return true
		}
		for _, a := range e.Args {
			if containsImmediateElseExpr(a) {
				return true
			}
		}
		return false
	case *ast.OptionalChainExpr:
		return containsImmediateElseExpr(e.Expr)
	case *ast.LambdaExpr, *ast.BlockLiteral:
		// Closure boundaries defer execution until invoked.
		return false
	default:
		return false
	}
}

func stmtsContainImmediateElseExpr(stmts []ast.Stmt) bool {
	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case *ast.VarDecl:
			if containsImmediateElseExpr(s.Value) {
				return true
			}
		case *ast.UnpackDecl:
			if containsImmediateElseExpr(s.Value) {
				return true
			}
		case *ast.MemberAssignStmt:
			if containsImmediateElseExpr(s.Target) || containsImmediateElseExpr(s.Value) {
				return true
			}
		case *ast.ReturnStmt:
			if containsImmediateElseExpr(s.Value) {
				return true
			}
		case *ast.BreakStmt:
			if containsImmediateElseExpr(s.Value) {
				return true
			}
		case *ast.ExprStmt:
			if containsImmediateElseExpr(s.Value) {
				return true
			}
		case *ast.IfStmt:
			if containsImmediateElseExpr(s.Cond) || stmtsContainImmediateElseExpr(s.ThenBody) || stmtsContainImmediateElseExpr(s.ElseBody) {
				return true
			}
		case *ast.ForStmt:
			if containsImmediateElseExpr(s.Cond) || stmtsContainImmediateElseExpr(s.Body) {
				return true
			}
		}
	}
	return false
}

func evalLiteral(expr ast.Expr) (Value, bool) {
	if expr == nil {
		return nil, false
	}
	switch lit := expr.(type) {
	case *ast.IntLit:
		if lit.BigValue != nil {
			return NewIntValueFromBig(lit.BigValue), true
		}
		return NewIntValue(lit.Value), true
	case *ast.FloatLit:
		return FloatValue(lit.Value), true
	case *ast.StringLit:
		return StringValue(lit.Value), true
	case *ast.BoolLit:
		return BoolValue(lit.Value), true
	case *ast.NilLit:
		return NilValue{}, true
	case *ast.RegexLit:
		rv, err := CompileRegex(lit.Pattern, lit.Flags)
		if err != nil {
			return nil, false
		}
		return rv, true
	case *ast.UnaryExpr:
		if lit.Op == "-" {
			if intLit, ok := lit.Expr.(*ast.IntLit); ok {
				if intLit.BigValue != nil {
					neg := new(big.Int).Neg(intLit.BigValue)
					return NewIntValueFromBig(neg), true
				}
				if intLit.Value == math.MinInt64 {
					neg := new(big.Int).Neg(big.NewInt(math.MinInt64))
					return NewIntValueFromBig(neg), true
				}
				return NewIntValue(-intLit.Value), true
			}
			if floatLit, ok := lit.Expr.(*ast.FloatLit); ok {
				return FloatValue(-floatLit.Value), true
			}
		}
		return nil, false
	default:
		return nil, false
	}
}

func (env *Environment) newThunk(expr ast.Expr) *Thunk {
	thunk := newCapturedThunk(expr, env)
	if expr != nil && env != nil && env.Inferencer != nil {
		if inf, ok := env.Inferencer.(*types.Inferencer); ok && inf.ExprTypes != nil {
			if t, ok := inf.ExprTypes[expr]; ok {
				if env.hasTypeArgs() && types.ContainsSelfOrParam(t) {
					// Static types in a generic body mention its type
					// parameters; resolve them with this call's type arguments.
					t = resolveTypeParamFromEnv(t, env, inf)
				}
				thunk.InferredType = t
			}
		}
	}
	return thunk
}

func (env *Environment) evalLazyOrForcedExpr(expr ast.Expr) Value {
	if env.isForceDemand(expr) {
		return env.forceExpr(expr)
	}
	if lit, ok := evalLiteral(expr); ok {
		return lit
	}
	return env.newThunk(expr)
}

func isTypeDefRuntimeValue(v Value) bool {
	if ev, evaluated := PeekEvaluated(v); evaluated {
		v = ev
	}
	switch c := v.(type) {
	case *StructDefValue, *InterfaceDefValue:
		return true
	case *BuiltinFunc:
		return c.TypeDef != nil
	default:
		return false
	}
}

func isGenericRuntimeCallee(v Value) bool {
	switch c := v.(type) {
	case *StructDefValue:
		return len(c.TypeParams) > 0
	case *Closure:
		return len(c.TypeParams) > 0
	case *InterfaceDefValue:
		return len(c.TypeParams) > 0
	case *BuiltinFunc:
		return true
	default:
		return false
	}
}

// evalCallee evaluates the callee of a CallExpr. When the callee is a bare
// identifier (or explicit generic type application on one) bound in a receiver
// field scope to a non-callable field, resolution continues past field scopes to
// an enclosing function, generic function, builtin, or struct definition.
func (env *Environment) evalCallee(callee ast.Expr) (Value, error) {
	switch e := callee.(type) {
	case *ast.Identifier:
		return env.evalIdentCallee(e)
	case *ast.IndexExpr:
		if v, handled, err := env.evalIndexCallee(e); err != nil {
			return nil, err
		} else if handled {
			return v, nil
		}
	case *ast.TypeInstExpr:
		if v, handled, err := env.evalTypeInstCallee(e); err != nil {
			return nil, err
		} else if handled {
			return v, nil
		}
	}
	return Force(NewThunk(callee, env)), nil
}

// fieldMayBeCallable reports whether a receiver field binding must be kept as
// the call target rather than resolved past field scopes. Static field types
// are inspected first so unused non-callable fields stay lazy; untyped fields
// are forced at runtime.
func fieldMayBeCallable(scope *Environment, name string, v Value) bool {
	if ft, hasType := fieldDeclaredType(scope, name); hasType && ft != types.TypeUnknown {
		return isStaticallyCallableType(ft)
	}
	if ev, evaluated := PeekEvaluated(v); evaluated {
		return isCallableRuntimeValue(ev)
	}
	return isCallableRuntimeValue(Force(v))
}

func (env *Environment) evalIdentCallee(id *ast.Identifier) (Value, error) {
	v, scope, found := env.getWithScope(id.Name)
	if !found {
		return nil, fmt.Errorf("undefined identifier: %s", id.Name)
	}
	if !scope.isFieldScope {
		return Force(v), nil
	}
	if env != nil && env.Inferencer != nil {
		if inf, ok := env.Inferencer.(*types.Inferencer); ok && inf.SkipFieldScope != nil && inf.SkipFieldScope[id] {
			if outer, ok := env.calleeBeyondFields(id.Name); ok {
				return outer, nil
			}
			return Force(v), nil
		}
	}
	if fieldMayBeCallable(scope, id.Name, v) {
		// Fields typed or evaluated as callable (including unions like `(() -> Void) | Nil`)
		// never fall back to an outer function if nil or non-function at runtime.
		return Force(v), nil
	}
	if outer, ok := env.calleeBeyondFields(id.Name); ok {
		return outer, nil
	}
	return Force(v), nil
}

func (env *Environment) evalIndexCallee(e *ast.IndexExpr) (Value, bool, error) {
	targetId, ok := e.Target.(*ast.Identifier)
	if !ok || e.TypeArg == "" {
		return nil, false, nil
	}
	v, scope, found := env.getWithScope(targetId.Name)
	if !found || !scope.isFieldScope {
		return nil, false, nil
	}
	if env != nil && env.Inferencer != nil {
		if inf, ok := env.Inferencer.(*types.Inferencer); ok && inf.TypeAppExprs != nil && inf.TypeAppExprs[e] {
			if outer, ok := env.calleeBeyondFields(targetId.Name); ok {
				spec, err := specializeGenericValue(outer, []string{e.TypeArg}, env)
				return spec, true, err
			}
			return nil, false, nil
		}
	}
	if fieldMayBeCallable(scope, targetId.Name, v) {
		return nil, false, nil
	}
	if idxId, isId := e.Index.(*ast.Identifier); isId {
		if rtVal, isVar := env.Get(idxId.Name); isVar && !isTypeDefRuntimeValue(rtVal) {
			return nil, false, nil
		}
	}
	resolvedArg := env.substituteTypeParams(e.TypeArg)
	parsedT, err := parseTypeAnnotInEnv(resolvedArg, env)
	if err != nil || (parsedT == types.TypeUnknown && strings.TrimSpace(resolvedArg) != "Unknown") {
		return nil, false, nil
	}
	outer, ok := env.calleeBeyondFields(targetId.Name)
	if !ok || !isGenericRuntimeCallee(outer) {
		return nil, false, nil
	}
	spec, err := specializeGenericValue(outer, []string{e.TypeArg}, env)
	return spec, true, err
}

func (env *Environment) evalTypeInstCallee(e *ast.TypeInstExpr) (Value, bool, error) {
	targetId, ok := e.Target.(*ast.Identifier)
	if !ok {
		return nil, false, nil
	}
	v, scope, found := env.getWithScope(targetId.Name)
	if !found || !scope.isFieldScope {
		return nil, false, nil
	}
	if env != nil && env.Inferencer != nil {
		if inf, ok := env.Inferencer.(*types.Inferencer); ok && inf.SkipFieldScope != nil && inf.SkipFieldScope[targetId] {
			if outer, ok := env.calleeBeyondFields(targetId.Name); ok {
				spec, err := specializeGenericValue(outer, e.TypeArgs, env)
				return spec, true, err
			}
			return nil, false, nil
		}
	}
	if fieldMayBeCallable(scope, targetId.Name, v) {
		return nil, false, nil
	}
	outer, ok := env.calleeBeyondFields(targetId.Name)
	if !ok {
		return nil, false, nil
	}
	spec, err := specializeGenericValue(outer, e.TypeArgs, env)
	return spec, true, err
}

func (env *Environment) evalStmt(stmt ast.Stmt) (Value, error) {
	env.ctrl.checkAbort()
	switch s := stmt.(type) {
	case *ast.VarDecl:
		if _, ok := env.store[s.Name]; ok {
			// Reassignment evaluates the RHS before replacing the current binding.
			// Capturing the bindings referenced by the RHS does not snapshot
			// a def function's defining environment. Deferring the RHS could
			// expose later rebindings or re-enter the new thunk.
			newVal := env.forceExpr(s.Value)
			env.store[s.Name] = newVal
			return nil, nil
		}
		// If RHS is a regex literal, validate and compile immediately so invalid regex raises error
		if rlit, ok := s.Value.(*ast.RegexLit); ok {
			rv, err := CompileRegex(rlit.Pattern, rlit.Flags)
			if err != nil {
				return nil, err
			}
			env.Set(s.Name, rv)
			return nil, nil
		}
		// If RHS is a constant literal, evaluate immediately without lazy thunk!
		if val, ok := evalLiteral(s.Value); ok {
			env.Set(s.Name, val)
			return nil, nil
		}
		// If RHS is a force demand point, force immediately instead of creating lazy thunk!
		if env.isForceDemand(s.Value) {
			val := env.forceExpr(s.Value)
			env.Set(s.Name, val)
			return nil, nil
		}
		// Wrap RHS in lazy Thunk!
		thunk := env.newThunk(s.Value)
		env.Set(s.Name, thunk)
		return nil, nil

	case *ast.UnpackDecl:
		val := Force(NewThunk(s.Value, env))
		tVal, ok := val.(*TupleValue)
		if !ok {
			return nil, fmt.Errorf("cannot unpack non-tuple value: %v", val)
		}
		reqCount := len(s.Pattern.Elements)
		if s.Pattern.RestName != "" {
			if !tVal.IsVariadic && len(tVal.Elements) < reqCount {
				return nil, fmt.Errorf("not enough elements to unpack into tuple pattern: got %d, need at least %d", len(tVal.Elements), reqCount)
			}
		} else {
			if tVal.IsVariadic {
				return nil, fmt.Errorf("cannot unpack infinite tuple into fixed-length pattern")
			}
			if len(tVal.Elements) != reqCount {
				return nil, fmt.Errorf("element count mismatch in unpack: expected %d, got %d", reqCount, len(tVal.Elements))
			}
		}
		for i, name := range s.Pattern.Elements {
			if name != "_" {
				if i < len(tVal.Elements) {
					env.Set(name, tVal.Elements[i])
				} else if tVal.IsVariadic && len(tVal.Elements) > 0 {
					env.Set(name, tVal.Elements[len(tVal.Elements)-1])
				} else {
					env.Set(name, &TupleValue{Elements: []Value{}})
				}
			}
		}
		if s.Pattern.RestName != "" && s.Pattern.RestName != "_" {
			var restElements []Value
			if reqCount < len(tVal.Elements) {
				restElements = tVal.Elements[reqCount:]
			}
			env.Set(s.Pattern.RestName, &TupleValue{Elements: restElements, IsVariadic: tVal.IsVariadic})
		}
		return nil, nil

	case *ast.FuncDef:
		closure := &Closure{
			typeParamsRep: env.typeInfo().FuncParams(s),
			TypeParams:    s.TypeParams,
			Params:        s.Params,
			BlockParam:    s.BlockParam,
			Body:          s.Body,
			Env:           env,
			IsFuncDef:     true,
		}
		if env != nil && env.Inferencer != nil {
			if inf, ok := env.Inferencer.(*types.Inferencer); ok {
				if inf.StmtTypes != nil {
					if fnType, ok := inf.StmtTypes[s]; ok {
						if ft, isFT := fnType.(*types.FuncType); isFT {
							closure.FuncType = ft
						}
					}
				}
				if closure.FuncType == nil {
					if fnType, ok := inf.Scope().Lookup(s.Name); ok {
						if ft, isFT := fnType.(*types.FuncType); isFT {
							closure.FuncType = ft
						}
					}
				}
			}
		}
		env.Set(s.Name, closure)
		return nil, nil

	case *ast.StructDef:
		sDef := &StructDefValue{
			declRep:         env.typeInfo().Identity(s),
			registry:        env.typeInfo().Registry(),
			typeParamsRep:   env.typeInfo().Params(s.TypeParams),
			Name:            s.Name,
			TypeParams:      s.TypeParams,
			FieldOrder:      make([]string, 0),
			FieldDefaults:   make(map[string]ast.Expr),
			FieldTypes:      make(map[string]string),
			EmbeddedNames:   make([]string, 0),
			DirectFields:    make(map[string]bool),
			AmbiguousFields: make(map[string]bool),
			Methods:         make(map[string]*ast.FuncDef),
			AllMethods:      make(map[string][]*ast.FuncDef),
			Env:             env,
		}

		embSeen := make(map[string]bool)
		for _, f := range s.Fields {
			if f.IsEmbedded {
				if embSeen[f.Name] {
					sDef.AmbiguousFields[f.Name] = true
				}
				embSeen[f.Name] = true
				embName := f.TypeAnnot
				if embName == "" {
					embName = f.Name
				}
				sDef.EmbeddedNames = append(sDef.EmbeddedNames, embName)
				sDef.FieldOrder = append(sDef.FieldOrder, f.Name)
			} else {
				sDef.DirectFields[f.Name] = true
				sDef.FieldOrder = append(sDef.FieldOrder, f.Name)
				if f.TypeAnnot != "" {
					sDef.FieldTypes[f.Name] = f.TypeAnnot
				}
				if f.DefaultValue != nil {
					sDef.FieldDefaults[f.Name] = f.DefaultValue
				}
			}
		}

		for _, m := range s.Methods {
			sDef.Methods[m.Name] = m
			sDef.AllMethods[m.Name] = append(sDef.AllMethods[m.Name], m)
		}

		if env != nil && env.Inferencer != nil {
			if inf, ok := env.Inferencer.(*types.Inferencer); ok {
				if inf.StmtTypes != nil {
					if st, ok := inf.StmtTypes[s]; ok {
						if structT, isST := st.(*types.StructType); isST {
							sDef.StructType = structT
						}
					}
				}
				if sDef.StructType == nil {
					if st, ok := inf.Scope().Lookup(s.Name); ok {
						if structT, isST := st.(*types.StructType); isST {
							sDef.StructType = structT
						}
					}
				}
			}
		}

		env.Set(s.Name, sDef)
		return nil, nil

	case *ast.InterfaceDef:
		iDef := &InterfaceDefValue{
			Name:       s.Name,
			TypeParams: s.TypeParams,
			Embedded:   s.Embedded,
			Methods:    make(map[string]ast.MethodSig),
		}
		for _, m := range s.Methods {
			iDef.Methods[m.Name] = m
		}
		env.Set(s.Name, iDef)
		return nil, nil

	case *ast.MemberAssignStmt:
		targetVal := Force(NewThunk(s.Target, env))
		si, ok := targetVal.(*StructInstance)
		if !ok {
			return nil, fmt.Errorf("cannot assign member '%s' on non-struct %s", s.Member, targetVal.String())
		}
		if si.initializing == nil {
			return nil, fmt.Errorf("cannot mutate field '%s' of immutable struct '%s'", s.Member, si.Def.Name)
		}
		found := false
		for _, fName := range si.Def.FieldOrder {
			if fName == s.Member {
				found = true
				break
			}
		}
		promotedFrom := ""
		if !found {
			if promotedFrom = env.promotedFrom(si.Def, s.Member); promotedFrom == "" {
				// An ambiguous name is reported as by a read
				if _, err := si.LookupMember(s.Member); err != nil && strings.HasPrefix(err.Error(), "ambiguous") {
					return nil, err
				}
				return nil, fmt.Errorf("struct '%s' has no field '%s'", si.Def.Name, s.Member)
			}
			// Before the value, which can refer to the promoted field
			syncEmbedded(si, promotedFrom)
			env.applyDeferred(si, promotedFrom)
		}
		val, err := env.evalExpr(s.Value)
		if err != nil {
			return nil, err
		}
		if promotedFrom != "" {
			return nil, env.assignPromoted(si, promotedFrom, s.Member, val)
		}
		si.Fields[s.Member] = val
		if si.Def != nil && len(si.Def.EmbeddedNames) > 0 {
			forced := Force(val)
			if embInst, ok := forced.(*StructInstance); ok {
				for _, embName := range si.Def.EmbeddedNames {
					lookupName := embName
					if base, _, isGen := parseGenericTypeAnnot(embName); isGen {
						lookupName = base
					}
					fName := lookupName
					if strings.Contains(fName, "::") {
						parts := strings.Split(fName, "::")
						fName = parts[len(parts)-1]
					}
					if s.Member == fName || s.Member == lookupName {
						si.Embedded[lookupName] = embInst
						si.Fields[lookupName] = embInst
						si.Fields[fName] = embInst
						break
					}
				}
			}
		}
		return nil, nil

	case *ast.ReturnStmt:
		var retVal Value = &TupleValue{Elements: []Value{}}
		if s.Value != nil {
			v, err := env.evalExpr(s.Value)
			if err != nil {
				return nil, err
			}
			retVal = v
		}

		if env.EnclosingFuncID == 0 {
			// Top-level return behaves like exit()
			code := 0
			forced := Force(retVal)
			switch v := forced.(type) {
			case *TupleValue:
				if len(v.Elements) == 0 && !v.IsVariadic {
					code = 0
				} else {
					return nil, fmt.Errorf("return at top level expects Int or Bool, got %v", forced)
				}
			case IntValue:
				if c, ok := v.ToInt(); ok {
					code = c
				} else {
					low := int(v.ToBig().Int64())
					if low != 0 {
						code = low
					} else {
						code = 1
					}
				}
			case BoolValue:
				if bool(v) {
					code = 0
				} else {
					code = 1
				}
			default:
				return nil, fmt.Errorf("return at top level expects Int or Bool, got %v", forced)
			}
			panic(&ExitError{Code: code})
		}

		panic(&ReturnSignal{
			FuncID:   env.EnclosingFuncID,
			Value:    retVal,
			Pos:      s.Pos(),
			Filename: env.Filename,
		})

	case *ast.BreakStmt:
		var brkVal Value = &TupleValue{Elements: []Value{}}
		if s.Value != nil {
			v, err := env.evalExpr(s.Value)
			if err != nil {
				return nil, err
			}
			brkVal = v
		}

		if env.ActiveLoopID != 0 {
			panic(&BreakSignal{
				LoopID:   env.ActiveLoopID,
				Value:    brkVal,
				Pos:      s.Pos(),
				Filename: env.Filename,
			})
		}
		if env.ActiveClosureID != 0 {
			panic(&BreakSignal{
				ClosureID: env.ActiveClosureID,
				Value:     brkVal,
				Pos:       s.Pos(),
				Filename:  env.Filename,
			})
		}
		return nil, FormatRuntimeError(env.Filename, s.Pos(), fmt.Errorf("break outside of closure or loop"))

	case *ast.ContinueStmt:
		if env.ActiveLoopID != 0 {
			panic(&ContinueSignal{
				LoopID:   env.ActiveLoopID,
				Pos:      s.Pos(),
				Filename: env.Filename,
			})
		}
		if env.ActiveClosureID != 0 {
			panic(&ContinueSignal{
				ClosureID: env.ActiveClosureID,
				Pos:       s.Pos(),
				Filename:  env.Filename,
			})
		}
		return nil, FormatRuntimeError(env.Filename, s.Pos(), fmt.Errorf("continue outside of loop"))

	case *ast.ForStmt:
		return env.evalForStmt(s)

	case *ast.IfStmt:
		condVal := Force(NewThunk(s.Cond, env))
		bVal, ok := condVal.(BoolValue)
		if !ok {
			return nil, fmt.Errorf("condition must be Bool, got %v", condVal)
		}
		if bool(bVal) {
			return env.evalBlock(s.ThenBody)
		} else if len(s.ElseBody) > 0 {
			return env.evalBlock(s.ElseBody)
		}
		return nil, nil

	case *ast.ExprStmt:
		val, err := env.evalExpr(s.Value)
		if err != nil {
			return nil, err
		}
		// If the statement is a bare identifier/member resolving to a function,
		// auto-invoke it with 0 arguments (e.g. bare 'puts' for newline).
		isCallableTarget := false
		switch s.Value.(type) {
		case *ast.Identifier, *ast.ModuleAccessExpr:
			isCallableTarget = true
		}
		if isCallableTarget {
			forced := Force(val)
			switch fn := forced.(type) {
			case *BuiltinFunc:
				return fn.Fn([]Value{})
			case *Closure:
				return env.invokeClosure(fn, []Value{})
			}
		}
		return val, nil

	case *ast.ModuleDecl:
		return nil, nil

	case *ast.ImportStmt:
		alias := s.Alias
		if existingMod, ok := env.GetModule(s.Path); ok {
			if alias != "" && alias != existingMod.Name {
				aliasedMod := &ModuleValue{
					Name:    alias,
					Exports: existingMod.Exports,
					Types:   existingMod.Types,
				}
				env.RegisterModule(aliasedMod)
			}
			return nil, nil
		}
		if env.Loader == nil {
			return nil, fmt.Errorf("module loader not configured")
		}
		modVal, err := env.Loader(s.Path)
		if err != nil {
			return nil, fmt.Errorf("failed to import module '%s': %w", s.Path, err)
		}
		canonicalName := modVal.Name
		if alias == "" {
			alias = modVal.Name
		}
		// Register module with alias name
		// Register module with alias name without mutating cached modVal
		env.RegisterModule(&ModuleValue{Name: alias, Exports: modVal.Exports, Types: modVal.Types})
		if s.Path != alias {
			env.RegisterModule(&ModuleValue{Name: s.Path, Exports: modVal.Exports, Types: modVal.Types})
		}
		if canonicalName != "" && (s.Alias == "" || s.Alias == s.Path) && canonicalName != alias && canonicalName != s.Path {
			env.RegisterModule(&ModuleValue{Name: canonicalName, Exports: modVal.Exports, Types: modVal.Types})
		}
		return nil, nil

	default:
		return nil, fmt.Errorf("unknown statement: %T", stmt)
	}
}

func (env *Environment) evalBlock(body []ast.Stmt) (Value, error) {
	var lastVal Value = &TupleValue{Elements: []Value{}}
	for _, stmt := range body {
		v, err := env.evalStmt(stmt)
		if err != nil {
			return nil, FormatRuntimeError(env.Filename, stmt.Pos(), err)
		}
		if v != nil {
			lastVal = v
		}
	}
	return lastVal, nil
}

func (env *Environment) invokeClosure(fn *Closure, argValues []Value, optBlock ...Value) (val Value, err error) {
	callEnv := NewEnvironment(fn.Env)
	if env != nil {
		callEnv.callDepth = env.callDepth + 1
	} else {
		callEnv.callDepth = 1
	}
	if callEnv.callDepth > maxCallDepth {
		return nil, fmt.Errorf("maximum call depth exceeded (%d)", maxCallDepth)
	}
	callEnv.extendTypeBindings(fn.typeParamsRep.ParamIDs(), fn.typeArgsRep)
	var myCallID uint64

	if fn.IsFuncDef {
		// Regular function call (def)
		myCallID = nextCallID()
		callEnv.EnclosingFuncID = myCallID
		callEnv.ActiveClosureID = 0
	} else {
		// Closure / lambda / block call
		myCallID = nextCallID()
		callEnv.EnclosingFuncID = fn.EnclosingFuncID
		callEnv.ActiveClosureID = myCallID
	}

	// Bind the function's own type parameters so that runtime type tests in
	// the body (`x is T`, `case T:`) see the type arguments of this call.
	if len(fn.TypeParams) > 0 {
		callEnv.typeArgs = typeParamBindings(fn.TypeParams, fn.TypeArgs, fn.Env)
	}

	for i, p := range fn.Params {
		if p.IsVariadic {
			var rest []Value
			if i < len(argValues) {
				rest = argValues[i:]
			}
			callEnv.Set(p.Name, &TupleValue{Elements: rest})
			break
		}
		if i < len(argValues) {
			callEnv.Set(p.Name, argValues[i])
		} else if p.DefaultValue != nil {
			callEnv.Set(p.Name, newCapturedThunk(p.DefaultValue, callEnv))
		} else {
			callEnv.Set(p.Name, &TupleValue{Elements: []Value{}})
		}
	}

	if fn.BlockParam != nil {
		var blockVal Value
		if len(optBlock) > 0 && optBlock[0] != nil {
			blockVal = optBlock[0]
		}
		if blockVal != nil {
			callEnv.Set(fn.BlockParam.Name, blockVal)
		} else if fn.BlockParam.DefaultValue != nil {
			callEnv.Set(fn.BlockParam.Name, newCapturedThunk(fn.BlockParam.DefaultValue, callEnv))
		} else {
			return nil, fmt.Errorf("missing required block argument &%s", fn.BlockParam.Name)
		}
	}

	defer func() {
		if r := recover(); r != nil {
			if fn.IsFuncDef {
				if ret, ok := r.(*ReturnSignal); ok {
					if ret.FuncID == myCallID {
						val = ret.Value
						err = nil
						return
					}
					panic(ret)
				}
			} else {
				if brk, ok := r.(*BreakSignal); ok {
					if brk.ClosureID == myCallID {
						val = brk.Value
						err = nil
						return
					}
					panic(brk)
				}
				if cont, ok := r.(*ContinueSignal); ok {
					if cont.ClosureID == myCallID {
						val = &TupleValue{Elements: []Value{}}
						err = nil
						return
					}
					panic(cont)
				}
			}
			panic(r)
		}
	}()

	return callEnv.evalBlock(fn.Body)
}

func (env *Environment) evalForStmt(s *ast.ForStmt) (Value, error) {
	loopID := nextCallID()
	prevLoopID := env.ActiveLoopID
	env.ActiveLoopID = loopID
	defer func() {
		env.ActiveLoopID = prevLoopID
	}()

	var breakVal Value = &TupleValue{Elements: []Value{}}

	for {
		env.ctrl.checkAbort()
		if s.Cond != nil {
			condVal := Force(NewThunk(s.Cond, env))
			bVal, ok := condVal.(BoolValue)
			if !ok {
				return nil, fmt.Errorf("for condition must be Bool, got %v", condVal)
			}
			if !bool(bVal) {
				break
			}
		}

		var broke bool
		var loopErr error

		func() {
			defer func() {
				if r := recover(); r != nil {
					if brk, ok := r.(*BreakSignal); ok {
						if brk.LoopID == loopID || brk.ClosureID == loopID {
							broke = true
							if brk.Value != nil {
								breakVal = brk.Value
							}
							return
						}
					}
					if cont, ok := r.(*ContinueSignal); ok {
						if cont.LoopID == loopID || cont.ClosureID == loopID {
							return // continue to next iteration
						}
					}
					// propagate return / outer break / panic
					panic(r)
				}
			}()

			for _, stmt := range s.Body {
				if _, err := env.evalStmt(stmt); err != nil {
					loopErr = err
					return
				}
			}
		}()

		if loopErr != nil {
			return nil, loopErr
		}
		if broke {
			break
		}
	}

	return breakVal, nil
}

func (env *Environment) evalExpr(expr ast.Expr) (Value, error) {
	if expr == nil {
		return &TupleValue{Elements: []Value{}}, nil
	}

	switch e := expr.(type) {
	case *ast.IntLit:
		if e.BigValue != nil {
			return NewIntValueFromBig(e.BigValue), nil
		}
		return NewIntValue(e.Value), nil
	case *ast.FloatLit:
		return FloatValue(e.Value), nil
	case *ast.StringLit:
		return StringValue(e.Value), nil
	case *ast.BoolLit:
		return BoolValue(e.Value), nil
	case *ast.NilLit:
		return NilValue{}, nil
	case *ast.RegexLit:
		return CompileRegex(e.Pattern, e.Flags)
	case *ast.ForceExpr:
		return Force(NewThunk(e.Expr, env)), nil

	case *ast.Identifier:
		v, ok := env.Get(e.Name)
		if !ok {
			return nil, fmt.Errorf("undefined identifier: %s", e.Name)
		}
		return v, nil

	case *ast.TupleLit:
		// Lazy tuple elements: wrapped in Thunks unless force-demanded or constant literal
		elems := make([]Value, 0, len(e.Elements))
		isVariadic := e.IsVariadic
		for _, el := range e.Elements {
			if sp, ok := el.(*ast.SpreadExpr); ok {
				spVal := env.forceExpr(sp.Expr)
				spTuple, ok := spVal.(*TupleValue)
				if !ok {
					return nil, fmt.Errorf("cannot spread non-tuple value of type %s", typeNameOf(spVal))
				}
				elems = append(elems, spTuple.Elements...)
				if spTuple.IsVariadic {
					isVariadic = true
				}
			} else {
				if env.isForceDemand(el) {
					elems = append(elems, env.forceExpr(el))
				} else if val, ok := evalLiteral(el); ok {
					elems = append(elems, val)
				} else {
					elems = append(elems, env.newThunk(el))
				}
			}
		}
		return &TupleValue{Elements: elems, IsVariadic: isVariadic}, nil

	case *ast.DictLit:
		d := NewEmptyDict()
		for _, entry := range e.Entries {
			kVal := env.forceExpr(entry.Key)
			dk, err := TryMakeDictKey(kVal)
			if err != nil {
				return nil, err
			}
			var val Value
			if env.isForceDemand(entry.Value) {
				val = env.forceExpr(entry.Value)
			} else if litVal, ok := evalLiteral(entry.Value); ok {
				val = litVal
			} else {
				val = env.newThunk(entry.Value)
			}
			d = d.Set(dk, kVal, val)
		}
		return d, nil

	case *ast.TypeInstExpr:
		targetVal := Force(NewThunk(e.Target, env))
		v, err := specializeGenericValue(targetVal, e.TypeArgs, env)
		return env.attachApplicationEvidence(e, v, err)

	case *ast.IndexExpr:
		targetVal := Force(NewThunk(e.Target, env))
		v, err := env.evalIndexOnValue(targetVal, e.Index, e.TypeArg)
		if e.TypeArg != "" {
			return env.attachApplicationEvidence(e, v, err)
		}
		return v, err

	case *ast.BinaryExpr:
		if e.Op == "&&" {
			leftVal := Force(NewThunk(e.Left, env))
			lb, ok := leftVal.(BoolValue)
			if !ok {
				return nil, fmt.Errorf("operator && expects Bool, got %v", leftVal)
			}
			if !bool(lb) {
				return BoolValue(false), nil
			}
			rightVal := Force(NewThunk(e.Right, env))
			rb, ok := rightVal.(BoolValue)
			if !ok {
				return nil, fmt.Errorf("operator && expects Bool, got %v", rightVal)
			}
			return BoolValue(bool(rb)), nil
		}
		if e.Op == "||" {
			leftVal := Force(NewThunk(e.Left, env))
			lb, ok := leftVal.(BoolValue)
			if !ok {
				return nil, fmt.Errorf("operator || expects Bool, got %v", leftVal)
			}
			if bool(lb) {
				return BoolValue(true), nil
			}
			rightVal := Force(NewThunk(e.Right, env))
			rb, ok := rightVal.(BoolValue)
			if !ok {
				return nil, fmt.Errorf("operator || expects Bool, got %v", rightVal)
			}
			return BoolValue(bool(rb)), nil
		}
		if e.Op == "<<" {
			leftVal := Force(NewThunk(e.Left, env))
			if lt, ok := leftVal.(*TupleValue); ok {
				var rightVal Value
				if env.isForceDemand(e.Right) {
					rightVal = env.forceExpr(e.Right)
				} else if val, ok := evalLiteral(e.Right); ok {
					rightVal = val
				} else {
					rightVal = env.newThunk(e.Right)
				}
				newElems := append(append([]Value(nil), lt.Elements...), rightVal)
				return &TupleValue{Elements: newElems, IsVariadic: lt.IsVariadic}, nil
			}
			rightVal := Force(NewThunk(e.Right, env))
			return evalBinary(e.Op, leftVal, rightVal)
		}
		leftVal := Force(NewThunk(e.Left, env))
		rightVal := Force(NewThunk(e.Right, env))
		return evalBinary(e.Op, leftVal, rightVal)

	case *ast.UnaryExpr:
		val := Force(NewThunk(e.Expr, env))
		if si, ok := val.(*StructInstance); ok {
			if fn, err := si.LookupMethod(e.Op, 0); err == nil {
				return fn.Env.invokeClosure(fn, []Value{})
			}
			if m, err := si.LookupMember(e.Op); err == nil {
				forced := Force(m)
				if fn, ok := forced.(*Closure); ok {
					return fn.Env.invokeClosure(fn, []Value{})
				}
				if bf, ok := forced.(*BuiltinFunc); ok {
					return bf.Fn([]Value{})
				}
			}
		}
		switch e.Op {
		case "+":
			if iv, ok := val.(IntValue); ok {
				return iv, nil
			}
			if fv, ok := val.(FloatValue); ok {
				return fv, nil
			}
			return nil, fmt.Errorf("unary + expects number, got %v", val)
		case "-":
			if iv, ok := val.(IntValue); ok {
				return iv.Neg(), nil
			}
			if fv, ok := val.(FloatValue); ok {
				return -fv, nil
			}
			return nil, fmt.Errorf("unary - expects number, got %v", val)
		case "!":
			if bv, ok := val.(BoolValue); ok {
				return !bv, nil
			}
			return nil, fmt.Errorf("unary ! expects Bool, got %v", val)
		case "~":
			if iv, ok := val.(IntValue); ok {
				return iv.Not(), nil
			}
			return nil, fmt.Errorf("unary ~ expects Int, got %v", val)
		default:
			return nil, fmt.Errorf("unknown unary operator %s", e.Op)
		}

	case *ast.TernaryExpr:
		condVal := Force(NewThunk(e.Cond, env))
		bVal, ok := condVal.(BoolValue)
		if !ok {
			return nil, fmt.Errorf("ternary condition must be Bool, got %v", condVal)
		}
		if bool(bVal) {
			return env.evalExpr(e.Then)
		}
		return env.evalExpr(e.Else)

	case *ast.CallExpr:
		calleeVal, err := env.evalCallee(e.Callee)
		if err != nil {
			return nil, err
		}
		return env.evalCallWithCalleeValue(e, e.Args, e.Block, calleeVal)

	case *ast.MemberAccessExpr:
		targetVal := Force(NewThunk(e.Target, env))
		return evalMemberOnValue(targetVal, e.Member, env)

	case *ast.NamedArgExpr:
		return env.evalExpr(e.Value)

	case *ast.ModuleAccessExpr:
		mod, ok := env.GetModule(e.Module)
		if !ok {
			return nil, fmt.Errorf("module '%s' not found or not imported", e.Module)
		}
		if len(e.Member) == 0 {
			return nil, fmt.Errorf("empty member name in module access")
		}
		// Enforce Go-style visibility: member must start with Uppercase letter to be public
		firstChar := e.Member[0]
		if firstChar < 'A' || firstChar > 'Z' {
			return nil, fmt.Errorf("cannot access private member '%s' from module '%s'", e.Member, e.Module)
		}
		val, ok := mod.Exports[e.Member]
		if !ok {
			return nil, fmt.Errorf("member '%s' not exported by module '%s'", e.Member, e.Module)
		}
		return val, nil

	case *ast.LambdaExpr:
		closure := &Closure{
			Params:          e.Params,
			Body:            e.Body,
			Env:             env,
			IsFuncDef:       false,
			EnclosingFuncID: env.EnclosingFuncID,
		}
		if env != nil && env.Inferencer != nil {
			if inf, ok := env.Inferencer.(*types.Inferencer); ok && inf.ExprTypes != nil {
				if fnType, ok := inf.ExprTypes[e]; ok {
					closure.FuncType = fnType
				}
			}
		}
		return closure, nil

	case *ast.IsExpr:
		val := Force(NewThunk(e.Expr, env))
		matches := env.checkObservedPattern(val, e, -1, e.TypeAnnot)
		return BoolValue(matches), nil

	case *ast.MatchExpr:
		val := Force(NewThunk(e.Target, env))
		for caseIndex, c := range e.Cases {
			if c.TuplePattern != nil {
				tVal, ok := val.(*TupleValue)
				if !ok {
					continue
				}
				reqCount := len(c.TuplePattern.Elements)
				if c.TuplePattern.RestName != "" {
					if !tVal.IsVariadic && len(tVal.Elements) < reqCount {
						continue
					}
				} else {
					if tVal.IsVariadic {
						continue
					}
					if len(tVal.Elements) != reqCount {
						continue
					}
				}

				// Matched! Bind unpacked elements in a new scope
				caseEnv := NewEnvironment(env)
				for i, name := range c.TuplePattern.Elements {
					if name != "_" {
						if i < len(tVal.Elements) {
							caseEnv.Set(name, tVal.Elements[i])
						} else if tVal.IsVariadic && len(tVal.Elements) > 0 {
							caseEnv.Set(name, tVal.Elements[len(tVal.Elements)-1])
						}
					}
				}
				if c.TuplePattern.RestName != "" && c.TuplePattern.RestName != "_" {
					var restElements []Value
					if reqCount < len(tVal.Elements) {
						restElements = tVal.Elements[reqCount:]
					}
					caseEnv.Set(c.TuplePattern.RestName, &TupleValue{Elements: restElements, IsVariadic: tVal.IsVariadic})
				}
				if c.AsName != "" && c.AsName != "_" {
					caseEnv.Set(c.AsName, tVal)
				}
				return caseEnv.evalBlock(c.Body)
			}

			if c.RegexPattern != nil {
				rv, err := CompileRegex(c.RegexPattern.Pattern, c.RegexPattern.Flags)
				if err != nil {
					return nil, err
				}
				if sv, ok := val.(StringValue); ok {
					res := rv.ExecMatch(string(sv))
					if mVal, ok := res.(*MatchValue); ok {
						if c.AsName != "" && c.AsName != "_" {
							caseEnv := NewEnvironment(env)
							caseEnv.Set(c.AsName, mVal)
							return caseEnv.evalBlock(c.Body)
						}
						return env.evalBlock(c.Body)
					}
				}
				continue
			}

			pattern := strings.TrimSpace(c.Pattern)
			if pattern == "_" || env.checkObservedPattern(val, e, caseIndex, pattern) {
				if c.AsName != "" && c.AsName != "_" {
					caseEnv := NewEnvironment(env)
					caseEnv.Set(c.AsName, val)
					return caseEnv.evalBlock(c.Body)
				}
				return env.evalBlock(c.Body)
			}
		}
		return &TupleValue{Elements: []Value{}}, nil

	case *ast.ElseExpr:
		val := Force(NewThunk(e.Left, env))
		if checkValueMatchesType(val, "Error", env) {
			execEnv := NewEnvironment(env)
			if e.Binder != "" && e.Binder != "_" {
				execEnv.Set(e.Binder, val)
			}
			return execEnv.evalBlock(e.Body)
		}
		return val, nil

	case *ast.CoalesceExpr:
		v, err := env.evalExpr(e.Left)
		if err != nil {
			return nil, err
		}
		leftVal := Force(v)
		if _, isNil := leftVal.(NilValue); isNil {
			return env.evalExpr(e.Right)
		}
		return leftVal, nil

	case *ast.OptionalChainExpr:
		return env.evalOptionalChainExpr(e)

	default:
		return nil, fmt.Errorf("unknown expression: %T", expr)
	}
}

func evalMemberOnValue(targetVal Value, member string, optEnv ...*Environment) (Value, error) {
	if si, ok := targetVal.(*StructInstance); ok {
		memVal, err := si.LookupMember(member)
		if err == nil {
			if closure, ok := memVal.(*Closure); ok && closure.FuncType == nil {
				if si.Def != nil && si.Def.StructType != nil {
					if st, ok := si.Def.StructType.(*types.StructType); ok {
						if mType, err := st.LookupMember(member); err == nil {
							if ft, isFT := mType.(*types.FuncType); isFT {
								closure.FuncType = ft
							}
						}
					}
				}
			}
		}
		return memVal, err
	}
	return lookupBuiltinMember(targetVal, member, optEnv...)
}

func (env *Environment) evalIndexOnValue(targetVal Value, idxExpr ast.Expr, typeArg string) (Value, error) {
	if typeArg != "" {
		switch targetVal.(type) {
		case *StructDefValue, *Closure, *InterfaceDefValue, *BuiltinFunc:
			return specializeGenericValue(targetVal, []string{typeArg}, env)
		}
	}
	idxVal := Force(NewThunk(idxExpr, env))

	if si, ok := targetVal.(*StructInstance); ok {
		if fn, err := si.LookupMethod("[]", 1); err == nil {
			return fn.Env.invokeClosure(fn, []Value{idxVal})
		}
		if m, err := si.LookupMember("[]"); err == nil {
			forced := Force(m)
			if fn, ok := forced.(*Closure); ok {
				return fn.Env.invokeClosure(fn, []Value{idxVal})
			}
			if bf, ok := forced.(*BuiltinFunc); ok {
				return bf.Fn([]Value{idxVal})
			}
		}
	}

	switch t := targetVal.(type) {
	case *TupleValue:
		i, ok := idxVal.(IntValue)
		if !ok {
			return nil, fmt.Errorf("tuple index must be Int, got %v", idxVal)
		}
		idx, ok := i.ToInt()
		if !ok {
			return nil, fmt.Errorf("tuple index out of bounds: %s (len %d)", i.String(), len(t.Elements))
		}
		if idx < 0 {
			if t.IsVariadic {
				return nil, fmt.Errorf("cannot use negative index on infinite tuple: %s", i.String())
			}
			idx = len(t.Elements) + idx
		}
		if idx < 0 || idx >= len(t.Elements) {
			if t.IsVariadic && len(t.Elements) > 0 && idx >= len(t.Elements) {
				return t.Elements[len(t.Elements)-1], nil
			}
			return nil, fmt.Errorf("tuple index out of bounds: %s (len %d)", i.String(), len(t.Elements))
		}
		return t.Elements[idx], nil
	case StringValue:
		return indexStringRune(string(t), idxVal)
	case BytesValue:
		i, ok := idxVal.(IntValue)
		if !ok {
			return nil, fmt.Errorf("bytes index must be Int, got %v", idxVal)
		}
		data := []byte(t)
		idx, ok := i.ToInt()
		if !ok {
			return nil, fmt.Errorf("bytes index out of bounds: %s (len %d)", i.String(), len(data))
		}
		if idx < 0 {
			idx = len(data) + idx
		}
		if idx < 0 || idx >= len(data) {
			return nil, fmt.Errorf("bytes index out of bounds: %s (len %d)", i.String(), len(data))
		}
		return NewIntValue(int64(data[idx])), nil
	case *DictValue:
		dk, err := TryMakeDictKey(idxVal)
		if err != nil {
			return nil, err
		}
		if v, ok := t.Get(dk); ok {
			return v, nil
		}
		return nil, fmt.Errorf("key not found in dict: %s", idxVal.String())
	case *MatchValue:
		if iv, ok := idxVal.(IntValue); ok {
			idx, ok := iv.ToInt()
			if !ok {
				return nil, fmt.Errorf("match group index out of bounds: %s (len %d)", iv.String(), len(t.Groups))
			}
			if idx < 0 {
				idx = len(t.Groups) + idx
			}
			if idx < 0 || idx >= len(t.Groups) {
				return nil, fmt.Errorf("match group index out of bounds: %d (len %d)", idx, len(t.Groups))
			}
			return t.Groups[idx], nil
		}
		if sv, ok := idxVal.(StringValue); ok {
			v, ok := t.Names[string(sv)]
			if !ok {
				return nil, fmt.Errorf("unknown capture group name: %s", string(sv))
			}
			return v, nil
		}
		return nil, fmt.Errorf("match index must be Int or String, got %s", typeNameOf(idxVal))
	default:
		return nil, fmt.Errorf("cannot index non-tuple/non-string/non-bytes/non-dict value: %v", targetVal)
	}
}

func (env *Environment) evalCallWithCalleeValue(callNode ast.Expr, args []ast.Expr, block *ast.BlockLiteral, calleeVal Value) (Value, error) {
	// Prepare argument thunks (pass-by-need) unless force-demanded or constant literal
	argValues := make([]Value, len(args))
	for i, a := range args {
		if env.isForceDemand(a) {
			argValues[i] = env.forceExpr(a)
		} else if val, ok := evalLiteral(a); ok {
			argValues[i] = val
		} else {
			argValues[i] = env.newThunk(a)
		}
	}

	// Trailing block closure
	var blockClosure *Closure
	if block != nil {
		blockClosure = &Closure{
			Params:          block.Params,
			Body:            block.Body,
			Env:             env,
			IsFuncDef:       false,
			EnclosingFuncID: env.EnclosingFuncID,
		}
		if env != nil && env.Inferencer != nil {
			if inf, ok := env.Inferencer.(*types.Inferencer); ok && inf.ExprTypes != nil {
				if fnType, ok := inf.ExprTypes[block]; ok {
					blockClosure.FuncType = fnType
				}
			}
		}
	}

	switch fn := calleeVal.(type) {
	case *BuiltinFunc:
		if blockClosure != nil {
			argValues = append(argValues, blockClosure)
		}
		return fn.Fn(argValues)

	case *Closure:
		// A generic function called without explicit type arguments gets
		// the type arguments the type checker inferred for this call.
		if len(fn.TypeParams) > 0 && len(fn.TypeArgs) == 0 {
			if typeArgs := env.inferredCallTypeArgs(callNode, len(fn.TypeParams)); typeArgs != nil {
				specialized := *fn
				specialized.TypeArgs = typeArgs
				fn = &specialized
			}
		}
		if reps := env.typeInfo().Call(callNode, env.typeBindings()); len(reps) > 0 && len(reps) == len(fn.typeParamsRep.ParamIDs()) {
			observed := *fn
			observed.typeArgsRep = reps
			fn = &observed
		}
		if fn.BlockParam != nil {
			if blockClosure != nil {
				return env.invokeClosure(fn, argValues, blockClosure)
			}
			return env.invokeClosure(fn, argValues)
		}
		if blockClosure != nil {
			argValues = append(argValues, blockClosure)
		}
		return env.invokeClosure(fn, argValues)

	case *StructDefValue:
		targetDef := fn
		if len(targetDef.TypeArgs) == 0 && len(targetDef.TypeParams) > 0 && env != nil && env.Inferencer != nil {
			if inf, ok := env.Inferencer.(*types.Inferencer); ok && inf.ExprTypes != nil {
				if callT, ok := inf.ExprTypes[callNode]; ok {
					if st, ok := callT.(*types.StructType); ok && len(st.TypeArgs) == len(targetDef.TypeParams) {
						typeArgs := make([]string, len(st.TypeArgs))
						allKnown := true
						for i, a := range st.TypeArgs {
							resolvedA := a
							if types.ContainsSelfOrParam(resolvedA) {
								resolvedA = resolveTypeParamFromEnv(resolvedA, env, inf)
							}
							if resolvedA == nil || resolvedA == types.TypeUnknown || types.ContainsSelfOrParam(resolvedA) {
								allKnown = false
								break
							}
							typeArgs[i] = resolvedA.String()
						}
						if allKnown {
							if sp, err := specializeGenericValue(targetDef, typeArgs, env); err == nil {
								if spDef, ok := sp.(*StructDefValue); ok {
									targetDef = spDef
								}
							}
						}
					}
				}
			}
		}
		if reps := env.typeInfo().Constructor(callNode, env.typeBindings()); len(reps) > 0 && len(reps) == len(targetDef.typeParamsRep) {
			// Preserve existing struct-definition identity: pass evidence separately.
			return env.instantiateStructWithEvidence(targetDef, args, reps, nil)
		}
		return env.instantiateStruct(targetDef, args)

	default:
		return nil, fmt.Errorf("cannot call non-function value: %v", calleeVal)
	}
}

func isShortCircuitValue(v Value, env *Environment) (Value, bool) {
	forced := Force(v)
	if _, isNil := forced.(NilValue); isNil {
		return forced, true
	}
	if checkValueMatchesType(forced, "Error", env) {
		return forced, true
	}
	return forced, false
}

func (env *Environment) evalOptionalChainExpr(e *ast.OptionalChainExpr) (Value, error) {
	base, steps := ast.UnwindOptionalChain(e)
	curVal, err := env.evalExpr(base)
	if err != nil {
		return nil, err
	}
	for _, step := range steps {
		switch s := step.(type) {
		case *ast.SafeMemberAccessExpr:
			forced, stop := isShortCircuitValue(curVal, env)
			if stop {
				return forced, nil
			}
			curVal, err = evalMemberOnValue(forced, s.Member, env)
		case *ast.MemberAccessExpr:
			curVal, err = evalMemberOnValue(Force(curVal), s.Member, env)
		case *ast.SafeIndexExpr:
			forced, stop := isShortCircuitValue(curVal, env)
			if stop {
				return forced, nil
			}
			curVal, err = env.evalIndexOnValue(forced, s.Index, "")
		case *ast.IndexExpr:
			curVal, err = env.evalIndexOnValue(Force(curVal), s.Index, s.TypeArg)
		case *ast.TypeInstExpr:
			curVal, err = specializeGenericValue(Force(curVal), s.TypeArgs, env)
		case *ast.SafeCallExpr:
			forced, stop := isShortCircuitValue(curVal, env)
			if stop {
				return forced, nil
			}
			curVal, err = env.evalCallWithCalleeValue(s, s.Args, s.Block, forced)
		case *ast.CallExpr:
			curVal, err = env.evalCallWithCalleeValue(s, s.Args, s.Block, Force(curVal))
		case *ast.ForceExpr:
			curVal = Force(curVal)
		}
		if err != nil {
			return nil, err
		}
	}
	return curVal, nil
}

func (env *Environment) instantiateStruct(sDef *StructDefValue, args []ast.Expr) (*StructInstance, error) {
	return env.instantiateStructWithEvidence(sDef, args, nil, nil)
}

// instantiateStructWithEvidence also accepts named arguments as the values in
// given: those for the promoted fields of an embedded struct.
func (env *Environment) instantiateStructWithEvidence(sDef *StructDefValue, args []ast.Expr, reps []typerep.Rep, given map[string]Value) (*StructInstance, error) {
	fields := make(map[string]Value)
	embedded := make(map[string]*StructInstance)

	var baseInstance *StructInstance
	argStartIdx := 0

	// Check if 1st argument is a copy-update base instance (e.g. Person(p, x: 30))
	if len(args) >= 2 {
		if _, isNamed := args[0].(*ast.NamedArgExpr); !isNamed {
			hasNamedInRest := false
			for _, a := range args[1:] {
				if _, ok := a.(*ast.NamedArgExpr); ok {
					hasNamedInRest = true
					break
				}
			}
			canBeFirstPositional := false
			if !hasNamedInRest {
				var firstExpectedT types.Type
				firstAnnot := ""
				maxArity := 0
				if st, ok := sDef.StructType.(*types.StructType); ok && st != nil {
					if initFn, hasInit := st.Methods["init"]; hasInit && initFn != nil {
						maxArity = initFn.MaxArity
						if tup, ok := initFn.Arg.(*types.TupleType); ok && len(tup.Elems) > 0 {
							firstExpectedT = tup.Elems[0]
						}
					} else {
						maxArity = len(st.FieldOrder)
						if len(st.FieldOrder) > 0 {
							firstExpectedT = st.Fields[st.FieldOrder[0]]
						}
					}
				} else if initDef, hasInit := sDef.Methods["init"]; hasInit && initDef != nil {
					params := initDef.Params
					if len(params) > 0 && params[0].Name == "self" {
						params = params[1:]
					}
					isVariadic := false
					for _, p := range params {
						if p.IsVariadic {
							isVariadic = true
							break
						}
					}
					if isVariadic {
						maxArity = -1
					} else {
						maxArity = len(params)
					}
					if len(params) > 0 {
						firstAnnot = params[0].TypeAnnot
					}
				} else {
					maxArity = len(sDef.FieldOrder)
					if len(sDef.FieldOrder) > 0 && sDef.FieldTypes != nil {
						firstAnnot = sDef.FieldTypes[sDef.FieldOrder[0]]
					}
				}

				if maxArity < 0 || (maxArity > 0 && len(args) <= maxArity) {
					if firstExpectedT != nil {
						if firstExpectedT == types.TypeUnknown || types.ContainsSelfOrParam(firstExpectedT) {
							canBeFirstPositional = true
						} else {
							tStr := firstExpectedT.String()
							if strings.Contains(tStr, sDef.Name) || strings.Contains(tStr, "Self") || tStr == "Any" {
								canBeFirstPositional = true
							}
						}
					} else {
						if firstAnnot != "" {
							if firstAnnot == "Any" || firstAnnot == "Unknown" || strings.Contains(firstAnnot, sDef.Name) || strings.Contains(firstAnnot, "Self") {
								canBeFirstPositional = true
							} else {
								for _, tp := range sDef.TypeParams {
									if strings.Contains(firstAnnot, tp.Name) {
										canBeFirstPositional = true
										break
									}
								}
							}
						} else if initDef, hasInit := sDef.Methods["init"]; hasInit && initDef != nil {
							// Init has no type annotations on first param, so can be positional unless it explicitly has 0 params
							if len(initDef.Params) > 0 {
								canBeFirstPositional = true
							}
						} else {
							// Struct without init and without type annotations on first field:
							// if args count matches field count, it is positional; otherwise can be copy-update
							if len(args) == len(sDef.FieldOrder) {
								canBeFirstPositional = true
							} else {
								canBeFirstPositional = false
							}
						}
					}
				}
			}
			if hasNamedInRest || !canBeFirstPositional {
				th0 := env.newThunk(args[0])
				isPotentialBase := false
				if th0.InferredType != nil {
					if st, ok := th0.InferredType.(*types.StructType); ok && st.Name == sDef.Name {
						isPotentialBase = true
					}
				}
				if !isPotentialBase {
					val := Force(th0)
					if si, ok := val.(*StructInstance); ok && si.Def != nil {
						siRoot := si.Def
						if siRoot.Origin != nil {
							siRoot = siRoot.Origin
						}
						sDefRoot := sDef
						if sDefRoot.Origin != nil {
							sDefRoot = sDefRoot.Origin
						}
						if siRoot == sDefRoot {
							isPotentialBase = true
						}
					}
				}
				if isPotentialBase {
					val := Force(th0)
					if si, ok := val.(*StructInstance); ok && si.Def != nil {
						siRoot := si.Def
						if siRoot.Origin != nil {
							siRoot = siRoot.Origin
						}
						sDefRoot := sDef
						if sDefRoot.Origin != nil {
							sDefRoot = sDefRoot.Origin
						}
						if siRoot == sDefRoot {
							baseInstance = si
							argStartIdx = 1
						}
					}
				}
			}
		}
	}

	if baseInstance != nil {
		posIdx := 0
		for i := argStartIdx; i < len(args); i++ {
			arg := args[i]
			if named, ok := arg.(*ast.NamedArgExpr); ok {
				fields[named.Name] = env.evalLazyOrForcedExpr(named.Value)
			} else {
				if posIdx < len(sDef.FieldOrder) {
					fName := sDef.FieldOrder[posIdx]
					fields[fName] = env.evalLazyOrForcedExpr(arg)
					posIdx++
				}
			}
		}
		return env.copyStructWith(baseInstance, sDef, fields, reps), nil
	}

	if initDef, hasInit := sDef.Methods["init"]; hasInit {
		return env.instantiateStructWithInit(sDef, initDef, args, reps, given)
	}

	maps.Copy(fields, given)

	// Positional index for non-named arguments
	posIdx := 0

	for i := argStartIdx; i < len(args); i++ {
		arg := args[i]
		if named, ok := arg.(*ast.NamedArgExpr); ok {
			fields[named.Name] = env.evalLazyOrForcedExpr(named.Value)
		} else {
			// Positional argument
			if posIdx < len(sDef.FieldOrder) {
				fName := sDef.FieldOrder[posIdx]
				fields[fName] = env.evalLazyOrForcedExpr(arg)
				posIdx++
			}
		}
	}

	promoted := env.takePromoted(sDef, fields)

	isEmbeddedField := make(map[string]bool)
	for _, embName := range sDef.EmbeddedNames {
		isEmbeddedField[embName] = true
		lookup := embName
		if base, _, isGen := parseGenericTypeAnnot(embName); isGen {
			isEmbeddedField[base] = true
			lookup = base
		}
		if strings.Contains(lookup, "::") {
			parts := strings.Split(lookup, "::")
			isEmbeddedField[parts[len(parts)-1]] = true
		}
	}

	// For any fields not yet populated:
	for _, fName := range sDef.FieldOrder {
		if isEmbeddedField[fName] {
			continue
		}
		if _, ok := fields[fName]; !ok {
			if defExpr, hasDef := sDef.FieldDefaults[fName]; hasDef {
				fields[fName] = sDef.Env.newThunk(defExpr)
			} else {
				fields[fName] = &TupleValue{Elements: []Value{}}
			}
		}
	}

	// Populate embedded struct instances
	for _, embName := range sDef.EmbeddedNames {
		lookupName := embName
		var embTypeArgs []string
		if base, args, isGen := parseGenericTypeAnnot(embName); isGen {
			lookupName = base
			embTypeArgs = make([]string, len(args))
			substMap := make(map[string]string)
			bindEmbeddedTypeArgs(substMap, sDef, sDef.TypeArgs)
			for i, a := range args {
				embTypeArgs[i] = substituteTypeString(a, substMap)
			}
		}
		fName := lookupName
		if strings.Contains(fName, "::") {
			parts := strings.Split(fName, "::")
			fName = parts[len(parts)-1]
		}

		searchEnv := env
		if sDef.Env != nil {
			searchEnv = sDef.Env
		}
		targetDef := env.embeddedStructDef(sDef, lookupName)
		if targetDef != nil && len(embTypeArgs) > 0 {
			if sp, err := specializeGenericValue(targetDef, embTypeArgs, searchEnv); err == nil {
				if spDef, ok := sp.(*StructDefValue); ok {
					targetDef = spDef
				}
			}
		}

		matchesTargetDef := func(si *StructInstance) bool {
			if si == nil || si.Def == nil || targetDef == nil {
				return false
			}
			siRoot := si.Def
			if siRoot.Origin != nil {
				siRoot = siRoot.Origin
			}
			targetRoot := targetDef
			if targetRoot.Origin != nil {
				targetRoot = targetRoot.Origin
			}
			return siRoot == targetRoot
		}

		if fVal, ok := fields[lookupName]; ok {
			forced := Force(fVal)
			if si, ok := forced.(*StructInstance); ok && matchesTargetDef(si) {
				embedded[lookupName] = si
				fields[fName] = si
			}
		} else if fVal, ok := fields[fName]; ok {
			forced := Force(fVal)
			if si, ok := forced.(*StructInstance); ok && matchesTargetDef(si) {
				embedded[lookupName] = si
				fields[lookupName] = si
			}
		} else if fVal, ok := fields[embName]; ok {
			forced := Force(fVal)
			if si, ok := forced.(*StructInstance); ok && matchesTargetDef(si) {
				embedded[lookupName] = si
				fields[lookupName] = si
				fields[fName] = si
			}
		}
		if embedded[lookupName] == nil && targetDef != nil {
			targetEnv := env
			if targetDef.Env != nil {
				targetEnv = targetDef.Env
			}
			subInst, err := targetEnv.instantiateStructWithEvidence(targetDef, nil, nil, promoted[embName])
			if err == nil {
				embedded[lookupName] = subInst
				fields[lookupName] = subInst
				if _, exists := fields[fName]; !exists {
					fields[fName] = subInst
				}
				delete(promoted, embName)
			}
		}
	}
	env.updateEmbedded(sDef, fields, embedded, promoted)

	inst := &StructInstance{
		typeArgsRep: reps,
		Def:         sDef,
		TypeArgs:    append([]string(nil), sDef.TypeArgs...),
		Fields:      fields,
		Embedded:    embedded,
	}
	if len(inst.TypeArgs) == 0 && len(sDef.TypeParams) > 0 {
		inferStructInstanceTypeArgs(inst)
	}
	fillEmbeddedTypeArgs(inst)
	return inst, nil
}

// copyStructWith returns a copy of base, as an instance of sDef, in which the
// fields in updates are replaced. Neither base nor a value embedded in it is
// modified. Like a copy-update, it does not run init.
func (env *Environment) copyStructWith(base *StructInstance, sDef *StructDefValue, updates map[string]Value, reps []typerep.Rep) *StructInstance {
	// Not maps.Clone: the maps of base may be nil
	fields := make(map[string]Value)
	maps.Copy(fields, base.Fields)
	promoted := env.takePromoted(sDef, updates)
	maps.Copy(fields, updates)
	embedded := make(map[string]*StructInstance)
	maps.Copy(embedded, base.Embedded)
	for _, embName := range sDef.EmbeddedNames {
		lookupName, fName := embeddedKeys(embName)
		if fVal, ok := fields[fName]; ok {
			forced := Force(fVal)
			if si, ok := forced.(*StructInstance); ok {
				embedded[lookupName] = si
				fields[lookupName] = si
			}
		} else if fVal, ok := fields[lookupName]; ok {
			forced := Force(fVal)
			if si, ok := forced.(*StructInstance); ok {
				embedded[lookupName] = si
				fields[fName] = si
			}
		} else if fVal, ok := fields[embName]; ok {
			forced := Force(fVal)
			if si, ok := forced.(*StructInstance); ok {
				embedded[lookupName] = si
				fields[lookupName] = si
				fields[fName] = si
			}
		}
	}
	env.dropPromoted(sDef, fields, embedded)
	env.updateEmbedded(sDef, fields, embedded, promoted)
	inst := &StructInstance{
		typeArgsRep: reps,
		Def:         sDef,
		TypeArgs:    append([]string(nil), sDef.TypeArgs...),
		Fields:      fields,
		Embedded:    embedded,
	}
	if len(inst.TypeArgs) == 0 && len(base.TypeArgs) > 0 {
		inst.TypeArgs = append([]string(nil), base.TypeArgs...)
	}
	if len(inst.TypeArgs) == 0 && len(sDef.TypeParams) > 0 {
		inferStructInstanceTypeArgs(inst)
	}
	fillEmbeddedTypeArgs(inst)
	return inst
}

// dropPromoted removes from fields the promoted fields of sDef. They are there
// only if the embedded value could not be created, and stay until there is one.
func (env *Environment) dropPromoted(sDef *StructDefValue, fields map[string]Value, embedded map[string]*StructInstance) {
	for embName, promoted := range env.takePromoted(sDef, fields) {
		if lookupName, _ := embeddedKeys(embName); embedded[lookupName] == nil {
			maps.Copy(fields, promoted)
		}
	}
}

// updateEmbedded replaces the embedded values that promoted has fields for (see
// takePromoted) by copies with these fields. It goes in the order of the
// embeddings, as making a copy can evaluate arguments.
func (env *Environment) updateEmbedded(sDef *StructDefValue, fields map[string]Value, embedded map[string]*StructInstance, promoted map[string]map[string]Value) {
	for _, embName := range sDef.EmbeddedNames {
		updates := promoted[embName]
		if updates == nil {
			continue
		}
		lookupName, _ := embeddedKeys(embName)
		if sub := embedded[lookupName]; sub != nil {
			replaceEmbedded(fields, embedded, lookupName, env.copyStructWith(sub, sub.Def, updates, sub.typeArgsRep))
		} else {
			maps.Copy(fields, updates)
		}
	}
}

// syncEmbedded makes the value of the embedded field of inst, which init or its
// parameters can set, the embedded value.
func syncEmbedded(inst *StructInstance, embName string) {
	lookupName, fName := embeddedKeys(embName)
	for _, name := range []string{fName, lookupName} {
		if fVal, ok := inst.Fields[name]; ok {
			if si, ok := Force(fVal).(*StructInstance); ok {
				inst.Embedded[lookupName] = si
				inst.Fields[lookupName] = si
				inst.Fields[fName] = si
			}
			return
		}
	}
}

// applyDeferred gives the value that inst embeds as embName the promoted fields
// that were passed to init along with it, if it still is the passed value.
func (env *Environment) applyDeferred(inst *StructInstance, embName string) {
	d, ok := inst.initializing[embName]
	if !ok {
		return
	}
	lookupName, _ := embeddedKeys(embName)
	if v, ok := PeekEvaluated(d.passed); ok && v == Value(inst.Embedded[lookupName]) {
		// Cloned because copying a struct takes its promoted fields out of the map
		env.updateEmbedded(inst.Def, inst.Fields, inst.Embedded, map[string]map[string]Value{embName: maps.Clone(d.fields)})
	}
}

// assignPromoted assigns to a promoted field of inst, whose init is running:
// inst gets a copy of the embedded value with the field replaced.
func (env *Environment) assignPromoted(inst *StructInstance, embName, name string, val Value) error {
	// Evaluating the value can have assigned the passed value again
	env.applyDeferred(inst, embName)
	for owner, from := inst, embName; from != ""; from = env.promotedFrom(owner.Def, name) {
		lookupName, fName := embeddedKeys(from)
		sub := owner.Embedded[lookupName]
		if sub == nil {
			return fmt.Errorf("cannot assign to field '%s' of struct '%s': the embedded '%s' has no value", name, inst.Def.Name, fName)
		}
		owner = sub
	}
	env.updateEmbedded(inst.Def, inst.Fields, inst.Embedded, map[string]map[string]Value{embName: {name: val}})
	return nil
}

// forcePromotedDemands is for a struct with init that gets an argument for a
// promoted field which demands evaluation. That argument is needed before the
// embedded struct is created, so all demanding arguments are evaluated then, to
// keep them in source order. It returns their values, or nil if there is no such
// argument.
func (env *Environment) forcePromotedDemands(args []ast.Expr, initParams []ast.FuncParam, isPromotedArg func(string) bool) map[ast.Expr]Value {
	if !slices.ContainsFunc(args, func(arg ast.Expr) bool {
		named, ok := arg.(*ast.NamedArgExpr)
		return ok && env.isForceDemand(named.Value) && isPromotedArg(named.Name)
	}) {
		return nil
	}
	forced := make(map[ast.Expr]Value)
	for _, arg := range args {
		expr, used := arg, true
		if named, ok := arg.(*ast.NamedArgExpr); ok {
			isParam := slices.ContainsFunc(initParams, func(p ast.FuncParam) bool { return p.Name == named.Name })
			expr, used = named.Value, isParam || isPromotedArg(named.Name)
		}
		if used && env.isForceDemand(expr) {
			forced[expr] = env.forceExpr(expr)
		}
	}
	return forced
}

func (env *Environment) instantiateStructWithInit(sDef *StructDefValue, initDef *ast.FuncDef, args []ast.Expr, reps []typerep.Rep, given map[string]Value) (*StructInstance, error) {
	fields := make(map[string]Value)
	embedded := make(map[string]*StructInstance)

	isEmbeddedField := make(map[string]bool)
	for _, embName := range sDef.EmbeddedNames {
		isEmbeddedField[embName] = true
		lookup := embName
		if base, _, isGen := parseGenericTypeAnnot(embName); isGen {
			isEmbeddedField[base] = true
			lookup = base
		}
		if strings.Contains(lookup, "::") {
			parts := strings.Split(lookup, "::")
			isEmbeddedField[parts[len(parts)-1]] = true
		}
	}

	// 1. Initialize fields with default values
	for _, fName := range sDef.FieldOrder {
		if isEmbeddedField[fName] {
			continue
		}
		if defExpr, hasDef := sDef.FieldDefaults[fName]; hasDef {
			fields[fName] = newCapturedThunk(defExpr, sDef.Env)
		} else {
			fields[fName] = &TupleValue{Elements: []Value{}}
		}
	}

	// 2. Determine init parameter list (skip explicit 'self' if present)
	initParams := initDef.Params
	if len(initParams) > 0 && initParams[0].Name == "self" {
		initParams = initParams[1:]
	}

	namedArgs := make(map[string]ast.Expr)
	var posArgs []ast.Expr
	for _, arg := range args {
		if named, ok := arg.(*ast.NamedArgExpr); ok {
			namedArgs[named.Name] = named.Value
		} else {
			posArgs = append(posArgs, arg)
		}
	}
	paramIndex := func(name string) int {
		return slices.IndexFunc(initParams, func(p ast.FuncParam) bool { return p.Name == name })
	}

	// Named args for promoted fields that are not init parameters go to the
	// embedded struct that owns them
	isPromotedArg := func(name string) bool {
		return paramIndex(name) < 0 && env.promotedFrom(sDef, name) != ""
	}
	forced := env.forcePromotedDemands(args, initParams, isPromotedArg)
	force := func(expr ast.Expr) Value {
		if v, ok := forced[expr]; ok {
			return v
		}
		return env.forceExpr(expr)
	}
	others := make(map[string]Value)
	for name, v := range given {
		if paramIndex(name) < 0 {
			others[name] = v
		}
	}
	if len(sDef.EmbeddedNames) > 0 {
		for _, arg := range args {
			if named, ok := arg.(*ast.NamedArgExpr); ok && isPromotedArg(named.Name) {
				v, ok := forced[named.Value]
				if !ok {
					v = env.evalLazyOrForcedExpr(named.Value)
				}
				others[named.Name] = v
			}
		}
	}
	promoted := env.takePromoted(sDef, others)

	// passes reports whether init gets a value for a parameter or a named
	// argument called name
	passes := func(name string) bool {
		if _, ok := namedArgs[name]; ok {
			return true
		}
		if _, ok := given[name]; ok {
			return true
		}
		i := paramIndex(name)
		positional := 0
		for _, p := range initParams[:max(i, 0)] {
			if _, isNamed := namedArgs[p.Name]; !isNamed {
				positional++
			}
		}
		return i >= 0 && (positional < len(posArgs) || initParams[i].DefaultValue != nil)
	}
	// The promoted fields to set in an embedded value that is passed to init
	deferred := make(map[string]map[string]Value)

	// 3. Auto-instantiate embedded struct instances if defined in environment
	for _, embName := range sDef.EmbeddedNames {
		lookupName := embName
		var embTypeArgs []string
		if base, args, isGen := parseGenericTypeAnnot(embName); isGen {
			lookupName = base
			embTypeArgs = make([]string, len(args))
			substMap := make(map[string]string)
			bindEmbeddedTypeArgs(substMap, sDef, sDef.TypeArgs)
			for i, a := range args {
				embTypeArgs[i] = substituteTypeString(a, substMap)
			}
		}
		searchEnv := env
		if sDef.Env != nil {
			searchEnv = sDef.Env
		}
		_, fName := embeddedKeys(embName)
		updates := promoted[embName]
		if updates != nil && passes(fName) {
			deferred[embName], updates = updates, nil
		}
		if targetDef := env.embeddedStructDef(sDef, lookupName); targetDef != nil {
			if len(embTypeArgs) > 0 {
				if sp, err := specializeGenericValue(targetDef, embTypeArgs, searchEnv); err == nil {
					if spDef, ok := sp.(*StructDefValue); ok {
						targetDef = spDef
					}
				}
			}
			targetEnv := env
			if targetDef.Env != nil {
				targetEnv = targetDef.Env
			}
			subInst, err := targetEnv.instantiateStructWithEvidence(targetDef, nil, nil, updates)
			if err == nil {
				embedded[lookupName] = subInst
				fields[lookupName] = subInst
				fields[fName] = subInst
			}
		}
		// Without an embedded value, the fields stay here (see dropPromoted)
		if embedded[lookupName] == nil {
			maps.Copy(fields, updates)
		}
	}

	// 4. Create initializing instance
	inst := &StructInstance{
		typeArgsRep:  reps,
		Def:          sDef,
		TypeArgs:     append([]string(nil), sDef.TypeArgs...),
		Fields:       fields,
		Embedded:     embedded,
		initializing: nothingDeferred,
	}

	// 5. Match arguments to init parameters and perform auto-binding for matching fields
	var argValues []Value
	posIdx := 0

	for _, param := range initParams {
		if param.IsVariadic {
			var rest []Value
			for p := posIdx; p < len(posArgs); p++ {
				var val Value
				if env.isForceDemand(posArgs[p]) {
					val = force(posArgs[p])
				} else if lit, ok := evalLiteral(posArgs[p]); ok {
					val = lit
				} else {
					val = env.newThunk(posArgs[p])
				}
				rest = append(rest, val)
			}
			tup := &TupleValue{Elements: rest}
			for _, fName := range sDef.FieldOrder {
				if fName == param.Name {
					fields[param.Name] = tup
					break
				}
			}
			argValues = append(argValues, rest...)
			break
		}

		var argExpr ast.Expr
		givenVal, isGiven := given[param.Name]
		if isGiven {
			// No expression: the value is shared with the outer constructor
		} else if expr, ok := namedArgs[param.Name]; ok {
			argExpr = expr
		} else if posIdx < len(posArgs) {
			argExpr = posArgs[posIdx]
			posIdx++
		}

		if argExpr != nil || isGiven {
			var val Value
			if isGiven {
				val = givenVal
			} else if env.isForceDemand(argExpr) {
				val = force(argExpr)
			} else if lit, ok := evalLiteral(argExpr); ok {
				val = lit
			} else {
				val = env.newThunk(argExpr)
			}
			argValues = append(argValues, val)

			// Auto-bind: if param name matches struct field, assign to fields
			for _, fName := range sDef.FieldOrder {
				if fName == param.Name {
					fields[param.Name] = val
					break
				}
			}
		} else if param.DefaultValue != nil {
			val := env.newThunk(param.DefaultValue)
			argValues = append(argValues, val)
			for _, fName := range sDef.FieldOrder {
				if fName == param.Name {
					fields[param.Name] = val
					break
				}
			}
		} else {
			argValues = append(argValues, &TupleValue{Elements: []Value{}})
		}
	}

	// Also check if any named args directly target fields that weren't in initParams
	for name, expr := range namedArgs {
		foundInParams := false
		for _, param := range initParams {
			if param.Name == name {
				foundInParams = true
				break
			}
		}
		if !foundInParams {
			for _, fName := range sDef.FieldOrder {
				if fName == name {
					fields[name] = env.newThunk(expr)
					break
				}
			}
		}
	}

	// An outer constructor can also pass values for fields that are not parameters
	for name, val := range others {
		if slices.Contains(sDef.FieldOrder, name) {
			fields[name] = val
		}
	}
	if len(deferred) > 0 {
		inst.initializing = make(map[string]deferredFields, len(deferred))
		for embName, updates := range deferred {
			_, fName := embeddedKeys(embName)
			inst.initializing[embName] = deferredFields{passed: fields[fName], fields: updates}
		}
	}

	// 6. Bind and invoke init
	closure := inst.bindMethod(initDef)
	_, err := env.invokeClosure(closure, argValues)
	if err != nil {
		return nil, err
	}

	// Synchronize embedded struct instances from fields if updated during init
	for _, embName := range sDef.EmbeddedNames {
		syncEmbedded(inst, embName)
	}

	// A passed embedded value gets the promoted fields passed with it, unless
	// init replaced it
	for _, embName := range sDef.EmbeddedNames {
		env.applyDeferred(inst, embName)
	}
	env.dropPromoted(sDef, fields, embedded)

	// 7. Freeze instance
	inst.initializing = nil
	if len(inst.TypeArgs) == 0 && len(sDef.TypeParams) > 0 {
		inferStructInstanceTypeArgs(inst)
	}
	fillEmbeddedTypeArgs(inst)
	return inst, nil
}

type eqPair struct {
	p1 any
	p2 any
}

func valuesEqualWithVisited(left, right Value, visitedPairs map[eqPair]bool, depth int) (bool, error) {
	eqVal, err := evalBinaryWithVisited("==", left, right, visitedPairs, depth)
	if err != nil {
		errMsg := err.Error()
		if strings.HasPrefix(errMsg, "unsupported binary operation") ||
			(typeNameOf(left) != typeNameOf(right) && strings.Contains(errMsg, "cannot access member '=='")) {
			return false, nil
		}
		return false, err
	}
	b, ok := eqVal.(BoolValue)
	if !ok {
		return false, fmt.Errorf("== operator must return Bool, got %v", eqVal)
	}
	return bool(b), nil
}

func evalBinary(op string, left, right Value) (Value, error) {
	return evalBinaryWithVisited(op, left, right, make(map[eqPair]bool), 0)
}

func evalBinaryWithVisited(op string, left, right Value, visitedPairs map[eqPair]bool, depth int) (Value, error) {
	// Nil comparison
	_, leftIsNil := left.(NilValue)
	_, rightIsNil := right.(NilValue)
	if leftIsNil || rightIsNil {
		if op == "==" {
			return BoolValue(leftIsNil && rightIsNil), nil
		}
		if op == "!=" {
			return BoolValue(leftIsNil != rightIsNil), nil
		}
	}

	// != is always desugared to !(x == y)
	if op == "!=" {
		eqVal, err := evalBinaryWithVisited("==", left, right, visitedPairs, depth)
		if err != nil {
			return nil, err
		}
		if bVal, ok := eqVal.(BoolValue); ok {
			return !bVal, nil
		}
		return nil, fmt.Errorf("== operator must return Bool, got %v", eqVal)
	}

	// Tuple operators (+, <<, ==, !=)
	if lt, ok := left.(*TupleValue); ok {
		switch op {
		case "+":
			rt, ok := right.(*TupleValue)
			if !ok {
				return nil, fmt.Errorf("cannot concatenate tuple and %s", typeNameOf(right))
			}
			newElems := append(append([]Value(nil), lt.Elements...), rt.Elements...)
			return &TupleValue{Elements: newElems, IsVariadic: lt.IsVariadic || rt.IsVariadic}, nil
		case "<<":
			newElems := append(append([]Value(nil), lt.Elements...), right)
			return &TupleValue{Elements: newElems, IsVariadic: lt.IsVariadic}, nil
		case "==":
			rt, ok := right.(*TupleValue)
			if !ok || len(lt.Elements) != len(rt.Elements) || lt.IsVariadic != rt.IsVariadic {
				return BoolValue(false), nil
			}
			if lt == rt {
				return BoolValue(true), nil
			}
			pair := eqPair{p1: lt, p2: rt}
			revPair := eqPair{p1: rt, p2: lt}
			if visitedPairs[pair] || visitedPairs[revPair] || depth > maxInspectDepth {
				return BoolValue(true), nil
			}
			visitedPairs[pair] = true
			defer delete(visitedPairs, pair)

			for i := range lt.Elements {
				eqVal, err := evalBinaryWithVisited("==", Force(lt.Elements[i]), Force(rt.Elements[i]), visitedPairs, depth+1)
				if err != nil {
					return nil, err
				}
				if b, ok := eqVal.(BoolValue); !ok || !bool(b) {
					return BoolValue(false), nil
				}
			}
			return BoolValue(true), nil
		}
	}

	// Dict equality (structural key-value comparison)
	if ld, ok := left.(*DictValue); ok && op == "==" {
		if rd, ok := right.(*DictValue); ok {
			if ld.Len() != rd.Len() {
				return BoolValue(false), nil
			}
			pair := eqPair{p1: ld, p2: rd}
			revPair := eqPair{p1: rd, p2: ld}
			if visitedPairs[pair] || visitedPairs[revPair] || depth > maxInspectDepth {
				return BoolValue(true), nil
			}
			visitedPairs[pair] = true
			defer delete(visitedPairs, pair)

			allEq := true
			var eqErr error
			ld.ForEach(func(dk DictKey, _ Value, lv Value) bool {
				rv, exists := rd.Get(dk)
				if !exists {
					allEq = false
					return false
				}
				eq, err := valuesEqualWithVisited(Force(lv), Force(rv), visitedPairs, depth+1)
				if err != nil {
					eqErr = err
					allEq = false
					return false
				}
				if !eq {
					allEq = false
					return false
				}
				return true
			})
			if eqErr != nil {
				return nil, eqErr
			}
			return BoolValue(allEq), nil
		}
	}

	// Custom operator methods on StructInstance
	if si, ok := left.(*StructInstance); ok {
		if fn, err := si.LookupMethod(op, 1); err == nil {
			return fn.Env.invokeClosure(fn, []Value{right})
		}
		if m, err := si.LookupMember(op); err == nil {
			forced := Force(m)
			if fn, ok := forced.(*Closure); ok {
				return fn.Env.invokeClosure(fn, []Value{right})
			}
			if bf, ok := forced.(*BuiltinFunc); ok {
				return bf.Fn([]Value{right})
			}
		}
		// Relational comparison fallback using < and == (Comparable)
		if _, hasLt := si.LookupMethod("<", 1); hasLt == nil {
			switch op {
			case "<=":
				// left <= right <=> (left < right) || (left == right)
				ltVal, errLt := evalBinary("<", left, right)
				if errLt == nil {
					if b, ok := ltVal.(BoolValue); ok && bool(b) {
						return BoolValue(true), nil
					}
					eqVal, errEq := evalBinary("==", left, right)
					if errEq == nil {
						if b, ok := eqVal.(BoolValue); ok {
							return b, nil
						}
					}
				}
			case ">":
				// left > right <=> right < left
				return evalBinary("<", right, left)
			case ">=":
				// left >= right <=> right <= left
				return evalBinary("<=", right, left)
			}
		}
	}

	// Numeric operations
	if li, ok := left.(IntValue); ok {
		if ri, ok := right.(IntValue); ok {
			switch op {
			case "+":
				return li.Add(ri), nil
			case "-":
				return li.Sub(ri), nil
			case "*":
				return li.Mul(ri), nil
			case "/":
				return li.Quo(ri)
			case "%":
				return li.Rem(ri)
			case "&":
				return li.And(ri), nil
			case "|":
				return li.Or(ri), nil
			case "^":
				return li.Xor(ri), nil
			case "<<":
				return li.Lsh(ri)
			case ">>":
				return li.Rsh(ri)
			case "==":
				return BoolValue(li.Equal(ri)), nil
			case "!=":
				return BoolValue(!li.Equal(ri)), nil
			case "<":
				return BoolValue(li.Cmp(ri) < 0), nil
			case "<=":
				return BoolValue(li.Cmp(ri) <= 0), nil
			case ">":
				return BoolValue(li.Cmp(ri) > 0), nil
			case ">=":
				return BoolValue(li.Cmp(ri) >= 0), nil
			}
		}
	}

	// Float operations
	if lf, ok := left.(FloatValue); ok {
		if rf, ok := right.(FloatValue); ok {
			switch op {
			case "+":
				return lf + rf, nil
			case "-":
				return lf - rf, nil
			case "*":
				return lf * rf, nil
			case "/":
				return lf / rf, nil
			case "==":
				return BoolValue(lf == rf), nil
			case "!=":
				return BoolValue(lf != rf), nil
			case "<":
				return BoolValue(lf < rf), nil
			case "<=":
				return BoolValue(lf <= rf), nil
			case ">":
				return BoolValue(lf > rf), nil
			case ">=":
				return BoolValue(lf >= rf), nil
			}
		}
	}

	// Regex =~ operator
	if op == "=~" {
		if ls, ok := left.(StringValue); ok {
			if rr, ok := right.(*RegexValue); ok {
				return rr.ExecMatch(string(ls)), nil
			}
		} else if lr, ok := left.(*RegexValue); ok {
			if rs, ok := right.(StringValue); ok {
				return lr.ExecMatch(string(rs)), nil
			}
		}
		return nil, fmt.Errorf("operator =~ expects String and Regex, got %s and %s", typeNameOf(left), typeNameOf(right))
	}

	// Regex equality
	if lr, ok := left.(*RegexValue); ok {
		if rr, ok := right.(*RegexValue); ok {
			switch op {
			case "==":
				return BoolValue(lr.Pattern == rr.Pattern && lr.Flags == rr.Flags), nil
			case "!=":
				return BoolValue(lr.Pattern != rr.Pattern || lr.Flags != rr.Flags), nil
			}
		}
	}

	// Match equality
	if lm, ok := left.(*MatchValue); ok {
		if rm, ok := right.(*MatchValue); ok {
			lm.EnsureSpans()
			rm.EnsureSpans()
			eq := lm.Target == rm.Target && lm.Regex.Pattern == rm.Regex.Pattern && lm.Regex.Flags == rm.Regex.Flags && len(lm.Spans) == len(rm.Spans)
			if eq {
				for i := range lm.Spans {
					if lm.Spans[i] != rm.Spans[i] {
						eq = false
						break
					}
				}
			}
			switch op {
			case "==":
				return BoolValue(eq), nil
			case "!=":
				return BoolValue(!eq), nil
			}
		}
	}

	// String concatenation & comparison
	if ls, ok := left.(StringValue); ok {
		if rs, ok := right.(StringValue); ok {
			switch op {
			case "+":
				return ls + rs, nil
			case "==":
				return BoolValue(ls == rs), nil
			case "!=":
				return BoolValue(ls != rs), nil
			case "<":
				return BoolValue(ls < rs), nil
			case "<=":
				return BoolValue(ls <= rs), nil
			case ">":
				return BoolValue(ls > rs), nil
			case ">=":
				return BoolValue(ls >= rs), nil
			}
		}
	}

	// Bytes concatenation & comparison
	if lb, ok := left.(BytesValue); ok {
		if rb, ok := right.(BytesValue); ok {
			switch op {
			case "+":
				return lb + rb, nil
			case "==":
				return BoolValue(lb == rb), nil
			case "!=":
				return BoolValue(lb != rb), nil
			case "<":
				return BoolValue(lb < rb), nil
			case "<=":
				return BoolValue(lb <= rb), nil
			case ">":
				return BoolValue(lb > rb), nil
			case ">=":
				return BoolValue(lb >= rb), nil
			}
		}
	}

	// Boolean operations
	if lb, ok := left.(BoolValue); ok {
		if rb, ok := right.(BoolValue); ok {
			switch op {
			case "&&":
				return BoolValue(bool(lb) && bool(rb)), nil
			case "||":
				return BoolValue(bool(lb) || bool(rb)), nil
			case "==":
				return BoolValue(lb == rb), nil
			case "!=":
				return BoolValue(lb != rb), nil
			}
		}
	}

	return nil, fmt.Errorf("unsupported binary operation %v %s %v", left, op, right)
}

func inspectString(s string) string {
	var sb strings.Builder
	sb.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			sb.WriteString(`\"`)
		case '\\':
			sb.WriteString(`\\`)
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			sb.WriteString(`\r`)
		case '\t':
			sb.WriteString(`\t`)
		default:
			sb.WriteRune(r)
		}
	}
	sb.WriteByte('"')
	return sb.String()
}

func lookupBuiltinMember(val Value, member string, optEnv ...*Environment) (Value, error) {
	var env *Environment
	if len(optEnv) > 0 {
		env = optEnv[0]
	}
	if member == "Inspect" {
		return &BuiltinFunc{
			Name: "Inspect",
			FuncType: &types.FuncType{
				Arg: &types.TupleType{Elems: []types.Type{}},
				Ret: types.TypeString,
			},
			Fn: func(args []Value) (Value, error) {
				if len(args) != 0 {
					return nil, fmt.Errorf("Inspect() takes 0 arguments, got %d", len(args))
				}
				return StringValue(InspectValue(val)), nil
			},
		}, nil
	}
	if member == "Type" {
		return &BuiltinFunc{
			Name: "Type",
			FuncType: &types.FuncType{
				Arg: &types.TupleType{Elems: []types.Type{}},
				Ret: types.TypeString,
			},
			Fn: func(args []Value) (Value, error) {
				if len(args) != 0 {
					return nil, fmt.Errorf("Type() takes 0 arguments, got %d", len(args))
				}
				return StringValue(typeNameOf(val)), nil
			},
		}, nil
	}
	if member == "Len" {
		switch v := val.(type) {
		case StringValue:
			return &BuiltinFunc{
				Name: "Len",
				FuncType: &types.FuncType{
					Arg: &types.TupleType{Elems: []types.Type{}},
					Ret: types.TypeInt,
				},
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Len() takes 0 arguments, got %d", len(args))
					}
					return NewIntValue(int64(utf8.RuneCountInString(string(v)))), nil
				},
			}, nil
		case BytesValue:
			return &BuiltinFunc{
				Name: "Len",
				FuncType: &types.FuncType{
					Arg: &types.TupleType{Elems: []types.Type{}},
					Ret: types.TypeInt,
				},
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Len() takes 0 arguments, got %d", len(args))
					}
					return NewIntValue(int64(len(v))), nil
				},
			}, nil
		case *TupleValue:
			return &BuiltinFunc{
				Name: "Len",
				FuncType: &types.FuncType{
					Arg: &types.TupleType{Elems: []types.Type{}},
					Ret: types.TypeInt,
				},
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Len() takes 0 arguments, got %d", len(args))
					}
					if v.IsVariadic {
						return NewIntValue(int64(-(len(v.Elements) + 1))), nil
					}
					return NewIntValue(int64(len(v.Elements))), nil
				},
			}, nil
		case *DictValue:
			return &BuiltinFunc{
				Name: "Len",
				FuncType: &types.FuncType{
					Arg: &types.TupleType{Elems: []types.Type{}},
					Ret: types.TypeInt,
				},
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Len() takes 0 arguments, got %d", len(args))
					}
					return NewIntValue(int64(v.Len())), nil
				},
			}, nil
		}
	}
	if member == "Ord" {
		if sv, ok := val.(StringValue); ok {
			bf := &BuiltinFunc{
				Name: "Ord",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Ord() takes 0 arguments, got %d", len(args))
					}
					s := string(sv)
					if len(s) == 0 {
						return nil, fmt.Errorf("Ord() on empty string")
					}
					r, size := utf8.DecodeRuneInString(s)
					if r == utf8.RuneError && size <= 1 {
						return nil, fmt.Errorf("Ord() invalid UTF-8 string")
					}
					return NewIntValue(int64(r)), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeString, "Ord"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
	}
	if member == "Chr" {
		if iv, ok := val.(IntValue); ok {
			bf := &BuiltinFunc{
				Name: "Chr",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Chr() takes 0 arguments, got %d", len(args))
					}
					n, ok := iv.Int64()
					if !ok || n < 0 || n > 0x10FFFF || (n >= 0xD800 && n <= 0xDFFF) {
						return nil, fmt.Errorf("Chr() code point %s out of valid Unicode range", iv.String())
					}
					return StringValue(string(rune(n))), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeInt, "Chr"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
	}
	if member == "TryChr" {
		if iv, ok := val.(IntValue); ok {
			bf := &BuiltinFunc{
				Name: "TryChr",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("TryChr() takes 0 arguments, got %d", len(args))
					}
					n, ok := iv.Int64()
					if !ok || n < 0 || n > 0x10FFFF || (n >= 0xD800 && n <= 0xDFFF) {
						return newSimpleError(env, fmt.Sprintf("TryChr() code point %s out of valid Unicode range", iv.String())), nil
					}
					return StringValue(string(rune(n))), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeInt, "TryChr"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
	}
	if member == "Bytes" {
		if sv, ok := val.(StringValue); ok {
			bf := &BuiltinFunc{
				Name: "Bytes",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Bytes() takes 0 arguments, got %d", len(args))
					}
					return BytesValue(string(sv)), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeString, "Bytes"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
		if bv, ok := val.(BytesValue); ok {
			bf := &BuiltinFunc{
				Name: "Bytes",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Bytes() takes 0 arguments, got %d", len(args))
					}
					return bv, nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeBytes, "Bytes"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
	}
	if member == "String" {
		if bv, ok := val.(BytesValue); ok {
			bf := &BuiltinFunc{
				Name: "String",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("String() takes 0 arguments, got %d", len(args))
					}
					b := []byte(bv)
					if !utf8.Valid(b) {
						return nil, fmt.Errorf("invalid UTF-8 byte sequence in Bytes.String()")
					}
					return StringValue(string(bv)), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeBytes, "String"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
		if iv, ok := val.(IntValue); ok {
			bf := &BuiltinFunc{
				Name: "String",
				Fn: func(args []Value) (Value, error) {
					radix := 10
					if len(args) == 1 {
						rVal := Force(args[0])
						rv, ok := rVal.(IntValue)
						if !ok {
							return nil, fmt.Errorf("String() radix must be an integer, got %s", typeNameOf(rVal))
						}
						rad, ok := rv.ToInt()
						if !ok {
							return nil, fmt.Errorf("unsupported radix %s (supported: 2, 8, 10, 16)", rv.String())
						}
						radix = rad
					} else if len(args) > 1 {
						return nil, fmt.Errorf("String() takes at most 1 argument, got %d", len(args))
					}

					if radix != 2 && radix != 8 && radix != 10 && radix != 16 {
						return nil, fmt.Errorf("unsupported radix %d (supported: 2, 8, 10, 16)", radix)
					}

					formatted, err := iv.Format(radix)
					if err != nil {
						return nil, err
					}
					return StringValue(formatted), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeInt, "String"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
	}
	if member == "Int" {
		if sv, ok := val.(StringValue); ok {
			bf := &BuiltinFunc{
				Name: "Int",
				Fn: func(args []Value) (Value, error) {
					radix := 10
					if len(args) == 1 {
						rVal := Force(args[0])
						iv, ok := rVal.(IntValue)
						if !ok {
							return nil, fmt.Errorf("Int() radix must be an integer, got %s", typeNameOf(rVal))
						}
						rad, ok := iv.ToInt()
						if !ok {
							return nil, fmt.Errorf("unsupported radix %s (supported: 2, 8, 10, 16)", iv.String())
						}
						radix = rad
					} else if len(args) > 1 {
						return nil, fmt.Errorf("Int() takes at most 1 argument, got %d", len(args))
					}

					if radix != 2 && radix != 8 && radix != 10 && radix != 16 {
						return nil, fmt.Errorf("unsupported radix %d (supported: 2, 8, 10, 16)", radix)
					}

					return parseStringToInt(string(sv), radix), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeString, "Int"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
		if fv, ok := val.(FloatValue); ok {
			bf := &BuiltinFunc{
				Name: "Int",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Int() takes 0 arguments, got %d", len(args))
					}
					return fv.ToInt()
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeFloat, "Int"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
		if iv, ok := val.(IntValue); ok {
			bf := &BuiltinFunc{
				Name: "Int",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Int() takes 0 arguments, got %d", len(args))
					}
					return iv, nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeInt, "Int"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
	}
	if member == "Float" {
		if iv, ok := val.(IntValue); ok {
			bf := &BuiltinFunc{
				Name: "Float",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Float() takes 0 arguments, got %d", len(args))
					}
					return FloatValue(iv.ToFloat()), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeInt, "Float"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
		if fv, ok := val.(FloatValue); ok {
			bf := &BuiltinFunc{
				Name: "Float",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Float() takes 0 arguments, got %d", len(args))
					}
					return fv, nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeFloat, "Float"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
	}
	if member == "Abs" {
		if iv, ok := val.(IntValue); ok {
			bf := &BuiltinFunc{
				Name: "Abs",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Abs() takes 0 arguments, got %d", len(args))
					}
					return iv.Abs(), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeInt, "Abs"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
		if fv, ok := val.(FloatValue); ok {
			bf := &BuiltinFunc{
				Name: "Abs",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Abs() takes 0 arguments, got %d", len(args))
					}
					return fv.Abs(), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeFloat, "Abs"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
	}
	if member == "Floor" {
		if iv, ok := val.(IntValue); ok {
			bf := &BuiltinFunc{
				Name: "Floor",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Floor() takes 0 arguments, got %d", len(args))
					}
					return iv, nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeInt, "Floor"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
		if fv, ok := val.(FloatValue); ok {
			bf := &BuiltinFunc{
				Name: "Floor",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Floor() takes 0 arguments, got %d", len(args))
					}
					return fv.Floor()
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeFloat, "Floor"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
	}
	if member == "Ceil" {
		if iv, ok := val.(IntValue); ok {
			bf := &BuiltinFunc{
				Name: "Ceil",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Ceil() takes 0 arguments, got %d", len(args))
					}
					return iv, nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeInt, "Ceil"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
		if fv, ok := val.(FloatValue); ok {
			bf := &BuiltinFunc{
				Name: "Ceil",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Ceil() takes 0 arguments, got %d", len(args))
					}
					return fv.Ceil()
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeFloat, "Ceil"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
	}
	if member == "Round" {
		if iv, ok := val.(IntValue); ok {
			bf := &BuiltinFunc{
				Name: "Round",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Round() takes 0 arguments, got %d", len(args))
					}
					return iv, nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeInt, "Round"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
		if fv, ok := val.(FloatValue); ok {
			bf := &BuiltinFunc{
				Name: "Round",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Round() takes 0 arguments, got %d", len(args))
					}
					return fv.Round()
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeFloat, "Round"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
	}
	if member == "IsNaN" {
		if fv, ok := val.(FloatValue); ok {
			bf := &BuiltinFunc{
				Name: "IsNaN",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("IsNaN() takes 0 arguments, got %d", len(args))
					}
					return fv.IsNaN(), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeFloat, "IsNaN"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
	}
	if member == "IsInfinite" {
		if fv, ok := val.(FloatValue); ok {
			bf := &BuiltinFunc{
				Name: "IsInfinite",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("IsInfinite() takes 0 arguments, got %d", len(args))
					}
					return fv.IsInfinite(), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeFloat, "IsInfinite"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
	}
	if member == "IsFinite" {
		if fv, ok := val.(FloatValue); ok {
			bf := &BuiltinFunc{
				Name: "IsFinite",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("IsFinite() takes 0 arguments, got %d", len(args))
					}
					return fv.IsFinite(), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeFloat, "IsFinite"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
	}
	if member == "Format" {
		if fv, ok := val.(FloatValue); ok {
			bf := &BuiltinFunc{
				Name: "Format",
				Fn: func(args []Value) (Value, error) {
					if len(args) > 2 {
						return nil, fmt.Errorf("Format() takes at most 2 arguments, got %d", len(args))
					}
					verb := "g"
					prec := -1
					if len(args) >= 1 {
						v, err := expectStringArg(args, 0, "Format")
						if err != nil {
							return nil, err
						}
						verb = v
					}
					if len(args) == 2 {
						p, err := expectIntArg(args, 1, "Format")
						if err != nil {
							return nil, err
						}
						prec = p
					}
					if len(verb) != 1 || !strings.ContainsRune("eEfgG", rune(verb[0])) {
						return nil, fmt.Errorf("Format() unsupported verb %q (supported: e, E, f, g, G)", verb)
					}
					if prec < -1 || prec > 10000 {
						return nil, fmt.Errorf("Format() precision out of range (-1..10000): %d", prec)
					}
					return StringValue(strconv.FormatFloat(float64(fv), verb[0], prec, 64)), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeFloat, "Format"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
	}
	if member == "IsValidString" {
		if bv, ok := val.(BytesValue); ok {
			bf := &BuiltinFunc{
				Name: "IsValidString",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("IsValidString() takes 0 arguments, got %d", len(args))
					}
					return BoolValue(utf8.Valid([]byte(bv))), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeBytes, "IsValidString"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
	}

	visitedTypes := make(map[any]bool)
	var typeOfValWithDepth func(v Value, depth int) types.Type
	typeOfValWithDepth = func(v Value, depth int) types.Type {
		if thunk, ok := v.(*Thunk); ok {
			if evaluated, isEval := PeekEvaluated(thunk); isEval {
				v = evaluated
			} else if thunk.InferredType != nil {
				if t, ok := thunk.InferredType.(types.Type); ok && t != nil && t != types.TypeUnknown && !types.ContainsSelfOrParam(t) {
					return t
				}
			}
		}
		switch val := v.(type) {
		case IntValue:
			return types.TypeInt
		case FloatValue:
			return types.TypeFloat
		case StringValue:
			return types.TypeString
		case BytesValue:
			return types.TypeBytes
		case BoolValue:
			return types.TypeBool
		case NilValue:
			return types.TypeNil
		case *RegexValue:
			return types.TypeRegex
		case *MatchValue:
			return types.TypeMatch
		case *TupleValue:
			if visitedTypes[val] || depth > 20 {
				return &types.TupleType{Elems: []types.Type{}}
			}
			visitedTypes[val] = true
			defer delete(visitedTypes, val)
			elems := make([]types.Type, len(val.Elements))
			for i, el := range val.Elements {
				elems[i] = typeOfValWithDepth(el, depth+1)
			}
			return &types.TupleType{Elems: elems, IsVariadic: val.IsVariadic}
		case *DictValue:
			if visitedTypes[val] || depth > 20 {
				return &types.DictType{Key: types.TypeUnknown, Value: types.TypeUnknown}
			}
			visitedTypes[val] = true
			defer delete(visitedTypes, val)
			var kList []types.Type
			var vList []types.Type
			val.ForEach(func(_ DictKey, origKey Value, v Value) bool {
				if origKey != nil {
					kList = append(kList, typeOfValWithDepth(origKey, depth+1))
				}
				vList = append(vList, typeOfValWithDepth(v, depth+1))
				return true
			})
			var kT types.Type = types.TypeUnknown
			if len(kList) > 0 {
				kT = types.NewUnionType(kList...)
			}
			var vT types.Type = types.TypeUnknown
			if len(vList) > 0 {
				vT = types.NewUnionType(vList...)
			}
			return &types.DictType{Key: kT, Value: vT}
		default:
			return types.TypeUnknown
		}
	}
	typeOfVal := func(v Value) types.Type {
		return typeOfValWithDepth(v, 0)
	}

	// Operator methods on built-in types
	switch member {
	case "==":
		switch val.(type) {
		case IntValue, FloatValue, StringValue, BytesValue, BoolValue, NilValue, *TupleValue, *DictValue, *RegexValue, *MatchValue:
			bf := &BuiltinFunc{
				Name: "==",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 1 {
						return nil, fmt.Errorf("== takes 1 argument, got %d", len(args))
					}
					return evalBinary("==", val, Force(args[0]))
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(typeOfVal(val), "=="); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}

	case "<", "<=", ">", ">=":
		switch val.(type) {
		case IntValue, FloatValue, StringValue, BytesValue:
			bf := &BuiltinFunc{
				Name: member,
				Fn: func(args []Value) (Value, error) {
					if len(args) != 1 {
						return nil, fmt.Errorf("%s takes 1 argument, got %d", member, len(args))
					}
					return evalBinary(member, val, Force(args[0]))
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(typeOfVal(val), member); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}

	case "+", "-":
		switch val.(type) {
		case IntValue, FloatValue:
			bf := &BuiltinFunc{
				Name: member,
				Fn: func(args []Value) (Value, error) {
					if len(args) == 0 {
						if member == "+" {
							return val, nil
						}
						if iv, ok := val.(IntValue); ok {
							return iv.Neg(), nil
						}
						if fv, ok := val.(FloatValue); ok {
							return -fv, nil
						}
					} else if len(args) == 1 {
						return evalBinary(member, val, Force(args[0]))
					}
					return nil, fmt.Errorf("%s takes 0 or 1 argument, got %d", member, len(args))
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(typeOfVal(val), member); ok {
				bf.FuncType = sig
			}
			return bf, nil
		case StringValue, BytesValue:
			if member == "+" {
				bf := &BuiltinFunc{
					Name: "+",
					Fn: func(args []Value) (Value, error) {
						if len(args) != 1 {
							return nil, fmt.Errorf("+ takes 1 argument, got %d", len(args))
						}
						return evalBinary("+", val, Force(args[0]))
					},
				}
				if sig, ok := types.LookupBuiltinTypeMethod(typeOfVal(val), "+"); ok {
					bf.FuncType = sig
				}
				return bf, nil
			}
		case *TupleValue:
			if member == "+" {
				bf := &BuiltinFunc{
					Name: "+",
					Fn: func(args []Value) (Value, error) {
						if len(args) != 1 {
							return nil, fmt.Errorf("+ takes 1 argument, got %d", len(args))
						}
						return evalBinary("+", val, Force(args[0]))
					},
				}
				if sig, ok := types.LookupBuiltinTypeMethod(typeOfVal(val), "+"); ok {
					bf.FuncType = sig
				}
				return bf, nil
			}
		}

	case "*", "/", "%":
		switch val.(type) {
		case IntValue:
			bf := &BuiltinFunc{
				Name: member,
				Fn: func(args []Value) (Value, error) {
					if len(args) != 1 {
						return nil, fmt.Errorf("%s takes 1 argument, got %d", member, len(args))
					}
					return evalBinary(member, val, Force(args[0]))
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeInt, member); ok {
				bf.FuncType = sig
			}
			return bf, nil
		case FloatValue:
			if member == "*" || member == "/" {
				bf := &BuiltinFunc{
					Name: member,
					Fn: func(args []Value) (Value, error) {
						if len(args) != 1 {
							return nil, fmt.Errorf("%s takes 1 argument, got %d", member, len(args))
						}
						return evalBinary(member, val, Force(args[0]))
					},
				}
				if sig, ok := types.LookupBuiltinTypeMethod(types.TypeFloat, member); ok {
					bf.FuncType = sig
				}
				return bf, nil
			}
		}

	case "~":
		if iv, ok := val.(IntValue); ok {
			bf := &BuiltinFunc{
				Name: "~",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("~ takes 0 arguments, got %d", len(args))
					}
					return iv.Not(), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeInt, "~"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}

	case "&", "|", "^", ">>":
		if _, ok := val.(IntValue); ok {
			bf := &BuiltinFunc{
				Name: member,
				Fn: func(args []Value) (Value, error) {
					if len(args) != 1 {
						return nil, fmt.Errorf("%s takes 1 argument, got %d", member, len(args))
					}
					return evalBinary(member, val, Force(args[0]))
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeInt, member); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}

	case "<<":
		if _, ok := val.(IntValue); ok {
			bf := &BuiltinFunc{
				Name: member,
				Fn: func(args []Value) (Value, error) {
					if len(args) != 1 {
						return nil, fmt.Errorf("%s takes 1 argument, got %d", member, len(args))
					}
					return evalBinary(member, val, Force(args[0]))
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeInt, member); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
		if tt, ok := val.(*TupleValue); ok {
			bf := &BuiltinFunc{
				Name: "<<",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 1 {
						return nil, fmt.Errorf("<< takes 1 argument, got %d", len(args))
					}
					newElems := append(append([]Value(nil), tt.Elements...), args[0])
					return &TupleValue{Elements: newElems, IsVariadic: tt.IsVariadic}, nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(typeOfVal(val), "<<"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}

	case "Append":
		if tt, ok := val.(*TupleValue); ok {
			bf := &BuiltinFunc{
				Name: member,
				Fn: func(args []Value) (Value, error) {
					if len(args) == 0 {
						return nil, fmt.Errorf("%s takes at least 1 argument, got 0", member)
					}
					var elemToAppend Value
					if len(args) == 1 {
						elemToAppend = args[0]
					} else {
						elemToAppend = &TupleValue{Elements: append([]Value(nil), args...)}
					}
					newElems := append(append([]Value(nil), tt.Elements...), elemToAppend)
					return &TupleValue{Elements: newElems, IsVariadic: tt.IsVariadic}, nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(typeOfVal(val), "Append"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}

	case "Prepend":
		if tt, ok := val.(*TupleValue); ok {
			bf := &BuiltinFunc{
				Name: "Prepend",
				Fn: func(args []Value) (Value, error) {
					if len(args) == 0 {
						return nil, fmt.Errorf("Prepend takes at least 1 argument, got 0")
					}
					var elemToPrepend Value
					if len(args) == 1 {
						elemToPrepend = args[0]
					} else {
						elemToPrepend = &TupleValue{Elements: append([]Value(nil), args...)}
					}
					newElems := append([]Value{elemToPrepend}, tt.Elements...)
					return &TupleValue{Elements: newElems, IsVariadic: tt.IsVariadic}, nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(typeOfVal(val), "Prepend"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}

	case "Concat":
		if tt, ok := val.(*TupleValue); ok {
			bf := &BuiltinFunc{
				Name: "Concat",
				Fn: func(args []Value) (Value, error) {
					if len(args) < 1 {
						return nil, fmt.Errorf("Concat takes at least 1 argument, got 0")
					}
					newElems := append([]Value(nil), tt.Elements...)
					isVariadic := tt.IsVariadic
					for i, arg := range args {
						forced := Force(arg)
						otherT, ok := forced.(*TupleValue)
						if !ok {
							return nil, fmt.Errorf("Concat argument %d must be a tuple, got %s", i+1, typeNameOf(forced))
						}
						newElems = append(newElems, otherT.Elements...)
						if otherT.IsVariadic {
							isVariadic = true
						}
					}
					return &TupleValue{Elements: newElems, IsVariadic: isVariadic}, nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(typeOfVal(val), "Concat"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}

	case "Slice":
		if tt, ok := val.(*TupleValue); ok {
			bf := &BuiltinFunc{
				Name: "Slice",
				Fn: func(args []Value) (Value, error) {
					if len(args) < 1 || len(args) > 2 {
						return nil, fmt.Errorf("Slice takes 1 or 2 arguments, got %d", len(args))
					}
					startVal := Force(args[0])
					sInt, ok := startVal.(IntValue)
					if !ok {
						return nil, fmt.Errorf("Slice start index must be an integer, got %s", typeNameOf(startVal))
					}
					if tt.IsVariadic && sInt.Cmp(NewIntValue(0)) < 0 {
						return nil, fmt.Errorf("cannot use negative index on infinite tuple: %s", sInt.String())
					}
					var endVal Value
					var eInt IntValue
					if len(args) == 2 {
						endVal = Force(args[1])
						ei, ok := endVal.(IntValue)
						if !ok {
							return nil, fmt.Errorf("Slice end index must be an integer, got %s", typeNameOf(endVal))
						}
						eInt = ei
						if tt.IsVariadic && eInt.Cmp(NewIntValue(0)) < 0 {
							return nil, fmt.Errorf("cannot use negative index on infinite tuple: %s", eInt.String())
						}
					}

					if tt.IsVariadic {
						sIdx64, ok := sInt.ToInt()
						if !ok {
							if sInt.Cmp(NewIntValue(0)) < 0 {
								sIdx64 = 0
							} else {
								sIdx64 = len(tt.Elements)
							}
						}
						sIdx := sIdx64
						if sIdx < 0 {
							sIdx = 0
						}
						if len(args) == 1 {
							var newElems []Value
							if sIdx < len(tt.Elements) {
								newElems = append([]Value(nil), tt.Elements[sIdx:]...)
							} else if len(tt.Elements) > 0 {
								newElems = []Value{tt.Elements[len(tt.Elements)-1]}
							}
							return &TupleValue{Elements: newElems, IsVariadic: true}, nil
						}
						eIdx64, ok := eInt.ToInt()
						if !ok {
							if eInt.Cmp(NewIntValue(0)) < 0 {
								eIdx64 = 0
							} else {
								eIdx64 = sIdx
							}
						}
						eIdx := eIdx64
						if eIdx < sIdx {
							eIdx = sIdx
						}
						var newElems []Value
						for i := sIdx; i < eIdx; i++ {
							if i < len(tt.Elements) {
								newElems = append(newElems, tt.Elements[i])
							} else if len(tt.Elements) > 0 {
								newElems = append(newElems, tt.Elements[len(tt.Elements)-1])
							}
						}
						return &TupleValue{Elements: newElems, IsVariadic: false}, nil
					}

					n := len(tt.Elements)
					sIdx64, ok := sInt.ToInt()
					if !ok {
						if sInt.Cmp(NewIntValue(0)) < 0 {
							sIdx64 = 0
						} else {
							sIdx64 = n
						}
					}
					sIdx := sIdx64
					if sIdx < 0 {
						sIdx = n + sIdx
					}
					if sIdx < 0 {
						sIdx = 0
					}
					if sIdx > n {
						sIdx = n
					}

					eIdx := n
					if len(args) == 2 {
						eIdx64, ok := eInt.ToInt()
						if !ok {
							if eInt.Cmp(NewIntValue(0)) < 0 {
								eIdx64 = 0
							} else {
								eIdx64 = n
							}
						}
						eIdx = eIdx64
						if eIdx < 0 {
							eIdx = n + eIdx
						}
						if eIdx < 0 {
							eIdx = 0
						}
						if eIdx > n {
							eIdx = n
						}
					}
					if eIdx < sIdx {
						eIdx = sIdx
					}
					return &TupleValue{Elements: append([]Value(nil), tt.Elements[sIdx:eIdx]...)}, nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(typeOfVal(val), "Slice"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}

	case "[]":
		switch t := val.(type) {
		case StringValue:
			bf := &BuiltinFunc{
				Name: "[]",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 1 {
						return nil, fmt.Errorf("[] takes 1 argument, got %d", len(args))
					}
					return indexStringRune(string(t), Force(args[0]))
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeString, "[]"); ok {
				bf.FuncType = sig
			}
			return bf, nil

		case BytesValue:
			bf := &BuiltinFunc{
				Name: "[]",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 1 {
						return nil, fmt.Errorf("[] takes 1 argument, got %d", len(args))
					}
					idxVal := Force(args[0])
					i, ok := idxVal.(IntValue)
					if !ok {
						return nil, fmt.Errorf("bytes index must be Int, got %v", idxVal)
					}
					data := []byte(t)
					idx, ok := i.ToInt()
					if !ok {
						return nil, fmt.Errorf("bytes index out of bounds: %s (len %d)", i.String(), len(data))
					}
					if idx < 0 {
						idx = len(data) + idx
					}
					if idx < 0 || idx >= len(data) {
						return nil, fmt.Errorf("bytes index out of bounds: %s (len %d)", i.String(), len(data))
					}
					return NewIntValue(int64(data[idx])), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeBytes, "[]"); ok {
				bf.FuncType = sig
			}
			return bf, nil

		case *TupleValue:
			bf := &BuiltinFunc{
				Name: "[]",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 1 {
						return nil, fmt.Errorf("[] takes 1 argument, got %d", len(args))
					}
					idxVal := Force(args[0])
					i, ok := idxVal.(IntValue)
					if !ok {
						return nil, fmt.Errorf("tuple index must be Int, got %v", idxVal)
					}
					idx, ok := i.ToInt()
					if !ok {
						return nil, fmt.Errorf("tuple index out of bounds: %s (len %d)", i.String(), len(t.Elements))
					}
					if idx < 0 {
						if t.IsVariadic {
							return nil, fmt.Errorf("cannot use negative index on infinite tuple: %s", i.String())
						}
						idx = len(t.Elements) + idx
					}
					if idx < 0 || idx >= len(t.Elements) {
						if t.IsVariadic && len(t.Elements) > 0 && idx >= len(t.Elements) {
							return Force(t.Elements[len(t.Elements)-1]), nil
						}
						return nil, fmt.Errorf("tuple index out of bounds: %s (len %d)", i.String(), len(t.Elements))
					}
					return Force(t.Elements[idx]), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(typeOfVal(val), "[]"); ok {
				bf.FuncType = sig
			} else {
				bf.FuncType = &types.FuncType{
					Arg: &types.TupleType{Elems: []types.Type{types.TypeInt}},
					Ret: types.TypeUnknown,
				}
			}
			return bf, nil

		case *DictValue:
			bf := &BuiltinFunc{
				Name: "[]",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 1 {
						return nil, fmt.Errorf("[] takes 1 argument, got %d", len(args))
					}
					idxVal := Force(args[0])
					dk, err := TryMakeDictKey(idxVal)
					if err != nil {
						return nil, err
					}
					if v, ok := t.Get(dk); ok {
						return Force(v), nil
					}
					return nil, fmt.Errorf("key not found in dict: %s", idxVal.String())
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(typeOfVal(val), "[]"); ok {
				bf.FuncType = sig
			} else {
				bf.FuncType = &types.FuncType{
					Arg: &types.TupleType{Elems: []types.Type{types.TypeUnknown}},
					Ret: types.TypeUnknown,
				}
			}
			return bf, nil
		}
	}

	// Regex methods
	if rv, ok := val.(*RegexValue); ok {
		switch member {
		case "Pattern":
			bf := &BuiltinFunc{
				Name: "Pattern",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Pattern takes 0 arguments, got %d", len(args))
					}
					return StringValue(rv.Pattern), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeRegex, "Pattern"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		case "Flags":
			bf := &BuiltinFunc{
				Name: "Flags",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Flags takes 0 arguments, got %d", len(args))
					}
					return StringValue(rv.Flags), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeRegex, "Flags"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		case "Test":
			bf := &BuiltinFunc{
				Name: "Test",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 1 {
						return nil, fmt.Errorf("Test takes 1 argument, got %d", len(args))
					}
					sVal := Force(args[0])
					sv, ok := sVal.(StringValue)
					if !ok {
						return nil, fmt.Errorf("Test argument must be String, got %s", typeNameOf(sVal))
					}
					return BoolValue(rv.Re.MatchString(string(sv))), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeRegex, "Test"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		case "Match":
			bf := &BuiltinFunc{
				Name: "Match",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 1 {
						return nil, fmt.Errorf("Match takes 1 argument, got %d", len(args))
					}
					sVal := Force(args[0])
					sv, ok := sVal.(StringValue)
					if !ok {
						return nil, fmt.Errorf("Match argument must be String, got %s", typeNameOf(sVal))
					}
					return rv.ExecMatch(string(sv)), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeRegex, "Match"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		case "MatchAt":
			bf := &BuiltinFunc{
				Name: "MatchAt",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 2 {
						return nil, fmt.Errorf("MatchAt takes 2 arguments, got %d", len(args))
					}
					sv, err := expectStringArg(args, 0, "MatchAt")
					if err != nil {
						return nil, err
					}
					off, err := expectIntArg(args, 1, "MatchAt")
					if err != nil {
						return nil, err
					}
					return rv.ExecMatchAt(sv, off)
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeRegex, "MatchAt"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		case "FindAll":
			bf := &BuiltinFunc{
				Name: "FindAll",
				Fn: func(args []Value) (Value, error) {
					if len(args) < 1 || len(args) > 2 {
						return nil, fmt.Errorf("FindAll takes 1 or 2 arguments, got %d", len(args))
					}
					sVal := Force(args[0])
					sv, ok := sVal.(StringValue)
					if !ok {
						return nil, fmt.Errorf("FindAll target must be String, got %s", typeNameOf(sVal))
					}
					n := -1
					if len(args) == 2 {
						nVal := Force(args[1])
						iv, ok := nVal.(IntValue)
						if !ok {
							return nil, fmt.Errorf("FindAll count must be Int, got %s", typeNameOf(nVal))
						}
						i64, ok := iv.ToInt()
						if !ok {
							i64 = 0
						}
						n = i64
					}
					return rv.ExecFindAll(string(sv), n), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeRegex, "FindAll"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		case "Replace":
			bf := &BuiltinFunc{
				Name: "Replace",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 2 {
						return nil, fmt.Errorf("Replace takes 2 arguments, got %d", len(args))
					}
					sVal := Force(args[0])
					sv, ok := sVal.(StringValue)
					if !ok {
						return nil, fmt.Errorf("Replace target must be String, got %s", typeNameOf(sVal))
					}
					rVal := Force(args[1])
					rvRepl, ok := rVal.(StringValue)
					if !ok {
						return nil, fmt.Errorf("Replace replacement must be String, got %s", typeNameOf(rVal))
					}
					return StringValue(rv.ReplaceFirst(string(sv), string(rvRepl))), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeRegex, "Replace"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		case "ReplaceAll":
			bf := &BuiltinFunc{
				Name: "ReplaceAll",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 2 {
						return nil, fmt.Errorf("ReplaceAll takes 2 arguments, got %d", len(args))
					}
					sVal := Force(args[0])
					sv, ok := sVal.(StringValue)
					if !ok {
						return nil, fmt.Errorf("ReplaceAll target must be String, got %s", typeNameOf(sVal))
					}
					rVal := Force(args[1])
					rvRepl, ok := rVal.(StringValue)
					if !ok {
						return nil, fmt.Errorf("ReplaceAll replacement must be String, got %s", typeNameOf(rVal))
					}
					return StringValue(rv.Re.ReplaceAllString(string(sv), string(rvRepl))), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeRegex, "ReplaceAll"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		case "Split":
			bf := &BuiltinFunc{
				Name: "Split",
				Fn: func(args []Value) (Value, error) {
					if len(args) < 1 || len(args) > 2 {
						return nil, fmt.Errorf("Split takes 1 or 2 arguments, got %d", len(args))
					}
					sVal := Force(args[0])
					sv, ok := sVal.(StringValue)
					if !ok {
						return nil, fmt.Errorf("Split target must be String, got %s", typeNameOf(sVal))
					}
					n := -1
					if len(args) == 2 {
						nVal := Force(args[1])
						iv, ok := nVal.(IntValue)
						if !ok {
							return nil, fmt.Errorf("Split count must be Int, got %s", typeNameOf(nVal))
						}
						i64, ok := iv.ToInt()
						if !ok {
							i64 = 0
						}
						n = i64
					}
					parts := rv.Re.Split(string(sv), n)
					elems := make([]Value, len(parts))
					for i, p := range parts {
						elems[i] = StringValue(p)
					}
					return &TupleValue{Elements: elems}, nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeRegex, "Split"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		case "=~":
			bf := &BuiltinFunc{
				Name: "=~",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 1 {
						return nil, fmt.Errorf("=~ takes 1 argument, got %d", len(args))
					}
					sVal := Force(args[0])
					sv, ok := sVal.(StringValue)
					if !ok {
						return nil, fmt.Errorf("=~ argument must be String, got %s", typeNameOf(sVal))
					}
					return rv.ExecMatch(string(sv)), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeRegex, "=~"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
	}

	// String =~ operator method
	if sv, ok := val.(StringValue); ok && member == "=~" {
		bf := &BuiltinFunc{
			Name: "=~",
			Fn: func(args []Value) (Value, error) {
				if len(args) != 1 {
					return nil, fmt.Errorf("=~ takes 1 argument, got %d", len(args))
				}
				rVal := Force(args[0])
				rv, ok := rVal.(*RegexValue)
				if !ok {
					return nil, fmt.Errorf("=~ argument must be Regex, got %s", typeNameOf(rVal))
				}
				return rv.ExecMatch(string(sv)), nil
			},
		}
		if sig, ok := types.LookupBuiltinTypeMethod(types.TypeString, "=~"); ok {
			bf.FuncType = sig
		}
		return bf, nil
	}

	// Match methods
	if mv, ok := val.(*MatchValue); ok {
		switch member {
		case "Len":
			bf := &BuiltinFunc{
				Name: "Len",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Len takes 0 arguments, got %d", len(args))
					}
					return NewIntValue(int64(len(mv.Groups))), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeMatch, "Len"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		case "Group":
			bf := &BuiltinFunc{
				Name: "Group",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 1 {
						return nil, fmt.Errorf("Group takes 1 argument, got %d", len(args))
					}
					kVal := Force(args[0])
					if iv, ok := kVal.(IntValue); ok {
						idx, ok := iv.ToInt()
						if !ok {
							return NilValue{}, nil
						}
						if idx < 0 {
							idx = len(mv.Groups) + idx
						}
						if idx < 0 || idx >= len(mv.Groups) {
							return NilValue{}, nil
						}
						return mv.Groups[idx], nil
					}
					if sv, ok := kVal.(StringValue); ok {
						v, ok := mv.Names[string(sv)]
						if !ok {
							return NilValue{}, nil
						}
						return v, nil
					}
					return nil, fmt.Errorf("Group key must be Int or String, got %s", typeNameOf(kVal))
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeMatch, "Group"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		case "Groups":
			bf := &BuiltinFunc{
				Name: "Groups",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Groups takes 0 arguments, got %d", len(args))
					}
					var groupsSlice []Value
					if len(mv.Groups) > 1 {
						groupsSlice = append([]Value(nil), mv.Groups[1:]...)
					} else {
						groupsSlice = []Value{}
					}
					return &TupleValue{Elements: groupsSlice}, nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeMatch, "Groups"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		case "NamedGroups":
			bf := &BuiltinFunc{
				Name: "NamedGroups",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("NamedGroups takes 0 arguments, got %d", len(args))
					}
					d := NewEmptyDict()
					for name, v := range mv.Names {
						dk := DictKey{Type: "String", Key: name}
						d = d.Set(dk, StringValue(name), v)
					}
					return d, nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeMatch, "NamedGroups"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		case "Start":
			return matchSpanMethod(mv, "Start", false, "Start"), nil
		case "End":
			return matchSpanMethod(mv, "End", false, "End"), nil
		case "Span":
			return matchSpanMethod(mv, "Span", false, "Span"), nil
		case "ByteStart":
			return matchSpanMethod(mv, "ByteStart", true, "Start"), nil
		case "ByteEnd":
			return matchSpanMethod(mv, "ByteEnd", true, "End"), nil
		case "ByteSpan":
			return matchSpanMethod(mv, "ByteSpan", true, "Span"), nil
		case "Text":
			bf := &BuiltinFunc{
				Name: "Text",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Text takes 0 arguments, got %d", len(args))
					}
					if len(mv.Groups) > 0 {
						if sv, ok := mv.Groups[0].(StringValue); ok {
							return sv, nil
						}
					}
					return StringValue(""), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeMatch, "Text"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		case "Target":
			bf := &BuiltinFunc{
				Name: "Target",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Target takes 0 arguments, got %d", len(args))
					}
					return StringValue(mv.Target), nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeMatch, "Target"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		case "Regex":
			bf := &BuiltinFunc{
				Name: "Regex",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 0 {
						return nil, fmt.Errorf("Regex takes 0 arguments, got %d", len(args))
					}
					return mv.Regex, nil
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeMatch, "Regex"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		case "[]":
			bf := &BuiltinFunc{
				Name: "[]",
				Fn: func(args []Value) (Value, error) {
					if len(args) != 1 {
						return nil, fmt.Errorf("[] takes 1 argument, got %d", len(args))
					}
					idxVal := Force(args[0])
					if iv, ok := idxVal.(IntValue); ok {
						idx, ok := iv.ToInt()
						if !ok {
							return nil, fmt.Errorf("match group index out of bounds: %s (len %d)", iv.String(), len(mv.Groups))
						}
						if idx < 0 {
							idx = len(mv.Groups) + idx
						}
						if idx < 0 || idx >= len(mv.Groups) {
							return nil, fmt.Errorf("match group index out of bounds: %d (len %d)", idx, len(mv.Groups))
						}
						return mv.Groups[idx], nil
					}
					if sv, ok := idxVal.(StringValue); ok {
						v, ok := mv.Names[string(sv)]
						if !ok {
							return nil, fmt.Errorf("unknown capture group name: %s", string(sv))
						}
						return v, nil
					}
					return nil, fmt.Errorf("match index must be Int or String, got %s", typeNameOf(idxVal))
				},
			}
			if sig, ok := types.LookupBuiltinTypeMethod(types.TypeMatch, "[]"); ok {
				bf.FuncType = sig
			}
			return bf, nil
		}
	}

	switch v := val.(type) {
	case StringValue:
		if fnVal, ok := lookupStringMethod(v, member, env); ok {
			return fnVal, nil
		}
	case BytesValue:
		if fnVal, ok := lookupBytesMethod(v, member, env); ok {
			return fnVal, nil
		}
	case *DictValue:
		if fnVal, ok := lookupDictMethod(v, member, typeOfVal(val)); ok {
			return fnVal, nil
		}
	case *TupleValue:
		if fnVal, ok := lookupTupleMethod(v, member, typeOfVal(val), env); ok {
			return fnVal, nil
		}
	}

	return nil, fmt.Errorf("cannot access member '%s' on %s value: %v", member, typeNameOf(val), val)
}

func isValidDigitForRadix(c byte, radix int) bool {
	switch radix {
	case 2:
		return c == '0' || c == '1'
	case 8:
		return c >= '0' && c <= '7'
	case 10:
		return c >= '0' && c <= '9'
	case 16:
		return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
	default:
		return false
	}
}

func parseStringToInt(s string, radix int) IntValue {
	s = strings.TrimSpace(s)
	if len(s) == 0 {
		return NewIntValue(0)
	}
	start := 0
	if s[0] == '+' || s[0] == '-' {
		start = 1
	}
	end := start
	for end < len(s) {
		c := s[end]
		if !isValidDigitForRadix(c, radix) {
			break
		}
		end++
	}
	if end == start {
		return NewIntValue(0)
	}
	sub := s[:end]
	v, err := strconv.ParseInt(sub, radix, 64)
	if err != nil {
		if strings.Contains(err.Error(), "value out of range") {
			z, ok := new(big.Int).SetString(sub, radix)
			if ok {
				return NewIntValueFromBig(z)
			}
		}
		return NewIntValue(0)
	}
	return NewIntValue(v)
}

func hasTopLevelComma(s string) bool {
	return ast.HasTopLevelComma(s)
}

func checkValueMatchesType(val Value, typeAnnot string, optEnv ...*Environment) bool {
	return checkValueMatchesTypeObserved(val, typeAnnot, nil, optEnv...)
}

// observed is a conservative nominal-pattern check on the original annotation.
// It cannot force any values; the legacy checker retains its demand behavior.
func checkValueMatchesTypeObserved(val Value, typeAnnot string, observed func(Value, string) (bool, bool), optEnv ...*Environment) bool {
	typeAnnot = strings.TrimSpace(typeAnnot)
	if typeAnnot == "" {
		return true
	}

	original := typeAnnot
	if observed != nil {
		if yes, known := observed(val, original); known {
			return yes
		}
	}

	if strings.Contains(typeAnnot, "Self") && len(optEnv) > 0 && optEnv[0] != nil {
		if selfVal, found := optEnv[0].Get("self"); found && selfVal != nil {
			forcedSelf := Force(selfVal)
			selfTypeName := typeNameOf(forcedSelf)
			if si, ok := forcedSelf.(*StructInstance); ok && len(si.TypeArgs) > 0 {
				selfTypeName = fmt.Sprintf("%s[%s]", si.Def.Name, strings.Join(si.TypeArgs, ", "))
			}
			if selfTypeName != "" && selfTypeName != "Unknown" {
				typeAnnot = substituteTypeString(typeAnnot, map[string]string{"Self": selfTypeName})
			}
		}
	}
	// Replace type parameters of the enclosing generic function or struct
	// with the type arguments bound at runtime.
	if len(optEnv) > 0 && optEnv[0] != nil {
		typeAnnot = strings.TrimSpace(optEnv[0].substituteTypeParams(typeAnnot))
	}

	substituted := unwrapPatternGrouping(typeAnnot)
	typeAnnot = substituted
	if observed != nil {
		raw := unwrapPatternGrouping(original)
		if raw != original {
			if yes, known := observed(val, raw); known {
				return yes
			}
		}
		// The lexical pattern tree is traversed before string substitution can
		// erase the origin of a parameter. Each leaf still uses the legacy
		// substitution if it has no usable evidence. Retain substituted text
		// for the legacy thunk-overlap and demand check at composite nodes.
		if len(splitPatternUnion(raw)) > 0 || ast.HasEnclosingDelims(raw, '(', ')') || ast.HasEnclosingDelims(raw, '{', '}') {
			typeAnnot = raw
		} else if raw != substituted {
			observed = nil
		}
	}
	if unionParts := splitPatternUnion(typeAnnot); len(unionParts) > 0 {
		for _, p := range unionParts {
			if checkValueMatchesTypeObserved(val, strings.TrimSpace(p), observed, optEnv...) {
				return true
			}
		}
		return false
	}

	if thunk, ok := val.(*Thunk); ok {
		if evaluated, isEval := PeekEvaluated(thunk); isEval {
			val = evaluated
		} else {
			if !checkThunkInferredType(thunk, substituted, optEnv...) {
				return false
			}
			if requiresRuntimeValueCheck(substituted) {
				val = Force(thunk)
			} else {
				return true
			}
		}
	}

	if strings.HasPrefix(typeAnnot, "/") {
		annotRunes := []rune(typeAnnot)
		if ast.SkipRegexInTypeAnnot(annotRunes, 0) == len(annotRunes) {
			lastSlash := strings.LastIndex(typeAnnot, "/")
			if lastSlash > 0 {
				rawPat := typeAnnot[1:lastSlash]
				flags := typeAnnot[lastSlash+1:]
				pat := ast.UnescapeRegexPattern(rawPat)
				rv, err := CompileRegex(pat, flags)
				if err == nil {
					if sv, ok := val.(StringValue); ok {
						return rv.Re.MatchString(string(sv))
					}
				}
			}
		}
		return false
	}

	switch typeAnnot {
	case "_", "Unknown":
		return true
	case "Nil", "nil":
		_, ok := val.(NilValue)
		return ok
	case "true":
		b, ok := val.(BoolValue)
		return ok && bool(b)
	case "false":
		b, ok := val.(BoolValue)
		return ok && !bool(b)
	case "Int":
		_, ok := val.(IntValue)
		return ok
	case "Float":
		_, ok := val.(FloatValue)
		return ok
	case "String":
		_, ok := val.(StringValue)
		return ok
	case "Bytes":
		_, ok := val.(BytesValue)
		return ok
	case "Bool":
		_, ok := val.(BoolValue)
		return ok
	case "Tuple":
		_, ok := val.(*TupleValue)
		return ok
	case "Dict":
		_, ok := val.(*DictValue)
		return ok
	case "Regex":
		_, ok := val.(*RegexValue)
		return ok
	case "Match":
		_, ok := val.(*MatchValue)
		return ok
	case "Function":
		switch val.(type) {
		case *Closure, *BuiltinFunc, *StructDefValue:
			return true
		default:
			return false
		}
	default:
		switch fnVal := val.(type) {
		case *Closure:
			if fnT, ok := fnVal.FuncType.(*types.FuncType); ok {
				var targetType types.Type
				if len(optEnv) > 0 && optEnv[0] != nil && optEnv[0].Inferencer != nil {
					if inf, ok := optEnv[0].Inferencer.(*types.Inferencer); ok {
						targetType, _ = inf.ParseTypeAnnot(typeAnnot)
					}
				}
				if targetType == nil {
					targetType, _ = types.ParseTypeAnnot(typeAnnot)
				}
				if targetFT, ok := targetType.(*types.FuncType); ok {
					return types.IsAssignableTo(fnT, targetFT)
				}
			}
		case *BuiltinFunc:
			if fnT, ok := fnVal.FuncType.(*types.FuncType); ok {
				var targetType types.Type
				if len(optEnv) > 0 && optEnv[0] != nil && optEnv[0].Inferencer != nil {
					if inf, ok := optEnv[0].Inferencer.(*types.Inferencer); ok {
						targetType, _ = inf.ParseTypeAnnot(typeAnnot)
					}
				}
				if targetType == nil {
					targetType, _ = types.ParseTypeAnnot(typeAnnot)
				}
				if targetFT, ok := targetType.(*types.FuncType); ok {
					return types.IsAssignableTo(fnT, targetFT)
				}
			}
		case *StructDefValue:
			if st, ok := fnVal.StructType.(*types.StructType); ok && st.Methods != nil {
				if fnT, exists := st.Methods["init"]; exists && fnT != nil {
					var targetType types.Type
					if len(optEnv) > 0 && optEnv[0] != nil && optEnv[0].Inferencer != nil {
						if inf, ok := optEnv[0].Inferencer.(*types.Inferencer); ok {
							targetType, _ = inf.ParseTypeAnnot(typeAnnot)
						}
					}
					if targetType == nil {
						targetType, _ = types.ParseTypeAnnot(typeAnnot)
					}
					if targetFT, ok := targetType.(*types.FuncType); ok {
						return types.IsAssignableTo(fnT, targetFT)
					}
				}
			}
		}
		if ast.HasEnclosingDelims(typeAnnot, '{', '}') {
			dVal, ok := val.(*DictValue)
			if !ok {
				return false
			}
			inner := strings.TrimSpace(typeAnnot[1 : len(typeAnnot)-1])
			if inner == "" {
				return false
			}
			if inner == "..." {
				return true
			}
			colonIdx := -1
			pD := 0
			bD := 0
			brD := 0
			innerRunes := []rune(inner)
			for i := 0; i < len(innerRunes); i++ {
				r := innerRunes[i]
				if r == '/' {
					nextIdx := ast.SkipRegexInTypeAnnot(innerRunes, i)
					if nextIdx > i {
						i = nextIdx - 1
						continue
					}
				}
				if r == '(' {
					pD++
				} else if r == ')' {
					pD--
				} else if r == '[' {
					bD++
				} else if r == ']' {
					bD--
				} else if r == '{' {
					brD++
				} else if r == '}' {
					brD--
				} else if r == ':' && pD == 0 && bD == 0 && brD == 0 {
					if i+1 < len(innerRunes) && innerRunes[i+1] == ':' {
						i++ // skip '::' scope resolution operator
						continue
					}
					if colonIdx != -1 {
						return false
					}
					colonIdx = i
				}
			}
			if colonIdx == -1 {
				return false
			}
			keyAnnot := strings.TrimSpace(string(innerRunes[:colonIdx]))
			valAnnot := strings.TrimSpace(string(innerRunes[colonIdx+1:]))
			if keyAnnot == "" || valAnnot == "" {
				return false
			}

			allMatch := true
			dVal.ForEach(func(dk DictKey, actualKey Value, v Value) bool {
				kVal := actualKey
				if kVal == nil {
					kVal = StringValue(dk.Key)
				}
				if !checkValueMatchesTypeObserved(kVal, keyAnnot, observed, optEnv...) {
					allMatch = false
					return false
				}
				// Check value:
				if !checkValueMatchesTypeObserved(v, valAnnot, observed, optEnv...) {
					allMatch = false
					return false
				}
				return true
			})
			return allMatch
		}
		// Check tuple type annotation: (T1, T2, ...) or (T, ...)
		if ast.HasEnclosingDelims(typeAnnot, '(', ')') {
			tVal, ok := val.(*TupleValue)
			if !ok {
				return false
			}
			inner := strings.TrimSpace(typeAnnot[1 : len(typeAnnot)-1])
			if inner == "" {
				return len(tVal.Elements) == 0 && !tVal.IsVariadic
			}
			if inner == "..." {
				return true
			}
			elemAnnots := splitTopLevelCommas(inner)
			isVariadic := false
			if len(elemAnnots) > 0 && elemAnnots[len(elemAnnots)-1] == "..." {
				isVariadic = true
				elemAnnots = elemAnnots[:len(elemAnnots)-1]
			}
			if isVariadic {
				if len(elemAnnots) > 0 {
					requiredPrefix := len(elemAnnots) - 1
					if !tVal.IsVariadic && len(tVal.Elements) < requiredPrefix {
						return false
					}
					if tVal.IsVariadic && len(tVal.Elements) < requiredPrefix {
						return false
					}
					if tVal.IsVariadic && len(tVal.Elements) == 0 {
						return false
					}
				}
			} else {
				if tVal.IsVariadic {
					return false
				}
				if len(tVal.Elements) != len(elemAnnots) {
					return false
				}
			}
			checkCount := len(tVal.Elements)
			if isVariadic && tVal.IsVariadic && len(elemAnnots) > checkCount {
				checkCount = len(elemAnnots)
			}
			lastIdx := len(elemAnnots) - 1
			for i := 0; i < checkCount; i++ {
				var el Value
				if i < len(tVal.Elements) {
					el = tVal.Elements[i]
				} else {
					el = tVal.Elements[len(tVal.Elements)-1]
				}
				expectedAnnot := "Unknown"
				if lastIdx >= 0 {
					if i < len(elemAnnots) {
						expectedAnnot = elemAnnots[i]
					} else if isVariadic {
						expectedAnnot = elemAnnots[lastIdx]
					} else {
						return false
					}
				}
				if !checkValueMatchesTypeObserved(el, expectedAnnot, observed, optEnv...) {
					return false
				}
			}
			return true
		}
		// Check generic struct or generic interface type annotation: Name[T1, T2]
		baseName, typeArgs, isGeneric := parseGenericTypeAnnot(typeAnnot)
		if isGeneric {
			if si, ok := val.(*StructInstance); ok {
				var sEnv *Environment
				if len(optEnv) > 0 && optEnv[0] != nil {
					sEnv = optEnv[0]
				} else if si.Def.Env != nil {
					sEnv = si.Def.Env
				}
				matchesStruct := si.Def.Name == baseName
				if !matchesStruct && strings.Contains(baseName, "::") {
					parts := strings.SplitN(baseName, "::", 2)
					if len(parts) == 2 && si.Def.Name == parts[1] {
						if sEnv != nil {
							if modVal, found := sEnv.GetModule(parts[0]); found {
								expVal, ok := modVal.Exports[parts[1]]
								if !ok && modVal.Types != nil {
									expVal, ok = modVal.Types[parts[1]]
								}
								if ok {
									forcedExp := Force(expVal)
									if bf, isBF := forcedExp.(*BuiltinFunc); isBF && bf.TypeDef != nil {
										forcedExp = Force(bf.TypeDef)
									}
									if structDef, isStruct := forcedExp.(*StructDefValue); isStruct {
										siRoot := si.Def
										if siRoot != nil && siRoot.Origin != nil {
											siRoot = siRoot.Origin
										}
										if siRoot == structDef {
											matchesStruct = true
										}
									}
								}
							}
						}
					}
				}
				if matchesStruct {
					if len(si.TypeArgs) == 0 && len(si.Def.TypeParams) > 0 {
						inferStructInstanceTypeArgs(si)
					}
					targetTypeArgs := typeArgs
					if len(targetTypeArgs) < len(si.Def.TypeParams) {
						paddedArgs := make([]string, len(si.Def.TypeParams))
						strBindings := make(map[string]string)
						if si.Def != nil && si.Def.Name != "" {
							strBindings["Self"] = si.Def.Name
						}
						allPadded := true
						for i, tp := range si.Def.TypeParams {
							if i < len(targetTypeArgs) {
								paddedArgs[i] = targetTypeArgs[i]
							} else if tp.Default != "" {
								paddedArgs[i] = substituteTypeString(tp.Default, strBindings)
							} else {
								allPadded = false
								break
							}
							strBindings[tp.Name] = paddedArgs[i]
						}
						if allPadded {
							targetTypeArgs = paddedArgs
						}
					}
					if len(si.TypeArgs) == len(targetTypeArgs) {
						allMatch := true
						for i, ta := range targetTypeArgs {
							if si.TypeArgs[i] == ta {
								continue
							}
							actualT, err1 := parseTypeAnnotInEnv(si.TypeArgs[i], sEnv)
							targetT, err2 := parseTypeAnnotInEnv(ta, sEnv)
							if err1 == nil && err2 == nil && types.IsAssignableTo(actualT, targetT) {
								continue
							}
							allMatch = false
							break
						}
						if allMatch {
							return true
						}
					}
				}
			}
			// Check if baseName is an interface
			var searchEnv *Environment
			if len(optEnv) > 0 && optEnv[0] != nil {
				searchEnv = optEnv[0]
			} else if si, ok := val.(*StructInstance); ok && si.Def != nil {
				searchEnv = si.Def.Env
			}
			if searchEnv != nil {
				var ifaceDef *InterfaceDefValue
				if strings.Contains(baseName, "::") {
					parts := strings.SplitN(baseName, "::", 2)
					if modVal, found := searchEnv.GetModule(parts[0]); found {
						if expVal, ok := modVal.Exports[parts[1]]; ok {
							forcedExp := Force(expVal)
							if bf, isBF := forcedExp.(*BuiltinFunc); isBF && bf.TypeDef != nil {
								forcedExp = Force(bf.TypeDef)
							}
							if id, isIface := forcedExp.(*InterfaceDefValue); isIface {
								ifaceDef = id
							}
						}
					}
				} else if ifaceVal, found := searchEnv.Get(baseName); found {
					forced := Force(ifaceVal)
					if bf, isBF := forced.(*BuiltinFunc); isBF && bf.TypeDef != nil {
						forced = Force(bf.TypeDef)
					}
					if id, isIface := forced.(*InterfaceDefValue); isIface {
						ifaceDef = id
					}
				}
				if ifaceDef != nil {
					strBindings := make(map[string]string)
					forcedVal := Force(val)
					selfName := typeNameOf(forcedVal)
					if si, ok := forcedVal.(*StructInstance); ok && len(si.TypeArgs) > 0 {
						selfName = fmt.Sprintf("%s[%s]", si.Def.Name, strings.Join(si.TypeArgs, ", "))
					}
					if selfName != "" && selfName != "Unknown" {
						strBindings["Self"] = selfName
					}
					substIface := substituteInterfaceDef(ifaceDef, typeArgs, strBindings)
					return valueImplementsInterfaceValue(val, substIface, searchEnv)
				}
			}
			return false
		}

		// Check struct type
		if si, ok := val.(*StructInstance); ok {
			if si.Def.Name == typeAnnot {
				return true
			}
			// Check if typeAnnot is "Error"
			if typeAnnot == "Error" {
				// Use the same structural rule as the type checker when the
				// struct's inferred type is available.
				if si.Def != nil {
					if st, ok := si.Def.StructType.(*types.StructType); ok && st != nil {
						return types.ImplementsInterface(st, types.BuiltinErrorIface)
					}
				}
				_, msgErr := si.LookupMember("Message")
				_, inspErr := si.LookupMember("Inspect")
				return msgErr == nil && inspErr == nil
			}
		}

		var searchEnv *Environment
		if len(optEnv) > 0 && optEnv[0] != nil {
			searchEnv = optEnv[0]
		} else if si, ok := val.(*StructInstance); ok && si.Def != nil {
			searchEnv = si.Def.Env
		}

		if searchEnv != nil {
			// Check if typeAnnot is module qualified: io::Reader or bufio::Reader
			if strings.Contains(typeAnnot, "::") {
				parts := strings.SplitN(typeAnnot, "::", 2)
				modName := parts[0]
				typeName := parts[1]
				if modVal, found := searchEnv.GetModule(modName); found {
					expVal, ok := modVal.Exports[typeName]
					if !ok && modVal.Types != nil {
						expVal, ok = modVal.Types[typeName]
					}
					if ok {
						forcedExp := Force(expVal)
						// If the exported item is a constructor BuiltinFunc with TypeDef, unwrap it
						if bf, isBF := forcedExp.(*BuiltinFunc); isBF && bf.TypeDef != nil {
							forcedExp = Force(bf.TypeDef)
						}
						if ifaceDef, isIface := forcedExp.(*InterfaceDefValue); isIface {
							return valueImplementsInterfaceValue(val, ifaceDef, searchEnv)
						}
						if structDef, isStruct := forcedExp.(*StructDefValue); isStruct {
							if si, ok := val.(*StructInstance); ok && si.Def != nil {
								siRoot := si.Def
								if siRoot.Origin != nil {
									siRoot = siRoot.Origin
								}
								structRoot := structDef
								if structRoot.Origin != nil {
									structRoot = structRoot.Origin
								}
								if siRoot == structRoot {
									return true
								}
							}
						}
					}
				}
			}

			// Check if typeAnnot is an Interface in searchEnv
			if ifaceVal, found := searchEnv.Get(typeAnnot); found {
				forced := Force(ifaceVal)
				if bf, isBF := forced.(*BuiltinFunc); isBF && bf.TypeDef != nil {
					forced = Force(bf.TypeDef)
				}
				if ifaceDef, isIface := forced.(*InterfaceDefValue); isIface {
					return valueImplementsInterfaceValue(val, ifaceDef, searchEnv)
				}
			}
		}

		return false
	}
}

// unwrapPatternGrouping removes grouping but not tuple delimiters.
func unwrapPatternGrouping(typeAnnot string) string {
	for ast.HasEnclosingDelims(typeAnnot, '(', ')') {
		inner := strings.TrimSpace(typeAnnot[1 : len(typeAnnot)-1])
		if inner != "" && inner != "..." && !ast.HasTopLevelComma(inner) {
			typeAnnot = inner
		} else {
			break
		}
	}
	return typeAnnot
}

func splitPatternUnion(typeAnnot string) []string {
	var unionParts []string
	pDepth := 0
	bDepth := 0
	brDepth := 0
	start := 0
	runes := []rune(typeAnnot)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '/' {
			nextIdx := ast.SkipRegexInTypeAnnot(runes, i)
			if nextIdx > i {
				i = nextIdx - 1
				continue
			}
		}
		if r == '(' {
			pDepth++
		} else if r == ')' {
			pDepth--
		} else if r == '[' {
			bDepth++
		} else if r == ']' {
			bDepth--
		} else if r == '{' {
			brDepth++
		} else if r == '}' {
			brDepth--
		} else if r == '|' && pDepth == 0 && bDepth == 0 && brDepth == 0 {
			unionParts = append(unionParts, string(runes[start:i]))
			start = i + 1
		}
	}
	if len(unionParts) > 0 {
		unionParts = append(unionParts, string(runes[start:]))
	}
	return unionParts
}

func checkThunkInferredType(thunk *Thunk, targetAnnot string, optEnv ...*Environment) bool {
	if thunk == nil || thunk.InferredType == nil {
		return true // unknown inferred type, preserve laziness
	}
	infT, ok := thunk.InferredType.(types.Type)
	if !ok || infT == nil || infT == types.TypeUnknown {
		return true // TypeUnknown could be anything at runtime, preserve laziness
	}

	targetAnnot = strings.TrimSpace(targetAnnot)
	if targetAnnot == "" || targetAnnot == "Unknown" {
		return true
	}

	var targetType types.Type
	var err error
	if len(optEnv) > 0 && optEnv[0] != nil && optEnv[0].Inferencer != nil {
		if inf, ok := optEnv[0].Inferencer.(*types.Inferencer); ok {
			targetType, _, err = inf.ParsePatternTypeAnnot(targetAnnot)
		}
	}
	if targetType == nil {
		targetType, _, err = types.ParsePatternTypeAnnot(targetAnnot)
	}
	if err != nil {
		return true // target annot could not be parsed statically, preserve laziness
	}

	// If the statically inferred type cannot overlap with targetType,
	// it can never match at runtime: return false without forcing the thunk!
	if !typesCanOverlap(infT, targetType) {
		return false
	}
	return true
}

func requiresRuntimeValueCheck(typeAnnot string) bool {
	if strings.Contains(typeAnnot, "/") {
		return true
	}
	if typeAnnot == "true" || typeAnnot == "false" {
		return true
	}
	if strings.HasPrefix(typeAnnot, "(") || strings.HasPrefix(typeAnnot, "{") {
		return true
	}
	return false
}

func typesCanOverlap(t1, t2 types.Type) bool {
	return types.TypesCanOverlap(t1, t2)
}

func splitTopLevelCommas(s string) []string {
	var parts []string
	pDepth := 0
	bDepth := 0
	brDepth := 0
	start := 0
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '/' {
			nextIdx := ast.SkipRegexInTypeAnnot(runes, i)
			if nextIdx > i {
				i = nextIdx - 1
				continue
			}
		}
		if r == '(' {
			pDepth++
		} else if r == ')' {
			pDepth--
		} else if r == '[' {
			bDepth++
		} else if r == ']' {
			bDepth--
		} else if r == '{' {
			brDepth++
		} else if r == '}' {
			brDepth--
		} else if r == ',' && pDepth == 0 && bDepth == 0 && brDepth == 0 {
			parts = append(parts, strings.TrimSpace(string(runes[start:i])))
			start = i + 1
		}
	}
	parts = append(parts, strings.TrimSpace(string(runes[start:])))
	var result []string
	for _, p := range parts {
		if p != "" {
			result = append(result, p)
		}
	}
	return result
}

func valueImplementsInterfaceValue(val Value, iface *InterfaceDefValue, env *Environment) bool {
	selfTypeName := typeNameOf(Force(val))
	if len(iface.TypeArgs) == 0 && len(iface.TypeParams) > 0 {
		allHaveDefault := true
		for _, tp := range iface.TypeParams {
			if tp.Default == "" {
				allHaveDefault = false
				break
			}
		}
		if allHaveDefault {
			var initMap map[string]string
			if selfTypeName != "" && selfTypeName != "Unknown" {
				initMap = map[string]string{"Self": selfTypeName}
			}
			iface = substituteInterfaceDef(iface, nil, initMap)
		}
	}
	if selfTypeName != "" && selfTypeName != "Unknown" {
		selfMap := map[string]string{"Self": selfTypeName}
		var newEmbedded []string
		for _, emb := range iface.Embedded {
			newEmbedded = append(newEmbedded, substituteTypeString(emb, selfMap))
		}
		var newTypeArgs []string
		if len(iface.TypeArgs) > 0 {
			newTypeArgs = make([]string, len(iface.TypeArgs))
			for i, a := range iface.TypeArgs {
				newTypeArgs[i] = substituteTypeString(a, selfMap)
			}
		}
		newMethods := make(map[string]ast.MethodSig, len(iface.Methods))
		for mName, sig := range iface.Methods {
			newSig := sig
			newSig.ReturnType = substituteTypeString(sig.ReturnType, selfMap)
			newParams := make([]ast.FuncParam, len(sig.Params))
			for i, p := range sig.Params {
				newP := p
				newP.TypeAnnot = substituteTypeString(p.TypeAnnot, selfMap)
				newParams[i] = newP
			}
			newSig.Params = newParams
			newMethods[mName] = newSig
		}
		iface = &InterfaceDefValue{
			Name:       iface.Name,
			ModuleName: iface.ModuleName,
			TypeParams: iface.TypeParams,
			TypeArgs:   newTypeArgs,
			Embedded:   newEmbedded,
			Methods:    newMethods,
		}
	}
	// Validate constraints for resolved type arguments
	if len(iface.TypeArgs) > 0 && len(iface.TypeParams) > 0 {
		strMap := make(map[string]string)
		if selfTypeName != "" {
			strMap["Self"] = selfTypeName
		}
		for j, tp := range iface.TypeParams {
			if j < len(iface.TypeArgs) {
				strMap[tp.Name] = iface.TypeArgs[j]
			}
		}
		for i, tp := range iface.TypeParams {
			if i < len(iface.TypeArgs) && tp.Constraint != "" {
				cStr := substituteTypeString(tp.Constraint, strMap)
				argStr := iface.TypeArgs[i]
				var inf *types.Inferencer
				if env != nil && env.Inferencer != nil {
					if i, ok := env.Inferencer.(*types.Inferencer); ok {
						inf = i
					}
				}
				var argT, cT types.Type
				if inf != nil {
					argT, _ = inf.ParseTypeAnnot(argStr)
					cT, _ = inf.ParseTypeAnnot(cStr)
				}
				if argT == nil {
					argT, _ = types.ParseTypeAnnot(argStr)
				}
				if cT == nil {
					cT, _ = types.ParseTypeAnnot(cStr)
				}
				if argT != nil && cT != nil && !types.IsAssignableTo(argT, cT) {
					return false
				}
				if (argT == nil || cT == nil) && argStr == selfTypeName {
					if !checkValueMatchesType(val, cStr, env) {
						return false
					}
				}
			}
		}
	}
	hasUnboundTypeParam := func(annot string) bool {
		if len(iface.TypeArgs) > 0 || len(iface.TypeParams) == 0 {
			return false
		}
		runes := []rune(annot)
		for i := 0; i < len(runes); {
			if isIdentStart(runes[i]) {
				start := i
				for i < len(runes) && isIdentPart(runes[i]) {
					i++
				}
				word := string(runes[start:i])
				for _, tp := range iface.TypeParams {
					if tp.Name == word {
						return true
					}
				}
			} else {
				i++
			}
		}
		return false
	}

	// Check all direct methods required by the interface
	for mName, sig := range iface.Methods {
		expectedCount := 0
		for _, p := range sig.Params {
			if p.Name != "self" {
				expectedCount++
			}
		}
		if sig.BlockParam != nil {
			expectedCount++
		}
		var memberVal Value
		var err error
		if si, ok := val.(*StructInstance); ok {
			memberVal, err = si.LookupMember(mName)
		} else {
			memberVal, err = lookupBuiltinMember(val, mName, env)
		}
		if err != nil {
			return false
		}
		forced := Force(memberVal)
		switch fn := forced.(type) {
		case *Closure:
			// Check param count (excluding self)
			nonSelfCount := 0
			for _, p := range fn.Params {
				if p.Name != "self" {
					nonSelfCount++
				}
			}
			if fn.BlockParam != nil {
				nonSelfCount++
			}
			if nonSelfCount != expectedCount {
				return false
			}
			if ft, ok := fn.FuncType.(*types.FuncType); ok && ft != nil {
				if sig.ReturnType != "" && sig.ReturnType != "Unknown" && ft.Ret != nil && !hasUnboundTypeParam(sig.ReturnType) {
					var inf *types.Inferencer
					if env != nil && env.Inferencer != nil {
						if i, ok := env.Inferencer.(*types.Inferencer); ok {
							inf = i
						}
					}
					var expectedRetT types.Type
					if inf != nil {
						expectedRetT, _ = inf.ParseTypeAnnot(sig.ReturnType)
					}
					if expectedRetT == nil {
						expectedRetT, _ = types.ParseTypeAnnot(sig.ReturnType)
					}
					if expectedRetT != nil && !types.IsAssignableTo(ft.Ret, expectedRetT) {
						return false
					}
				}
				if env != nil && env.Inferencer != nil {
					if inf, ok := env.Inferencer.(*types.Inferencer); ok {
						if srcTup, ok := ft.Arg.(*types.TupleType); ok {
							paramIdx := 0
							for _, p := range sig.Params {
								if p.Name == "self" {
									continue
								}
								if p.TypeAnnot != "" && p.TypeAnnot != "Unknown" && !hasUnboundTypeParam(p.TypeAnnot) {
									if expectedParamT, err := inf.ParseTypeAnnot(p.TypeAnnot); err == nil {
										if paramIdx < len(srcTup.Elems) {
											if !types.IsAssignableTo(expectedParamT, srcTup.Elems[paramIdx]) {
												return false
											}
										}
									}
								}
								paramIdx++
							}
						}
					}
				}
			}
		case *BuiltinFunc:
			if si, ok := val.(*StructInstance); ok {
				if mName == "Type" {
					if expectedCount != 0 || (sig.ReturnType != "" && sig.ReturnType != "String") {
						return false
					}
				} else {
					targetClosure, err := si.LookupMethod(mName, expectedCount)
					if err != nil {
						return false
					}
					if ft, ok := targetClosure.FuncType.(*types.FuncType); ok && ft != nil {
						if sig.ReturnType != "" && sig.ReturnType != "Unknown" && ft.Ret != nil && !hasUnboundTypeParam(sig.ReturnType) {
							var inf *types.Inferencer
							if env != nil && env.Inferencer != nil {
								if i, ok := env.Inferencer.(*types.Inferencer); ok {
									inf = i
								}
							}
							var expectedRetT types.Type
							if inf != nil {
								expectedRetT, _ = inf.ParseTypeAnnot(sig.ReturnType)
							}
							if expectedRetT == nil {
								expectedRetT, _ = types.ParseTypeAnnot(sig.ReturnType)
							}
							if expectedRetT != nil && !types.IsAssignableTo(ft.Ret, expectedRetT) {
								return false
							}
						}
						if env != nil && env.Inferencer != nil {
							if inf, ok := env.Inferencer.(*types.Inferencer); ok {
								if srcTup, ok := ft.Arg.(*types.TupleType); ok {
									paramIdx := 0
									for _, p := range sig.Params {
										if p.Name == "self" {
											continue
										}
										if p.TypeAnnot != "" && p.TypeAnnot != "Unknown" && !hasUnboundTypeParam(p.TypeAnnot) {
											if expectedParamT, err := inf.ParseTypeAnnot(p.TypeAnnot); err == nil {
												if paramIdx < len(srcTup.Elems) {
													if !types.IsAssignableTo(expectedParamT, srcTup.Elems[paramIdx]) {
														return false
													}
												}
											}
										}
										paramIdx++
									}
								}
							}
						}
					}
				}
			} else {
				if ft, ok := fn.FuncType.(*types.FuncType); ok && ft != nil {
					minA := ft.MinArgs()
					maxA := ft.MaxArgs()
					if expectedCount < minA || (maxA >= 0 && expectedCount > maxA) {
						return false
					}
					if sig.ReturnType != "" && sig.ReturnType != "Unknown" && ft.Ret != nil && !hasUnboundTypeParam(sig.ReturnType) {
						if env != nil && env.Inferencer != nil {
							if inf, ok := env.Inferencer.(*types.Inferencer); ok {
								if expectedRetT, err := inf.ParseTypeAnnot(sig.ReturnType); err == nil {
									if !types.IsAssignableTo(ft.Ret, expectedRetT) {
										return false
									}
								}
							}
						}
					}
					if env != nil && env.Inferencer != nil {
						if inf, ok := env.Inferencer.(*types.Inferencer); ok {
							if srcTup, ok := ft.Arg.(*types.TupleType); ok {
								paramIdx := 0
								for _, p := range sig.Params {
									if p.Name == "self" {
										continue
									}
									if p.TypeAnnot != "" && p.TypeAnnot != "Unknown" && !hasUnboundTypeParam(p.TypeAnnot) {
										if expectedParamT, err := inf.ParseTypeAnnot(p.TypeAnnot); err == nil {
											if paramIdx < len(srcTup.Elems) {
												if !types.IsAssignableTo(expectedParamT, srcTup.Elems[paramIdx]) {
													return false
												}
											}
										}
									}
									paramIdx++
								}
							}
						}
					}
				}
				if mName == "Inspect" || mName == "Type" {
					if expectedCount != 0 || (sig.ReturnType != "" && sig.ReturnType != "String") {
						return false
					}
				} else if mName == "Len" || mName == "Ord" {
					if expectedCount != 0 || (sig.ReturnType != "" && sig.ReturnType != "Int") {
						return false
					}
				} else if mName == "Chr" {
					if expectedCount != 0 || (sig.ReturnType != "" && sig.ReturnType != "String") {
						return false
					}
				} else if iface.Name == "Equatable" || iface.Name == "Equal" || iface.Name == "Comparable" {
					if expectedCount != 1 || (sig.ReturnType != "" && sig.ReturnType != "Bool") {
						return false
					}
				} else if iface.Name == "Numeric" {
					if mName == "Int" {
						if expectedCount != 0 || (sig.ReturnType != "" && sig.ReturnType != "Int") {
							return false
						}
					} else if mName == "Float" {
						if expectedCount != 0 || (sig.ReturnType != "" && sig.ReturnType != "Float") {
							return false
						}
					} else if mName == "Abs" {
						if expectedCount != 0 {
							return false
						}
					} else if mName == "+" || mName == "-" || mName == "*" || mName == "/" {
						if expectedCount != 1 {
							return false
						}
					}
				} else if iface.Name == "Indexable" {
					if mName == "Len" {
						if expectedCount != 0 || (sig.ReturnType != "" && sig.ReturnType != "Int") {
							return false
						}
					} else if mName == "[]" {
						if expectedCount != 1 {
							return false
						}
					}
				}
			}
		default:

			return false
		}
	}
	// Check embedded interfaces
	for _, embName := range iface.Embedded {
		var embDef *InterfaceDefValue
		embBase, embArgs, isGen := parseGenericTypeAnnot(embName)
		lookupName := embName
		if isGen {
			lookupName = embBase
		}
		asIface := func(v Value) *InterfaceDefValue {
			forced := Force(v)
			if bf, ok := forced.(*BuiltinFunc); ok && bf.TypeDef != nil {
				forced = Force(bf.TypeDef)
			}
			if id, ok := forced.(*InterfaceDefValue); ok {
				return id
			}
			return nil
		}
		if env != nil {
			// If iface belongs to a specific module, resolve embedded interface from that owning module first
			if iface.ModuleName != "" {
				if mod, found := env.GetModule(iface.ModuleName); found {
					if expVal, exists := mod.Exports[lookupName]; exists {
						embDef = asIface(expVal)
					}
				}
			}
			if embDef == nil && strings.Contains(lookupName, "::") {
				parts := strings.SplitN(lookupName, "::", 2)
				if mod, found := env.GetModule(parts[0]); found {
					if expVal, exists := mod.Exports[parts[1]]; exists {
						embDef = asIface(expVal)
					}
				}
			}
			if embDef == nil {
				if embVal, found := env.Get(lookupName); found {
					embDef = asIface(embVal)
				}
			}
			if embDef == nil {
				// Try finding in imported modules across environment hierarchy
				for cur := env; cur != nil; cur = cur.parent {
					for _, mod := range cur.modules {
						if expVal, exists := mod.Exports[lookupName]; exists {
							if ed := asIface(expVal); ed != nil {
								embDef = ed
								break
							}
						}
					}
					if embDef != nil {
						break
					}
				}
			}
		}
		if embDef == nil {
			return false
		}
		targetDef := embDef
		if isGen {
			if len(iface.TypeArgs) == 0 && len(iface.TypeParams) > 0 {
				allUnbound := true
				for _, arg := range embArgs {
					isParam := false
					for _, tp := range iface.TypeParams {
						if tp.Name == arg {
							isParam = true
							break
						}
					}
					if !isParam {
						allUnbound = false
						break
					}
				}
				if !allUnbound {
					targetDef = substituteInterfaceDef(embDef, embArgs)
				}
			} else {
				targetDef = substituteInterfaceDef(embDef, embArgs)
			}
		}
		if !valueImplementsInterfaceValue(val, targetDef, env) {
			return false
		}
	}
	return true
}

func structImplementsInterfaceValue(si *StructInstance, iface *InterfaceDefValue) bool {
	var env *Environment
	if si.Def != nil {
		env = si.Def.Env
	}
	return valueImplementsInterfaceValue(si, iface, env)
}

func (env *Environment) attachApplicationEvidence(e ast.Expr, v Value, err error) (Value, error) {
	if err != nil {
		return v, err
	}
	if fn, ok := v.(*Closure); ok {
		if reps := env.typeInfo().Application(e, env.typeBindings()); len(reps) > 0 && len(reps) == len(fn.typeParamsRep.ParamIDs()) {
			specialized := *fn
			specialized.typeArgsRep = reps
			return &specialized, nil
		}
	}
	return v, err
}
