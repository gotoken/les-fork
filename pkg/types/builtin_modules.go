package types

var builtinModuleFactories = map[string]func(alias string) *ModuleType{
	"io":      makeIOModuleType,
	"bufio":   makeBufioModuleType,
	"time":    makeTimeModuleType,
	"rand":    makeRandModuleType,
	"os":      makeOsModuleType,
	"fs":      makeFsModuleType,
	"path":    makePathModuleType,
	"term":    makeTermModuleType,
	"signal":  makeSignalModuleType,
	"strings": makeStringsModuleType,
	"bytes":   makeBytesModuleType,
	"math":    makeMathModuleType,
	"unicode": makeUnicodeModuleType,
	"json":    makeJsonModuleType,
}

// NewBuiltinModuleType constructs a fresh ModuleType for a known built-in module, or returns nil.
func NewBuiltinModuleType(name string) *ModuleType {
	if factory, ok := builtinModuleFactories[name]; ok {
		return factory(name)
	}
	return nil
}

func initDefaultBuiltinModules() map[string]*ModuleType {
	mods := make(map[string]*ModuleType, len(builtinModuleFactories))
	for name, factory := range builtinModuleFactories {
		mods[name] = factory(name)
	}
	return mods
}

func makeTimeModuleType(alias string) *ModuleType {
	if alias == "" {
		alias = "time"
	}
	noArgInt := &FuncType{
		Arg: &TupleType{Elems: []Type{}},
		Ret: TypeInt,
	}
	return &ModuleType{
		Name: alias,
		Exports: map[string]Type{
			"Unix":           noArgInt,
			"UnixMilli":      noArgInt,
			"UnixNano":       noArgInt,
			"MonotonicMilli": noArgInt,
			"MonotonicNano":  noArgInt,
			"Sleep": &FuncType{
				Arg: &TupleType{Elems: []Type{NewUnionType(TypeInt, TypeFloat)}},
				Ret: &TupleType{Elems: []Type{}},
			},
		},
		Types: map[string]Type{},
	}
}

func makeRandModuleType(alias string) *ModuleType {
	if alias == "" {
		alias = "rand"
	}
	sourceIface := &InterfaceType{
		Name: "rand.Source",
		Methods: map[string]*FuncType{
			"Next": {
				Arg: &TupleType{Elems: []Type{}},
				Ret: &TupleType{Elems: []Type{TypeInt, TypeSelf}},
			},
		},
		Embedded: []*InterfaceType{},
	}
	randStruct := &StructType{
		Name: "rand.Rand",
		Methods: map[string]*FuncType{
			"Uint64": {
				Arg: &TupleType{Elems: []Type{}},
				Ret: TypeInt,
			},
			"Number": {
				Arg: &TupleType{Elems: []Type{TypeInt}},
				Ret: TypeInt,
			},
			"Fraction": {
				Arg: &TupleType{Elems: []Type{}},
				Ret: TypeFloat,
			},
		},
	}
	seedFunc := &FuncType{
		Arg:      &TupleType{Elems: []Type{NewUnionType(TypeInt, TypeString)}},
		MinArity: 0,
		MaxArity: 1,
		Ret:      sourceIface,
	}
	randConstructor := &FuncType{
		Arg:      &TupleType{Elems: []Type{sourceIface}},
		MinArity: 0,
		MaxArity: 1,
		Ret:      randStruct,
	}
	return &ModuleType{
		Name: alias,
		Exports: map[string]Type{
			"Source":   sourceIface,
			"Seed":     seedFunc,
			"Rand":     randConstructor,
			"Number":   randStruct.Methods["Number"],
			"Fraction": randStruct.Methods["Fraction"],
		},
		Types: map[string]Type{
			"Source": sourceIface,
			"Rand":   randStruct,
		},
	}
}

func makeOsModuleType(alias string) *ModuleType {
	if alias == "" {
		alias = "os"
	}
	return &ModuleType{
		Name: alias,
		Exports: map[string]Type{
			"Getpid": &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: TypeInt,
			},
			"Getenv": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: NewUnionType(TypeString, TypeNil),
			},
			"Setenv": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString, TypeString}},
				Ret: NewUnionType(&TupleType{Elems: []Type{}}, BuiltinErrorIface),
			},
			"Unsetenv": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: NewUnionType(&TupleType{Elems: []Type{}}, BuiltinErrorIface),
			},
			"Getwd": &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: NewUnionType(TypeString, BuiltinErrorIface),
			},
			"Chdir": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: NewUnionType(&TupleType{Elems: []Type{}}, BuiltinErrorIface),
			},
			"TempDir": &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: TypeString,
			},
		},
		Types: map[string]Type{},
	}
}

func makeFsModuleType(alias string) *ModuleType {
	if alias == "" {
		alias = "fs"
	}
	showStrMethod := &FuncType{
		Arg: &TupleType{Elems: []Type{}},
		Ret: TypeString,
	}
	errUnit := NewUnionType(&TupleType{Elems: []Type{}}, BuiltinErrorIface)
	fileStruct := &StructType{
		Name: "fs.File",
		Methods: map[string]*FuncType{
			"Read": {
				Arg: &TupleType{Elems: []Type{TypeInt}},
				Ret: NewUnionType(TypeBytes, TypeNil, BuiltinErrorIface),
			},
			"Write": {
				Arg: &TupleType{Elems: []Type{TypeBytes}},
				Ret: NewUnionType(TypeInt, BuiltinErrorIface),
			},
			"Flush": {
				Arg: &TupleType{Elems: []Type{}},
				Ret: errUnit,
			},
			"Close": {
				Arg: &TupleType{Elems: []Type{}},
				Ret: errUnit,
			},
			"Name":    showStrMethod,
			"Inspect": showStrMethod,
			"Type":    showStrMethod,
		},
	}
	dirEntryStruct := &StructType{
		Name:       "fs.DirEntry",
		FieldOrder: []string{"Name", "IsDir"},
		Fields: map[string]Type{
			"Name":  TypeString,
			"IsDir": TypeBool,
		},
		Methods: map[string]*FuncType{
			"Inspect": showStrMethod,
			"Type":    showStrMethod,
		},
	}
	fileInfoStruct := &StructType{
		Name:       "fs.FileInfo",
		FieldOrder: []string{"Name", "Size", "IsDir", "ModTime"},
		Fields: map[string]Type{
			"Name":    TypeString,
			"Size":    TypeInt,
			"IsDir":   TypeBool,
			"ModTime": TypeInt,
		},
		Methods: map[string]*FuncType{
			"Inspect": showStrMethod,
			"Type":    showStrMethod,
		},
	}
	return &ModuleType{
		Name: alias,
		Exports: map[string]Type{
			"ReadFile": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: NewUnionType(TypeBytes, BuiltinErrorIface),
			},
			"ReadTextFile": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: NewUnionType(TypeString, BuiltinErrorIface),
			},
			"WriteFile": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString, NewUnionType(TypeBytes, TypeString)}},
				Ret: errUnit,
			},
			"Open": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: NewUnionType(fileStruct, BuiltinErrorIface),
			},
			"Create": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: NewUnionType(fileStruct, BuiltinErrorIface),
			},
			"Exists": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: TypeBool,
			},
			"Remove": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: errUnit,
			},
			"RemoveAll": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: errUnit,
			},
			"MkdirAll": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: errUnit,
			},
			"Stat": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: NewUnionType(fileInfoStruct, BuiltinErrorIface),
			},
			"ReadDir": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: NewUnionType(&TupleType{Elems: []Type{dirEntryStruct}, IsVariadic: true}, BuiltinErrorIface),
			},
		},
		Types: map[string]Type{
			"File":     fileStruct,
			"DirEntry": dirEntryStruct,
			"FileInfo": fileInfoStruct,
		},
	}
}

func makePathModuleType(alias string) *ModuleType {
	if alias == "" {
		alias = "path"
	}
	strUnary := &FuncType{
		Arg: &TupleType{Elems: []Type{TypeString}},
		Ret: TypeString,
	}
	return &ModuleType{
		Name: alias,
		Exports: map[string]Type{
			"Sep": TypeString,
			"Join": &FuncType{
				Arg:      &TupleType{Elems: []Type{TypeString}, IsVariadic: true},
				MinArity: 0,
				MaxArity: -1,
				Ret:      TypeString,
			},
			"Base":  strUnary,
			"Dir":   strUnary,
			"Ext":   strUnary,
			"Clean": strUnary,
			"IsAbs": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: TypeBool,
			},
			"Split": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: &TupleType{Elems: []Type{TypeString, TypeString}},
			},
			"Abs": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: NewUnionType(TypeString, BuiltinErrorIface),
			},
			"Rel": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString, TypeString}},
				Ret: NewUnionType(TypeString, BuiltinErrorIface),
			},
		},
		Types: map[string]Type{},
	}
}

func makeUnicodeModuleType(alias string) *ModuleType {
	if alias == "" {
		alias = "unicode"
	}
	pred := &FuncType{
		Arg: &TupleType{Elems: []Type{TypeInt}},
		Ret: TypeBool,
	}
	conv := &FuncType{
		Arg: &TupleType{Elems: []Type{TypeInt}},
		Ret: TypeInt,
	}
	return &ModuleType{
		Name: alias,
		Exports: map[string]Type{
			"IsSpace":      pred,
			"IsDigit":      pred,
			"IsNumber":     pred,
			"IsLetter":     pred,
			"IsUpper":      pred,
			"IsLower":      pred,
			"IsTitle":      pred,
			"IsControl":    pred,
			"IsPrint":      pred,
			"IsPunct":      pred,
			"IsSymbol":     pred,
			"IsMark":       pred,
			"IsHexDigit":   pred,
			"IsASCIIDigit": pred,
			"IsValidRune":  pred,
			"ToLower":      conv,
			"ToUpper":      conv,
			"ToTitle":      conv,
		},
		Types: map[string]Type{},
	}
}

func makeJsonModuleType(alias string) *ModuleType {
	if alias == "" {
		alias = "json"
	}
	jsonVal := NewUnionType(
		TypeNil,
		TypeBool,
		TypeInt,
		TypeFloat,
		TypeString,
		&TupleType{Elems: []Type{TypeUnknown}, IsVariadic: true},
		&DictType{Key: TypeString, Value: TypeUnknown},
	)
	return &ModuleType{
		Name: alias,
		Exports: map[string]Type{
			"Parse": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: NewUnionType(jsonVal, BuiltinErrorIface),
			},
			"Stringify": &FuncType{
				Arg:      &TupleType{Elems: []Type{TypeUnknown, NewUnionType(TypeString, TypeInt)}},
				MinArity: 1,
				MaxArity: 2,
				Ret:      NewUnionType(TypeString, BuiltinErrorIface),
			},
		},
		Types: map[string]Type{},
	}
}

func makeTermModuleType(alias string) *ModuleType {
	if alias == "" {
		alias = "term"
	}
	showStrMethod := &FuncType{
		Arg: &TupleType{Elems: []Type{}},
		Ret: TypeString,
	}
	streamStruct := &StructType{
		Name: "term.Stream",
		Methods: map[string]*FuncType{
			"Inspect": showStrMethod,
			"Type":    showStrMethod,
		},
	}
	stateStruct := &StructType{
		Name: "term.State",
		Methods: map[string]*FuncType{
			"Inspect": showStrMethod,
			"Type":    showStrMethod,
		},
	}
	tParam := &TypeParamType{Name: "T"}
	withBlock := func() *FuncType {
		return &FuncType{
			TypeParams: []TypeParamDef{{Name: "T"}},
			Arg:        &TupleType{Elems: []Type{}},
			BlockParam: &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: tParam,
			},
			Ret: NewUnionType(tParam, BuiltinErrorIface),
		}
	}
	return &ModuleType{
		Name: alias,
		Exports: map[string]Type{
			"Stdin":  streamStruct,
			"Stdout": streamStruct,
			"Stderr": streamStruct,
			"Both":   streamStruct,
			"IsTerminal": &FuncType{
				Arg:      &TupleType{Elems: []Type{streamStruct}},
				MinArity: 0,
				MaxArity: 1,
				Ret:      TypeBool,
			},
			"Size": &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: NewUnionType(&TupleType{Elems: []Type{TypeInt, TypeInt}}, BuiltinErrorIface),
			},
			"EnableVT": &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: NewUnionType(&TupleType{Elems: []Type{}}, BuiltinErrorIface),
			},
			"MakeRaw": &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: NewUnionType(stateStruct, BuiltinErrorIface),
			},
			"Restore": &FuncType{
				Arg: &TupleType{Elems: []Type{stateStruct}},
				Ret: NewUnionType(&TupleType{Elems: []Type{}}, BuiltinErrorIface),
			},
			"WithRaw":          withBlock(),
			"WithHiddenCursor": withBlock(),
			"ReadByte": &FuncType{
				Arg:      &TupleType{Elems: []Type{TypeInt}},
				MinArity: 0,
				MaxArity: 1,
				Ret:      NewUnionType(TypeInt, TypeNil, BuiltinErrorIface),
			},
		},
		Types: map[string]Type{
			"Stream": streamStruct,
			"State":  stateStruct,
		},
	}
}

func makeSignalModuleType(alias string) *ModuleType {
	if alias == "" {
		alias = "signal"
	}
	showStrMethod := &FuncType{
		Arg: &TupleType{Elems: []Type{}},
		Ret: TypeString,
	}
	signalStruct := &StructType{
		Name: "signal.Signal",
		Methods: map[string]*FuncType{
			"Inspect": showStrMethod,
			"Type":    showStrMethod,
		},
	}
	variadicSigs := &FuncType{
		Arg:      &TupleType{Elems: []Type{signalStruct}, IsVariadic: true},
		MinArity: 0,
		MaxArity: -1,
		Ret:      &TupleType{Elems: []Type{}},
	}
	return &ModuleType{
		Name: alias,
		Exports: map[string]Type{
			"Interrupt": signalStruct,
			"Terminate": signalStruct,
			"Hangup":    signalStruct,
			"Catch":     variadicSigs,
			"Reset":     variadicSigs,
			"Poll": &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: NewUnionType(signalStruct, TypeNil),
			},
		},
		Types: map[string]Type{
			"Signal": signalStruct,
		},
	}
}

func makeStringsModuleType(alias string) *ModuleType {
	if alias == "" {
		alias = "strings"
	}
	showStrMethod := &FuncType{
		Arg: &TupleType{Elems: []Type{}},
		Ret: TypeString,
	}
	voidMethod := &FuncType{
		Arg: &TupleType{Elems: []Type{}},
		Ret: &TupleType{Elems: []Type{}},
	}
	builderStruct := &StructType{
		Name: "strings.Builder",
		Methods: map[string]*FuncType{
			"WriteString": {
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: &TupleType{Elems: []Type{}},
			},
			"WriteByte": {
				Arg: &TupleType{Elems: []Type{TypeInt}},
				Ret: NewUnionType(&TupleType{Elems: []Type{}}, BuiltinErrorIface),
			},
			"WriteRune": {
				Arg: &TupleType{Elems: []Type{TypeInt}},
				Ret: NewUnionType(&TupleType{Elems: []Type{}}, BuiltinErrorIface),
			},
			"Len": {
				Arg: &TupleType{Elems: []Type{}},
				Ret: TypeInt,
			},
			"String": {
				Arg: &TupleType{Elems: []Type{}},
				Ret: NewUnionType(TypeString, BuiltinErrorIface),
			},
			"Reset":   voidMethod,
			"Inspect": showStrMethod,
			"Type":    showStrMethod,
		},
	}
	return &ModuleType{
		Name: alias,
		Exports: map[string]Type{
			"Builder": &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: builderStruct,
			},
			"Join": &FuncType{
				Arg: &TupleType{Elems: []Type{
					&TupleType{Elems: []Type{BuiltinShowIface}, IsVariadic: true},
					TypeString,
				}},
				MinArity: 1,
				MaxArity: 2,
				Ret:      TypeString,
			},
		},
		Types: map[string]Type{
			"Builder": builderStruct,
		},
	}
}

func makeBytesModuleType(alias string) *ModuleType {
	if alias == "" {
		alias = "bytes"
	}
	showStrMethod := &FuncType{
		Arg: &TupleType{Elems: []Type{}},
		Ret: TypeString,
	}
	voidMethod := &FuncType{
		Arg: &TupleType{Elems: []Type{}},
		Ret: &TupleType{Elems: []Type{}},
	}
	bufferStruct := &StructType{
		Name: "bytes.Buffer",
		Methods: map[string]*FuncType{
			"Write": {
				Arg: &TupleType{Elems: []Type{TypeBytes}},
				Ret: TypeInt,
			},
			"WriteByte": {
				Arg: &TupleType{Elems: []Type{TypeInt}},
				Ret: NewUnionType(&TupleType{Elems: []Type{}}, BuiltinErrorIface),
			},
			"WriteString": {
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: TypeInt,
			},
			"Len": {
				Arg: &TupleType{Elems: []Type{}},
				Ret: TypeInt,
			},
			"Bytes": {
				Arg: &TupleType{Elems: []Type{}},
				Ret: TypeBytes,
			},
			"String": {
				Arg: &TupleType{Elems: []Type{}},
				Ret: NewUnionType(TypeString, BuiltinErrorIface),
			},
			"Reset":   voidMethod,
			"Inspect": showStrMethod,
			"Type":    showStrMethod,
		},
	}
	return &ModuleType{
		Name: alias,
		Exports: map[string]Type{
			"Buffer": &FuncType{
				Arg:      &TupleType{Elems: []Type{NewUnionType(TypeBytes, TypeString)}},
				MinArity: 0,
				MaxArity: 1,
				Ret:      bufferStruct,
			},
		},
		Types: map[string]Type{
			"Buffer": bufferStruct,
		},
	}
}

func makeMathModuleType(alias string) *ModuleType {
	if alias == "" {
		alias = "math"
	}
	unaryFloat := &FuncType{
		Arg: &TupleType{Elems: []Type{TypeFloat}},
		Ret: TypeFloat,
	}
	binaryFloat := &FuncType{
		Arg: &TupleType{Elems: []Type{TypeFloat, TypeFloat}},
		Ret: TypeFloat,
	}
	intUnary := &FuncType{
		Arg: &TupleType{Elems: []Type{TypeInt}},
		Ret: TypeInt,
	}
	intBinary := &FuncType{
		Arg: &TupleType{Elems: []Type{TypeInt, TypeInt}},
		Ret: TypeInt,
	}
	numUnion := NewUnionType(TypeInt, TypeFloat)
	numericUnary := &FuncType{
		Arg:           &TupleType{Elems: []Type{numUnion}},
		Ret:           numUnion,
		OverloadUnion: "(Int) -> Int | (Float) -> Float",
		Overloads:     []*FuncType{intUnary, unaryFloat},
	}
	numericBinary := &FuncType{
		Arg:           &TupleType{Elems: []Type{numUnion, numUnion}},
		Ret:           numUnion,
		OverloadUnion: "(Int, Int) -> Int | (Float, Float) -> Float",
		Overloads:     []*FuncType{intBinary, binaryFloat},
	}
	return &ModuleType{
		Name: alias,
		Exports: map[string]Type{
			"Pi": TypeFloat,
			"E":  TypeFloat,
			"NaN": &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: TypeFloat,
			},
			"Inf": &FuncType{
				Arg:      &TupleType{Elems: []Type{TypeInt}},
				MinArity: 0,
				MaxArity: 1,
				Ret:      TypeFloat,
			},
			"IsNaN": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeFloat}},
				Ret: TypeBool,
			},
			"IsInf": &FuncType{
				Arg:      &TupleType{Elems: []Type{TypeFloat, TypeInt}},
				MinArity: 1,
				MaxArity: 2,
				Ret:      TypeBool,
			},
			"IsFinite": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeFloat}},
				Ret: TypeBool,
			},
			"Abs":   numericUnary,
			"Min":   numericBinary,
			"Max":   numericBinary,
			"Floor": unaryFloat,
			"Ceil":  unaryFloat,
			"Round": unaryFloat,
			"Trunc": unaryFloat,
			"Sqrt":  unaryFloat,
			"Cbrt":  unaryFloat,
			"Exp":   unaryFloat,
			"Log":   unaryFloat,
			"Log10": unaryFloat,
			"Log2":  unaryFloat,
			"Sin":   unaryFloat,
			"Cos":   unaryFloat,
			"Tan":   unaryFloat,
			"Asin":  unaryFloat,
			"Acos":  unaryFloat,
			"Atan":  unaryFloat,
			"Pow":   binaryFloat,
			"Atan2": binaryFloat,
			"Hypot": binaryFloat,
			"Mod":   binaryFloat,
		},
		Types: map[string]Type{},
	}
}
