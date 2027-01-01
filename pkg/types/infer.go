package types

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"les/pkg/ast"
	"les/pkg/typeid"
	"les/stdlib"
)

func removeNilFromType(t Type) Type {
	return removeCoveredMembers(t, TypeNil)
}

// removeCoveredMembers returns the type left for a value of type t after an
// `is` test against a pattern that fully covers `covered` has failed: union
// members of t that the pattern certainly matches are removed.
//
// A member is removed only when it is identical to a covered type and its
// runtime `is` check is nominal (primitive types and non-generic structs).
// Members that might satisfy the pattern structurally or through lazy element
// checks (interfaces, generic structs, tuples, dicts, functions, type
// parameters) are kept, so the result is conservative. If t is not a union,
// covered is nil, or no member would be left, t is returned unchanged.
func removeCoveredMembers(t, covered Type) Type {
	u, ok := t.(*UnionType)
	if !ok || covered == nil {
		return t
	}
	coveredMembers := []Type{covered}
	if cu, ok := covered.(*UnionType); ok {
		coveredMembers = cu.Members
	}
	var kept []Type
	for _, m := range u.Members {
		if !isNominallyCoveredBy(m, coveredMembers) {
			kept = append(kept, m)
		}
	}
	if len(kept) == 0 || len(kept) == len(u.Members) {
		return t
	}
	return NewUnionType(kept...)
}

func isNominallyCoveredBy(m Type, covered []Type) bool {
	switch mt := m.(type) {
	case PrimType:
		if mt == TypeUnknown {
			return false
		}
	case *StructType:
		if len(mt.TypeParams) > 0 || len(mt.TypeArgs) > 0 {
			return false
		}
	default:
		return false
	}
	for _, c := range covered {
		if m.Equals(c) {
			return true
		}
	}
	return false
}

func splitTopLevelUnionParts(s string) []string {
	var parts []string
	parenDepth := 0
	bracketDepth := 0
	braceDepth := 0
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
			parenDepth++
		} else if r == ')' {
			parenDepth--
		} else if r == '[' {
			bracketDepth++
		} else if r == ']' {
			bracketDepth--
		} else if r == '{' {
			braceDepth++
		} else if r == '}' {
			braceDepth--
		} else if r == '|' && parenDepth == 0 && bracketDepth == 0 && braceDepth == 0 {
			parts = append(parts, string(runes[start:i]))
			start = i + 1
		}
	}
	if len(parts) > 0 {
		parts = append(parts, string(runes[start:]))
		return parts
	}
	return []string{s}
}

func narrowTypeByPattern(origT, patT Type) Type {
	if origT == nil || origT == TypeUnknown {
		if patT != nil {
			return patT
		}
		return TypeUnknown
	}
	if patT == nil || patT == TypeUnknown {
		return origT
	}
	if !TypesCanOverlap(origT, patT) {
		return TypeUnknown
	}
	if patU, ok := patT.(*UnionType); ok {
		var narrowed []Type
		for _, pm := range patU.Members {
			if TypesCanOverlap(origT, pm) {
				nT := narrowTypeByPattern(origT, pm)
				if nT != nil && nT != TypeUnknown {
					narrowed = append(narrowed, nT)
				}
			}
		}
		if len(narrowed) > 0 {
			return NewUnionType(narrowed...)
		}
		return TypeUnknown
	}
	if u, ok := origT.(*UnionType); ok {
		var narrowed []Type
		for _, m := range u.Members {
			if TypesCanOverlap(m, patT) {
				narrowed = append(narrowed, narrowTypeByPattern(m, patT))
			}
		}
		if len(narrowed) > 0 {
			return NewUnionType(narrowed...)
		}
		return TypeUnknown
	}
	if origTup, ok := origT.(*TupleType); ok {
		if patTup, ok := patT.(*TupleType); ok {
			if origTup.IsVariadic && len(origTup.Elems) == 0 {
				origTup = &TupleType{Elems: []Type{TypeUnknown}, IsVariadic: true}
			}
			if patTup.IsVariadic && len(patTup.Elems) == 0 {
				patTup = &TupleType{Elems: []Type{TypeUnknown}, IsVariadic: true}
			}
			if !origTup.IsVariadic && !patTup.IsVariadic {
				if len(origTup.Elems) != len(patTup.Elems) {
					return TypeUnknown
				}
				newElems := make([]Type, len(origTup.Elems))
				for i := range origTup.Elems {
					newElems[i] = narrowTypeByPattern(origTup.Elems[i], patTup.Elems[i])
				}
				return &TupleType{Elems: newElems, IsVariadic: false}
			}
			if !origTup.IsVariadic && patTup.IsVariadic {
				minReq := len(patTup.Elems) - 1
				if len(origTup.Elems) < minReq {
					return TypeUnknown
				}
				lastIdxPat := len(patTup.Elems) - 1
				newElems := make([]Type, len(origTup.Elems))
				for i := range origTup.Elems {
					var pElem Type
					if i < lastIdxPat {
						pElem = patTup.Elems[i]
					} else {
						pElem = patTup.Elems[lastIdxPat]
					}
					newElems[i] = narrowTypeByPattern(origTup.Elems[i], pElem)
				}
				return &TupleType{Elems: newElems, IsVariadic: false}
			}
			if origTup.IsVariadic && !patTup.IsVariadic {
				minReq := len(origTup.Elems) - 1
				if len(patTup.Elems) < minReq {
					return TypeUnknown
				}
				lastIdxOrig := len(origTup.Elems) - 1
				newElems := make([]Type, len(patTup.Elems))
				for i := range patTup.Elems {
					var oElem Type
					if i < lastIdxOrig {
						oElem = origTup.Elems[i]
					} else {
						oElem = origTup.Elems[lastIdxOrig]
					}
					newElems[i] = narrowTypeByPattern(oElem, patTup.Elems[i])
				}
				return &TupleType{Elems: newElems, IsVariadic: false}
			}
			maxLen := len(origTup.Elems)
			if len(patTup.Elems) > maxLen {
				maxLen = len(patTup.Elems)
			}
			lastIdxOrig := len(origTup.Elems) - 1
			lastIdxPat := len(patTup.Elems) - 1
			newElems := make([]Type, maxLen)
			for i := 0; i < maxLen; i++ {
				var oElem, pElem Type
				if i < lastIdxOrig {
					oElem = origTup.Elems[i]
				} else {
					oElem = origTup.Elems[lastIdxOrig]
				}
				if i < lastIdxPat {
					pElem = patTup.Elems[i]
				} else {
					pElem = patTup.Elems[lastIdxPat]
				}
				newElems[i] = narrowTypeByPattern(oElem, pElem)
			}
			return &TupleType{Elems: newElems, IsVariadic: true}
		}
	}
	if origDict, ok := origT.(*DictType); ok {
		if patDict, ok := patT.(*DictType); ok {
			return &DictType{
				Key:   narrowTypeByPattern(origDict.Key, patDict.Key),
				Value: narrowTypeByPattern(origDict.Value, patDict.Value),
			}
		}
	}
	if IsAssignableTo(origT, patT) {
		return origT
	}
	return patT
}

func extractTupleBindingTypes(t Type, numElements int, hasRest bool) ([]Type, Type, bool) {
	if t == nil || t == TypeUnknown {
		elemUnknowns := make([]Type, numElements)
		for i := range elemUnknowns {
			elemUnknowns[i] = TypeUnknown
		}
		var restT Type
		if hasRest {
			restT = &TupleType{Elems: []Type{TypeUnknown}, IsVariadic: true}
		}
		return elemUnknowns, restT, false
	}
	if tup, ok := t.(*TupleType); ok {
		elems := make([]Type, numElements)
		for i := 0; i < numElements; i++ {
			var elemT Type = TypeUnknown
			if i < len(tup.Elems) {
				elemT = tup.Elems[i]
			} else if tup.IsVariadic && len(tup.Elems) > 0 {
				elemT = tup.Elems[len(tup.Elems)-1]
			}
			elems[i] = elemT
		}
		var restT Type
		if hasRest {
			if tup.IsVariadic {
				var restElemT Type = TypeUnknown
				if len(tup.Elems) > 0 {
					restElemT = tup.Elems[len(tup.Elems)-1]
				}
				restT = &TupleType{Elems: []Type{restElemT}, IsVariadic: true}
			} else {
				if numElements >= len(tup.Elems) {
					restT = &TupleType{Elems: []Type{}, IsVariadic: false}
				} else {
					restSlice := make([]Type, len(tup.Elems)-numElements)
					copy(restSlice, tup.Elems[numElements:])
					restT = &TupleType{Elems: restSlice, IsVariadic: false}
				}
			}
		}
		return elems, restT, true
	}
	if u, ok := t.(*UnionType); ok {
		var memberTupleTypes []*TupleType
		for _, m := range u.Members {
			if tup, ok := m.(*TupleType); ok {
				memberTupleTypes = append(memberTupleTypes, tup)
			}
		}
		if len(memberTupleTypes) > 0 {
			elems := make([]Type, numElements)
			for i := 0; i < numElements; i++ {
				var iMembers []Type
				for _, mt := range memberTupleTypes {
					var el Type = TypeUnknown
					if i < len(mt.Elems) {
						el = mt.Elems[i]
					} else if mt.IsVariadic && len(mt.Elems) > 0 {
						el = mt.Elems[len(mt.Elems)-1]
					}
					iMembers = append(iMembers, el)
				}
				elems[i] = NewUnionType(iMembers...)
			}
			var restT Type
			if hasRest {
				var restMembers []Type
				for _, mt := range memberTupleTypes {
					var mRest Type
					if mt.IsVariadic {
						var restElemT Type = TypeUnknown
						if len(mt.Elems) > 0 {
							restElemT = mt.Elems[len(mt.Elems)-1]
						}
						mRest = &TupleType{Elems: []Type{restElemT}, IsVariadic: true}
					} else {
						if numElements >= len(mt.Elems) {
							mRest = &TupleType{Elems: []Type{}, IsVariadic: false}
						} else {
							restSlice := make([]Type, len(mt.Elems)-numElements)
							copy(restSlice, mt.Elems[numElements:])
							mRest = &TupleType{Elems: restSlice, IsVariadic: false}
						}
					}
					restMembers = append(restMembers, mRest)
				}
				restT = NewUnionType(restMembers...)
			}
			return elems, restT, true
		}
	}
	elemUnknowns := make([]Type, numElements)
	for i := range elemUnknowns {
		elemUnknowns[i] = TypeUnknown
	}
	var restT Type
	if hasRest {
		restT = &TupleType{Elems: []Type{TypeUnknown}, IsVariadic: true}
	}
	return elemUnknowns, restT, false
}

// Scope tracks lexical bindings and detects duplicate declarations in the same scope.
type Scope struct {
	parent       *Scope
	bindings     map[string]Type
	declared     map[string]bool // declarations made specifically in this lexical scope
	typeNames    map[string]bool // bindings that declare a named type or type parameter
	fieldNames   map[string]bool // narrowed bindings that originated from a non-callable receiver field
	isFieldScope bool            // holds receiver fields for struct methods
}

func NewScope(parent *Scope) *Scope {
	return &Scope{
		parent:   parent,
		bindings: make(map[string]Type),
		declared: make(map[string]bool),
	}
}

func (s *Scope) DeclareType(name string, t Type) error {
	if err := s.Declare(name, t); err != nil {
		return err
	}
	if s.typeNames == nil {
		s.typeNames = make(map[string]bool)
	}
	s.typeNames[name] = true
	return nil
}

func (s *Scope) DeclareField(name string, t Type) error {
	if err := s.Declare(name, t); err != nil {
		return err
	}
	if s.fieldNames == nil {
		s.fieldNames = make(map[string]bool)
	}
	s.fieldNames[name] = true
	return nil
}

func (s *Scope) isFieldBinding(name string) bool {
	return s != nil && (s.isFieldScope || s.fieldNames[name])
}

func (s *Scope) declareNarrowed(src *Scope, name string, t Type) {
	if src != nil {
		if origT, origSc, ok := src.lookupWithScope(name); ok && origSc.isFieldBinding(name) && !isCallableFieldType(origT) {
			_ = s.DeclareField(name, t)
			return
		}
	}
	_ = s.Declare(name, t)
}

func (s *Scope) LookupType(name string) (Type, bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if cur.isFieldBinding(name) {
			continue
		}
		if t, ok := cur.bindings[name]; ok {
			if cur.typeNames[name] {
				return t, true
			}
			return nil, false
		}
	}
	return nil, false
}

func (s *Scope) Declare(name string, t Type) error {
	if s.declared[name] {
		existingType := s.bindings[name]
		if !IsAssignableTo(t, existingType) {
			return fmt.Errorf("cannot assign value of type %s to variable '%s' of type %s", qual(t, existingType), name, qual(existingType, t))
		}
		s.bindings[name] = t
		return nil
	}
	s.declared[name] = true
	s.bindings[name] = t
	return nil
}

func (s *Scope) Lookup(name string) (Type, bool) {
	if t, ok := s.bindings[name]; ok {
		return t, true
	}
	if s.parent != nil {
		return s.parent.Lookup(name)
	}
	return nil, false
}

func (s *Scope) lookupWithScope(name string) (Type, *Scope, bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if t, ok := cur.bindings[name]; ok {
			return t, cur, true
		}
	}
	return nil, nil, false
}

func (s *Scope) lookupBeyondFieldsWithScope(name string) (Type, *Scope, bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if cur.isFieldBinding(name) {
			continue
		}
		if t, ok := cur.bindings[name]; ok {
			return t, cur, true
		}
	}
	return nil, nil, false
}

func (s *Scope) Clone() *Scope {
	c := &Scope{
		parent:       s.parent,
		bindings:     make(map[string]Type, len(s.bindings)),
		declared:     make(map[string]bool, len(s.declared)),
		isFieldScope: s.isFieldScope,
	}
	for k, v := range s.bindings {
		c.bindings[k] = v
	}
	for k, v := range s.declared {
		c.declared[k] = v
	}
	if len(s.typeNames) > 0 {
		c.typeNames = make(map[string]bool, len(s.typeNames))
		for k, v := range s.typeNames {
			c.typeNames[k] = v
		}
	}
	if len(s.fieldNames) > 0 {
		c.fieldNames = make(map[string]bool, len(s.fieldNames))
		for k, v := range s.fieldNames {
			c.fieldNames[k] = v
		}
	}
	return c
}

// TypeWarning represents a warning emitted during type inference.
type TypeWarning struct {
	Filename string
	Pos      ast.Position
	Message  string
}

func (w TypeWarning) String() string {
	if w.Filename != "" {
		return fmt.Sprintf("%s:%d: %s at col %d", w.Filename, w.Pos.Line, w.Message, w.Pos.Col)
	}
	return fmt.Sprintf("%d: %s at col %d", w.Pos.Line, w.Message, w.Pos.Col)
}

type funcReturnCtx struct {
	fnType       *FuncType
	mirrorFnType *FuncType
	returnTypes  []Type
	selfCalled   bool
}

type breakTargetCtx struct {
	parent     *breakTargetCtx
	isLoop     bool
	breakTypes []Type
}

// Inferencer performs bidirectional local and gradual static type inference with lexical scope checking.
type Inferencer struct {
	nextVarID    int
	scope        *Scope
	modules           map[string]*ModuleType
	registeredModules map[string]bool
	moduleLoader      func(path string) (*ModuleType, error)
	stdlibLoader      *FileModuleLoader
	ExprTypes    map[ast.Expr]Type
	StmtTypes    map[ast.Stmt]Type
	// CallTypeArgs holds the type arguments inferred for calls of generic
	// functions written without explicit type arguments, keyed by the
	// *ast.CallExpr, in type parameter order.
	CallTypeArgs map[ast.Expr][]Type
	// PatternTypes records resolved type patterns, keyed by expression, case index
	// (-1 for is), and the original subpattern text. These maps are observational.
	PatternTypes map[ast.Expr]map[int]map[string]Type
	patternSink  map[string]Type
	// SkipFieldScope marks bare callee identifiers that resolve past
	// receiver field scopes to an outer function or struct definition.
	SkipFieldScope map[ast.Expr]bool
	// TypeAppExprs marks IndexExpr callees that represent explicit generic
	// type application rather than value indexing.
	TypeAppExprs map[*ast.IndexExpr]bool
	// lambdaParamTypes stores propagated parameter types for unannotated lambda
	// parameters without mutating AST TypeAnnot strings.
	lambdaParamTypes map[*ast.LambdaExpr][]Type
	// blockParamTypes holds types of block parameters that TypeAnnot cannot
	// express; see setBlockParamType.
	blockParamTypes map[*ast.FuncParam]Type
	filename         string
	warnUnknown   bool
	warnRedundant bool
	warnings      []TypeWarning
	funcCtx       *funcReturnCtx
	breakCtx      *breakTargetCtx
	selfType      Type

	// Module identity is separate from the unit of analysis.
	declModule, declModuleName, unit string
	anonymousModule                  string
	declFilePending                  bool
	legacyEvaluation                 bool
	checkedProgram                   *ast.Program
	inferenceRuns                    int
}

var BuiltinBytesFuncType = &FuncType{
	Arg: &TupleType{
		Elems: []Type{NewUnionType(TypeString, TypeBytes)},
	},
	MinArity: 0,
	MaxArity: 1,
	Ret:      TypeBytes,
}

var BuiltinExitFuncType = &FuncType{
	Arg: &TupleType{
		Elems: []Type{TypeInt},
	},
	MinArity: 0,
	MaxArity: 1,
	Ret:      TypeNil,
}

var BuiltinPrintFuncType = &FuncType{
	Arg: &TupleType{
		Elems:      []Type{BuiltinShowIface},
		IsVariadic: true,
	},
	Ret: &TupleType{Elems: []Type{}},
}

var BuiltinGetsFuncType = &FuncType{
	Arg: &TupleType{Elems: []Type{}},
	Ret: NewUnionType(TypeString, TypeNil),
}

var BuiltinRegexFuncType = &FuncType{
	Arg:      &TupleType{Elems: []Type{TypeString, TypeString}},
	MinArity: 1,
	MaxArity: 2,
	Ret:      TypeRegex,
}

var BuiltinTryRegexFuncType = &FuncType{
	Arg:      &TupleType{Elems: []Type{TypeString, TypeString}},
	MinArity: 1,
	MaxArity: 2,
	Ret:      NewUnionType(TypeRegex, BuiltinErrorIface),
}

var BuiltinRegexEscapeFuncType = &FuncType{
	Arg: &TupleType{Elems: []Type{TypeString}},
	Ret: TypeString,
}

var BuiltinDictFuncType = func() *FuncType {
	kParam := &TypeParamType{Name: "K"}
	vParam := &TypeParamType{Name: "V"}
	entryT := &TupleType{Elems: []Type{kParam, vParam}}
	entriesT := &TupleType{Elems: []Type{entryT}, IsVariadic: true}
	return &FuncType{
		TypeParams: []TypeParamDef{
			{Name: "K", Default: TypeUnknown},
			{Name: "V", Default: TypeUnknown},
		},
		Arg:      &TupleType{Elems: []Type{entriesT}},
		MinArity: 0,
		MaxArity: 1,
		Ret:      &DictType{Key: kParam, Value: vParam},
	}
}()

var BuiltinEquatableIface = &InterfaceType{
	Name: "Equatable",
	TypeParams: []TypeParamDef{
		{Name: "T", Default: TypeSelf},
	},
	Methods: map[string]*FuncType{
		"==": {
			Arg:      &TupleType{Elems: []Type{&TypeParamType{Name: "T"}}},
			MinArity: 1,
			MaxArity: 1,
			Ret:      TypeBool,
		},
	},
	Embedded: []*InterfaceType{},
}

var BuiltinComparableIface = &InterfaceType{
	Name: "Comparable",
	TypeParams: []TypeParamDef{
		{Name: "T", Default: TypeSelf},
	},
	Methods: map[string]*FuncType{
		"==": {
			Arg:      &TupleType{Elems: []Type{&TypeParamType{Name: "T"}}},
			MinArity: 1,
			MaxArity: 1,
			Ret:      TypeBool,
		},
		"<": {
			Arg:      &TupleType{Elems: []Type{&TypeParamType{Name: "T"}}},
			MinArity: 1,
			MaxArity: 1,
			Ret:      TypeBool,
		},
	},
	Embedded: []*InterfaceType{BuiltinEquatableIface},
}

var BuiltinNumericIface = &InterfaceType{
	Name: "Numeric",
	TypeParams: []TypeParamDef{
		{Name: "T", Default: TypeSelf},
	},
	Methods: map[string]*FuncType{
		"==": {
			Arg:      &TupleType{Elems: []Type{&TypeParamType{Name: "T"}}},
			MinArity: 1,
			MaxArity: 1,
			Ret:      TypeBool,
		},
		"<": {
			Arg:      &TupleType{Elems: []Type{&TypeParamType{Name: "T"}}},
			MinArity: 1,
			MaxArity: 1,
			Ret:      TypeBool,
		},
		"Int": {
			Arg: &TupleType{Elems: []Type{}},
			Ret: TypeInt,
		},
		"Float": {
			Arg: &TupleType{Elems: []Type{}},
			Ret: TypeFloat,
		},
		"Abs": {
			Arg: &TupleType{Elems: []Type{}},
			Ret: TypeSelf,
		},
		"+": {
			Arg:      &TupleType{Elems: []Type{&TypeParamType{Name: "T"}}},
			MinArity: 1,
			MaxArity: 1,
			Ret:      TypeSelf,
		},
		"-": {
			Arg:      &TupleType{Elems: []Type{&TypeParamType{Name: "T"}}},
			MinArity: 1,
			MaxArity: 1,
			Ret:      TypeSelf,
		},
		"*": {
			Arg:      &TupleType{Elems: []Type{&TypeParamType{Name: "T"}}},
			MinArity: 1,
			MaxArity: 1,
			Ret:      TypeSelf,
		},
		"/": {
			Arg:      &TupleType{Elems: []Type{&TypeParamType{Name: "T"}}},
			MinArity: 1,
			MaxArity: 1,
			Ret:      TypeSelf,
		},
	},
	Embedded: []*InterfaceType{BuiltinComparableIface},
}

var BuiltinShowIface = &InterfaceType{
	Name: "Show",
	Methods: map[string]*FuncType{
		"Inspect": {
			Arg: &TupleType{Elems: []Type{}},
			Ret: TypeString,
		},
		"Type": {
			Arg: &TupleType{Elems: []Type{}},
			Ret: TypeString,
		},
	},
	Embedded: []*InterfaceType{},
}

var BuiltinErrorIface = &InterfaceType{
	Name: "Error",
	Methods: map[string]*FuncType{
		"Message": {
			Arg: &TupleType{Elems: []Type{}},
			Ret: TypeString,
		},
		"Inspect": {
			Arg: &TupleType{Elems: []Type{}},
			Ret: TypeString,
		},
	},
	Embedded: []*InterfaceType{},
}

var BuiltinIndexableIface = &InterfaceType{
	Name: "Indexable",
	TypeParams: []TypeParamDef{
		{Name: "K"},
		{Name: "V"},
	},
	Methods: map[string]*FuncType{
		"[]": {
			Arg:      &TupleType{Elems: []Type{&TypeParamType{Name: "K"}}},
			MinArity: 1,
			MaxArity: 1,
			Ret:      &TypeParamType{Name: "V"},
		},
		"Len": {
			Arg:      &TupleType{Elems: []Type{}},
			MinArity: 0,
			MaxArity: 0,
			Ret:      TypeInt,
		},
	},
	Embedded: []*InterfaceType{},
}

func NewInferencer() *Inferencer {
	rootScope := NewScope(nil)

	// Built-in Error interface: Message(): String, Inspect(): String
	_ = rootScope.DeclareType("Error", BuiltinErrorIface)

	// Built-in Show interface: Inspect(): String, Type(): String
	_ = rootScope.DeclareType("Show", BuiltinShowIface)

	// Built-in Equatable, Comparable & Numeric interfaces
	_ = rootScope.DeclareType("Equatable", BuiltinEquatableIface)
	_ = rootScope.DeclareType("Comparable", BuiltinComparableIface)
	_ = rootScope.DeclareType("Numeric", BuiltinNumericIface)

	// Built-in Indexable interface
	_ = rootScope.DeclareType("Indexable", BuiltinIndexableIface)

	// Built-in print: (*args: Show) -> ()
	_ = rootScope.Declare("print", BuiltinPrintFuncType)
	// Built-in exit: ([code: Int]) -> Nil
	_ = rootScope.Declare("exit", BuiltinExitFuncType)
	// Built-in Bytes: (String?) -> Bytes
	_ = rootScope.Declare("Bytes", BuiltinBytesFuncType)
	// Built-in gets: () -> String | Nil
	_ = rootScope.Declare("gets", BuiltinGetsFuncType)
	// Built-in Regex: (pattern: String, [flags: String]) -> Regex
	_ = rootScope.Declare("Regex", BuiltinRegexFuncType)
	// Built-in TryRegex: (pattern: String, [flags: String]) -> Regex | Error
	_ = rootScope.Declare("TryRegex", BuiltinTryRegexFuncType)
	// Built-in RegexEscape: (s: String) -> String
	_ = rootScope.Declare("RegexEscape", BuiltinRegexEscapeFuncType)
	// Built-in Dict: ([entries: ((K, V), ...)]) -> {K: V}
	_ = rootScope.Declare("Dict", BuiltinDictFuncType)
	// Built-in Args: (String, ...)
	_ = rootScope.Declare("Args", &TupleType{
		Elems:      []Type{TypeString},
		IsVariadic: true,
	})

	// Global standard streams: Stdin (bufio.Reader), Stdout (bufio.Writer), Stderr (io.Stderr)
	bufioModGlobal := makeBufioModuleType("bufio")
	ioModGlobal := makeIOModuleType("io")
	_ = rootScope.Declare("Stdin", bufioModGlobal.Types["Reader"])
	_ = rootScope.Declare("Stdout", bufioModGlobal.Types["Writer"])
	_ = rootScope.Declare("Stderr", ioModGlobal.Exports["Stderr"])

	// User code and module bodies evaluate in a child scope so that predeclared globals
	// are not included in local module exports.
	fileScope := NewScope(rootScope)

	inf := &Inferencer{
		nextVarID:      0,
		scope:             fileScope,
		modules:           make(map[string]*ModuleType),
		registeredModules: make(map[string]bool),
		ExprTypes:      make(map[ast.Expr]Type),
		StmtTypes:      make(map[ast.Stmt]Type),
		CallTypeArgs:   make(map[ast.Expr][]Type),
		SkipFieldScope:   make(map[ast.Expr]bool),
		TypeAppExprs:     make(map[*ast.IndexExpr]bool),
		lambdaParamTypes: make(map[*ast.LambdaExpr][]Type),
		warnUnknown:      true,
		warnRedundant:  true,
	}
	for name, factory := range builtinModuleFactories {
		inf.modules[name] = factory(name)
	}
	return inf
}

func makeIOModuleType(alias string) *ModuleType {
	errUnit := NewUnionType(&TupleType{Elems: []Type{}}, BuiltinErrorIface)
	readerIface := &InterfaceType{
		Name: "io.Reader",
		Methods: map[string]*FuncType{
			"Read": {
				Arg: &TupleType{Elems: []Type{TypeInt}},
				Ret: NewUnionType(TypeBytes, TypeNil, BuiltinErrorIface),
			},
		},
		Embedded: []*InterfaceType{},
	}
	writerIface := &InterfaceType{
		Name: "io.Writer",
		Methods: map[string]*FuncType{
			"Write": {
				Arg: &TupleType{Elems: []Type{TypeBytes}},
				Ret: NewUnionType(TypeInt, BuiltinErrorIface),
			},
			"Flush": {
				Arg: &TupleType{Elems: []Type{}},
				Ret: errUnit,
			},
		},
		Embedded: []*InterfaceType{},
	}
	closerIface := &InterfaceType{
		Name: "io.Closer",
		Methods: map[string]*FuncType{
			"Close": {
				Arg: &TupleType{Elems: []Type{}},
				Ret: errUnit,
			},
		},
		Embedded: []*InterfaceType{},
	}
	readCloserIface := &InterfaceType{
		Name:     "io.ReadCloser",
		Embedded: []*InterfaceType{readerIface, closerIface},
		Methods: map[string]*FuncType{
			"Read":  readerIface.Methods["Read"],
			"Close": closerIface.Methods["Close"],
		},
	}
	writeCloserIface := &InterfaceType{
		Name:     "io.WriteCloser",
		Embedded: []*InterfaceType{writerIface, closerIface},
		Methods: map[string]*FuncType{
			"Write": writerIface.Methods["Write"],
			"Flush": writerIface.Methods["Flush"],
			"Close": closerIface.Methods["Close"],
		},
	}
	stderrStruct := &StructType{
		Name: "io.Stderr",
		Methods: map[string]*FuncType{
			"Write": writerIface.Methods["Write"],
			"Close": closerIface.Methods["Close"],
			"Flush": writerIface.Methods["Flush"],
		},
	}
	stdoutStruct := &StructType{
		Name: "io.Stdout",
		Methods: map[string]*FuncType{
			"Write": writerIface.Methods["Write"],
			"Close": closerIface.Methods["Close"],
			"Flush": writerIface.Methods["Flush"],
		},
	}

	if alias == "" {
		alias = "io"
	}
	return &ModuleType{
		Name: alias,
		Exports: map[string]Type{
			"Reader":      readerIface,
			"Writer":      writerIface,
			"Closer":      closerIface,
			"ReadCloser":  readCloserIface,
			"WriteCloser": writeCloserIface,
			"Stdin":       readCloserIface,
			"Stdout":      stdoutStruct,
			"Stderr":      stderrStruct,
			"ReadAll": &FuncType{
				Arg: &TupleType{Elems: []Type{readerIface}},
				Ret: NewUnionType(TypeBytes, BuiltinErrorIface),
			},
			"Copy": &FuncType{
				Arg: &TupleType{Elems: []Type{writerIface, readerIface}},
				Ret: NewUnionType(TypeInt, BuiltinErrorIface),
			},
			"NewStringReader": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: readerIface,
			},
			"NewBytesReader": &FuncType{
				Arg: &TupleType{Elems: []Type{TypeBytes}},
				Ret: readerIface,
			},
		},
		Types: map[string]Type{
			"Reader":      readerIface,
			"Writer":      writerIface,
			"Closer":      closerIface,
			"ReadCloser":  readCloserIface,
			"WriteCloser": writeCloserIface,
		},
	}
}

func makeBufioModuleType(alias string) *ModuleType {
	errUnit := NewUnionType(&TupleType{Elems: []Type{}}, BuiltinErrorIface)
	readerIface := &InterfaceType{
		Name: "io.Reader",
		Methods: map[string]*FuncType{
			"Read": {
				Arg: &TupleType{Elems: []Type{TypeInt}},
				Ret: NewUnionType(TypeBytes, TypeNil, BuiltinErrorIface),
			},
		},
	}
	writerIface := &InterfaceType{
		Name: "io.Writer",
		Methods: map[string]*FuncType{
			"Write": {
				Arg: &TupleType{Elems: []Type{TypeBytes}},
				Ret: NewUnionType(TypeInt, BuiltinErrorIface),
			},
			"Flush": {
				Arg: &TupleType{Elems: []Type{}},
				Ret: errUnit,
			},
		},
	}
	readerStruct := &StructType{
		Name: "bufio.Reader",
		Methods: map[string]*FuncType{
			"Read": {
				Arg: &TupleType{Elems: []Type{TypeInt}},
				Ret: NewUnionType(TypeBytes, TypeNil, BuiltinErrorIface),
			},
			"ReadLine": {
				Arg: &TupleType{Elems: []Type{}},
				Ret: NewUnionType(TypeString, TypeNil, BuiltinErrorIface),
			},
			"ReadString": {
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: NewUnionType(TypeString, TypeNil, BuiltinErrorIface),
			},
			"ReadByte": {
				Arg: &TupleType{Elems: []Type{}},
				Ret: NewUnionType(TypeInt, TypeNil, BuiltinErrorIface),
			},
			"ReadRune": {
				Arg: &TupleType{Elems: []Type{}},
				Ret: NewUnionType(&TupleType{Elems: []Type{TypeString, TypeInt}}, TypeNil, BuiltinErrorIface),
			},
			"Peek": {
				Arg: &TupleType{Elems: []Type{TypeInt}},
				Ret: NewUnionType(TypeBytes, TypeNil, BuiltinErrorIface),
			},
		},
	}
	writerStruct := &StructType{
		Name: "bufio.Writer",
		Methods: map[string]*FuncType{
			"Write": {
				Arg: &TupleType{Elems: []Type{TypeBytes}},
				Ret: NewUnionType(TypeInt, BuiltinErrorIface),
			},
			"WriteString": {
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: NewUnionType(TypeInt, BuiltinErrorIface),
			},
			"Flush": {
				Arg: &TupleType{Elems: []Type{}},
				Ret: errUnit,
			},
		},
	}
	readerConstructorFunc := &FuncType{
		Arg: &TupleType{Elems: []Type{readerIface}},
		Ret: readerStruct,
	}
	writerConstructorFunc := &FuncType{
		Arg: &TupleType{Elems: []Type{writerIface}},
		Ret: writerStruct,
	}

	if alias == "" {
		alias = "bufio"
	}
	return &ModuleType{
		Name: alias,
		Exports: map[string]Type{
			"Reader": readerConstructorFunc,
			"Writer": writerConstructorFunc,
		},
		Types: map[string]Type{
			"Reader": readerStruct,
			"Writer": writerStruct,
		},
	}
}

var defaultBuiltinModules = initDefaultBuiltinModules()

func (inf *Inferencer) SetModuleLoader(loader func(path string) (*ModuleType, error)) {
	inf.moduleLoader = loader
}

func (inf *Inferencer) RegisterModule(name string, mod *ModuleType) {
	inf.modules[name] = mod
	if inf.registeredModules == nil {
		inf.registeredModules = make(map[string]bool)
	}
	inf.registeredModules[name] = true
}

func (inf *Inferencer) Scope() *Scope {
	return inf.scope
}

func (inf *Inferencer) SetFilename(filename string) {
	inf.filename = filename
}

func (inf *Inferencer) SetWarnUnknown(warn bool) {
	inf.warnUnknown = warn
}

func (inf *Inferencer) SetWarnRedundant(warn bool) {
	inf.warnRedundant = warn
}

func (inf *Inferencer) Warnings() []TypeWarning {
	return inf.warnings
}

func (inf *Inferencer) addWarning(pos ast.Position, format string, args ...any) {
	if !inf.warnUnknown {
		return
	}
	msg := fmt.Sprintf(format, args...)
	inf.warnings = append(inf.warnings, TypeWarning{
		Filename: inf.filename,
		Pos:      pos,
		Message:  msg,
	})
}

func (inf *Inferencer) addRedundantWarning(pos ast.Position, format string, args ...any) {
	if !inf.warnRedundant {
		return
	}
	inf.warnings = append(inf.warnings, TypeWarning{
		Filename: inf.filename,
		Pos:      pos,
		Message:  fmt.Sprintf(format, args...),
	})
}

func (inf *Inferencer) nodeErr(node ast.Node, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	// Avoid double-formatting if message already begins with location
	if strings.Contains(msg, " at col ") {
		return fmt.Errorf("%s", msg)
	}
	fn := inf.filename
	pos := ast.Position{}
	if node != nil {
		pos = node.Pos()
	}
	if pos.Line > 0 {
		if fn != "" {
			return fmt.Errorf("%s:%d: %s at col %d", fn, pos.Line, msg, pos.Col)
		}
		return fmt.Errorf("%d: %s at col %d", pos.Line, msg, pos.Col)
	}
	if fn != "" {
		return fmt.Errorf("%s: %s", fn, msg)
	}
	return fmt.Errorf("%s", msg)
}

func (inf *Inferencer) freshVar() *TypeVar {
	v := &TypeVar{ID: inf.nextVarID}
	inf.nextVarID++
	return v
}

func isBareCallableAutoInvocation(expr ast.Expr, t Type) (*FuncType, bool) {
	if fnT, ok := t.(*FuncType); ok {
		switch expr.(type) {
		case *ast.Identifier, *ast.ModuleAccessExpr:
			return fnT, true
		}
	}
	return nil, false
}

func isExitCall(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.Identifier:
		return e.Name == "exit"
	case *ast.CallExpr:
		if id, ok := e.Callee.(*ast.Identifier); ok && id.Name == "exit" {
			return true
		}
	}
	return false
}

func (inf *Inferencer) setupIfScopes(cond ast.Expr) (thenScope, elseScope *Scope) {
	thenScope = NewScope(inf.scope)
	elseScope = NewScope(inf.scope)
	if cond != nil {
		if bin, ok := cond.(*ast.BinaryExpr); ok {
			if bin.Op == "!=" {
				if id, ok := bin.Left.(*ast.Identifier); ok {
					if _, isNil := bin.Right.(*ast.NilLit); isNil {
						if origT, ok := inf.scope.Lookup(id.Name); ok {
							thenScope.declareNarrowed(inf.scope, id.Name, removeNilFromType(origT))
						}
					}
				} else if id, ok := bin.Right.(*ast.Identifier); ok {
					if _, isNil := bin.Left.(*ast.NilLit); isNil {
						if origT, ok := inf.scope.Lookup(id.Name); ok {
							thenScope.declareNarrowed(inf.scope, id.Name, removeNilFromType(origT))
						}
					}
				}
			} else if bin.Op == "==" {
				if id, ok := bin.Left.(*ast.Identifier); ok {
					if _, isNil := bin.Right.(*ast.NilLit); isNil {
						if origT, ok := inf.scope.Lookup(id.Name); ok {
							elseScope.declareNarrowed(inf.scope, id.Name, removeNilFromType(origT))
						}
					}
				} else if id, ok := bin.Right.(*ast.Identifier); ok {
					if _, isNil := bin.Left.(*ast.NilLit); isNil {
						if origT, ok := inf.scope.Lookup(id.Name); ok {
							elseScope.declareNarrowed(inf.scope, id.Name, removeNilFromType(origT))
						}
					}
				}
			}
		} else if isExpr, ok := cond.(*ast.IsExpr); ok {
			if id, ok := isExpr.Expr.(*ast.Identifier); ok {
				if narrowT, coveredT, err := inf.parsePatternTypeAnnot(isExpr.TypeAnnot); err == nil {
					origT, found := inf.scope.Lookup(id.Name)
					thenScope.declareNarrowed(inf.scope, id.Name, narrowTypeByPattern(origT, narrowT))
					if found {
						if elseT := removeCoveredMembers(origT, coveredT); elseT != origT {
							elseScope.declareNarrowed(inf.scope, id.Name, elseT)
						}
					}
				}
			}
		}
	}
	return thenScope, elseScope
}

func (inf *Inferencer) inferBlock(stmts []ast.Stmt) (fallthroughTypes []Type, canFallthrough bool, err error) {
	emptyTuple := &TupleType{Elems: []Type{}}
	if len(stmts) == 0 {
		return []Type{emptyTuple}, true, nil
	}

	canFallthrough = true
	currentValTypes := []Type{emptyTuple}

	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case *ast.ReturnStmt:
			var retT Type = emptyTuple
			if s.Value != nil {
				t, err := inf.inferExpr(s.Value)
				if err != nil {
					return nil, false, err
				}
				retT = t
			}
			if inf.funcCtx != nil {
				inf.funcCtx.returnTypes = append(inf.funcCtx.returnTypes, retT)
			}
			canFallthrough = false
			currentValTypes = nil

		case *ast.BreakStmt:
			var brkT Type = emptyTuple
			if s.Value != nil {
				t, err := inf.inferExpr(s.Value)
				if err != nil {
					return nil, false, err
				}
				brkT = t
			}
			if inf.breakCtx != nil {
				inf.breakCtx.breakTypes = append(inf.breakCtx.breakTypes, brkT)
			}
			canFallthrough = false
			currentValTypes = nil

		case *ast.ContinueStmt:
			if inf.breakCtx != nil && !inf.breakCtx.isLoop {
				inf.breakCtx.breakTypes = append(inf.breakCtx.breakTypes, emptyTuple)
			}
			canFallthrough = false
			currentValTypes = nil

		case *ast.ExprStmt:
			if me, isMatch := s.Value.(*ast.MatchExpr); isMatch {
				met, matchCanFT, err := inf.inferMatchExpr(me)
				if err != nil {
					return nil, false, err
				}
				if inf.ExprTypes != nil {
					inf.ExprTypes[me] = met
				}
				if !matchCanFT {
					canFallthrough = false
					currentValTypes = nil
				} else if canFallthrough {
					currentValTypes = []Type{met}
				}
				continue
			}
			if ee, isElse := s.Value.(*ast.ElseExpr); isElse {
				eet, elseCanFT, err := inf.inferElseExpr(ee)
				if err != nil {
					return nil, false, err
				}
				if inf.ExprTypes != nil {
					inf.ExprTypes[ee] = eet
				}
				if !elseCanFT {
					canFallthrough = false
					currentValTypes = nil
				} else if canFallthrough {
					currentValTypes = []Type{eet}
				}
				continue
			}

			et, err := inf.inferExpr(s.Value)
			if err != nil {
				return nil, false, err
			}
			if isExitCall(s.Value) {
				canFallthrough = false
				currentValTypes = nil
			} else if fnT, ok := isBareCallableAutoInvocation(s.Value, et); ok {
				if inf.funcCtx != nil && (inf.funcCtx.fnType == fnT || (inf.funcCtx.mirrorFnType != nil && inf.funcCtx.mirrorFnType == fnT)) {
					inf.funcCtx.selfCalled = true
				}
				if canFallthrough {
					currentValTypes = []Type{fnT.Ret}
				}
			} else {
				if canFallthrough {
					currentValTypes = []Type{et}
				}
			}

		case *ast.IfStmt:
			if s.Cond != nil {
				if _, err := inf.inferExpr(s.Cond); err != nil {
					return nil, false, err
				}
			}
			thenScope, elseScope := inf.setupIfScopes(s.Cond)
			prevScope := inf.scope
			inf.scope = thenScope
			thenFT, thenCanFT, err := inf.inferBlock(s.ThenBody)
			inf.scope = prevScope
			if err != nil {
				return nil, false, err
			}

			if len(s.ElseBody) > 0 {
				inf.scope = elseScope
				elseFT, elseCanFT, err := inf.inferBlock(s.ElseBody)
				inf.scope = prevScope
				if err != nil {
					return nil, false, err
				}

				if canFallthrough {
					if !thenCanFT && !elseCanFT {
						canFallthrough = false
						currentValTypes = nil
					} else {
						var branchTypes []Type
						if thenCanFT {
							branchTypes = append(branchTypes, thenFT...)
						}
						if elseCanFT {
							branchTypes = append(branchTypes, elseFT...)
						}
						canFallthrough = true
						currentValTypes = branchTypes
					}
				}
			} else {
				// No else body: when condition is false at runtime, evalStmt returns nil, nil,
				// so lastVal remains currentValTypes if canFallthrough was true.
				if canFallthrough && thenCanFT {
					currentValTypes = append(currentValTypes, thenFT...)
				}
			}

		case *ast.ForStmt:
			if s.Cond != nil {
				if _, err := inf.inferExpr(s.Cond); err != nil {
					return nil, false, err
				}
			}
			loopCtx := &breakTargetCtx{
				parent: inf.breakCtx,
				isLoop: true,
			}
			prevBreakCtx := inf.breakCtx
			inf.breakCtx = loopCtx
			_, _, err := inf.inferBlock(s.Body)
			inf.breakCtx = prevBreakCtx
			if err != nil {
				return nil, false, err
			}

			if canFallthrough {
				if s.Cond == nil {
					// Infinite for: loop: only exits if a break occurred
					if len(loopCtx.breakTypes) == 0 {
						canFallthrough = false
						currentValTypes = nil
					} else {
						canFallthrough = true
						currentValTypes = loopCtx.breakTypes
					}
				} else {
					// Conditional for loop: exits normally with () or with break
					canFallthrough = true
					currentValTypes = append([]Type{emptyTuple}, loopCtx.breakTypes...)
				}
			}

		default:
			stmtCanFT, err := inf.inferStmtWithFallthrough(stmt)
			if err != nil {
				return nil, false, err
			}
			if !stmtCanFT {
				canFallthrough = false
				currentValTypes = nil
			}
			// Declarations, assignments, imports, etc. do not update lastVal in evalBlock
		}
	}

	return currentValTypes, canFallthrough, nil
}

func (inf *Inferencer) inferFuncBody(body []ast.Stmt, fnType *FuncType, declaredRetType Type, pos ast.Position, entityName string, isMethod bool, structName string, mirrorFnType *FuncType) error {
	savedWarnIdx := len(inf.warnings)

	funcCtx := &funcReturnCtx{
		fnType:       fnType,
		mirrorFnType: mirrorFnType,
	}
	prevFuncCtx := inf.funcCtx
	inf.funcCtx = funcCtx
	prevBreakCtx := inf.breakCtx
	inf.breakCtx = nil
	defer func() {
		inf.funcCtx = prevFuncCtx
		inf.breakCtx = prevBreakCtx
	}()

	cleanScope := inf.scope.Clone()

	ftTypes, canFT, err := inf.inferBlock(body)
	if err != nil {
		return err
	}

	// 2-pass resolution for self-recursion when declaredRetType is unspecified
	if declaredRetType == TypeUnknown && funcCtx.selfCalled {
		var candidateTypes []Type
		for _, t := range funcCtx.returnTypes {
			if t != TypeUnknown {
				candidateTypes = append(candidateTypes, t)
			}
		}
		if canFT {
			for _, t := range ftTypes {
				if t != TypeUnknown {
					candidateTypes = append(candidateTypes, t)
				}
			}
		}

		// Prefer completely known types (not containing any nested Unknown)
		var knownTypes []Type
		for _, t := range candidateTypes {
			if !containsUnknown(t) {
				knownTypes = append(knownTypes, t)
			}
		}
		if len(knownTypes) == 0 {
			knownTypes = candidateTypes
		}

		if len(knownTypes) > 0 {
			tentativeRet := NewUnionType(knownTypes...)
			fnType.Ret = tentativeRet
			if funcCtx.mirrorFnType != nil {
				origin := inf.selfType
				if st, ok := inf.selfType.(*StructType); ok && st.GenericOrigin != nil {
					origin = st.GenericOrigin
				}
				funcCtx.mirrorFnType.Ret = ReplaceType(tentativeRet, origin, inf.selfType)
			}
			inf.warnings = inf.warnings[:savedWarnIdx]

			funcCtx.returnTypes = nil
			funcCtx.selfCalled = false
			inf.scope = cleanScope
			ftTypes, canFT, err = inf.inferBlock(body)
			if err != nil {
				return err
			}
		}
	}

	var allCollected []Type
	allCollected = append(allCollected, funcCtx.returnTypes...)
	if canFT {
		allCollected = append(allCollected, ftTypes...)
	}

	var unifiedType Type = TypeUnknown
	if len(allCollected) > 0 {
		unifiedType = NewUnionType(allCollected...)
	} else if canFT {
		unifiedType = &TupleType{Elems: []Type{}}
	}

	if declaredRetType != TypeUnknown {
		if !IsAssignableTo(unifiedType, declaredRetType) {
			if isMethod {
				return inf.posErr(pos, "return type mismatch in method '%s' of struct '%s': expected %s, got %s", entityName, structName, qual(declaredRetType, unifiedType), qual(unifiedType, declaredRetType))
			}
			return inf.posErr(pos, "return type mismatch in function '%s': expected %s, got %s", entityName, qual(declaredRetType, unifiedType), qual(unifiedType, declaredRetType))
		}
	} else if unifiedType != TypeUnknown {
		fnType.Ret = unifiedType
		if funcCtx.mirrorFnType != nil {
			origin := inf.selfType
			if st, ok := inf.selfType.(*StructType); ok && st.GenericOrigin != nil {
				origin = st.GenericOrigin
			}
			funcCtx.mirrorFnType.Ret = ReplaceType(unifiedType, origin, inf.selfType)
		}
	} else {
		if isMethod {
			inf.addWarning(pos, "Unknown type of return value in method '%s' of struct '%s'", entityName, structName)
		} else {
			inf.addWarning(pos, "Unknown type of return value in function '%s'", entityName)
		}
	}

	return nil
}

func (inf *Inferencer) posErr(pos ast.Position, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	if strings.Contains(msg, " at col ") {
		return fmt.Errorf("%s", msg)
	}
	fn := inf.filename
	if pos.Line > 0 {
		if fn != "" {
			return fmt.Errorf("%s:%d: %s at col %d", fn, pos.Line, msg, pos.Col)
		}
		return fmt.Errorf("%d: %s at col %d", pos.Line, msg, pos.Col)
	}
	if fn != "" {
		return fmt.Errorf("%s: %s", fn, msg)
	}
	return fmt.Errorf("%s", msg)
}

// UseLegacyEvaluation preserves the original unchecked evaluator's inference
// identity and cache rules. Set before inference, not between inputs.
func (inf *Inferencer) UseLegacyEvaluation() { inf.legacyEvaluation = true }

// CheckedProgram reports whether evidence was recorded for exactly one
// successful program. The checked evaluator requires a fresh snapshot.
func (inf *Inferencer) CheckedProgram(prog *ast.Program) bool {
	return inf != nil && prog != nil && inf.checkedProgram == prog && inf.PatternTypes != nil && !inf.legacyEvaluation && inf.inferenceRuns == 1
}

func (inf *Inferencer) InferProgram(prog *ast.Program) error {
	inf.checkedProgram = nil
	inf.inferenceRuns++
	if !inf.declFilePending {
		inf.unit = typeid.NewUnit()
		inf.declModule, inf.declModuleName = "", ""
		if !inf.legacyEvaluation {
			if prog.Filename != "" && prog.Filename != "-" && prog.Filename != "-e" {
				inf.declModule = canonicalModulePath(prog.Filename)
			} else {
				if inf.anonymousModule == "" {
					inf.anonymousModule = inf.unit
				}
				inf.declModule = inf.anonymousModule
			}
		}
	}
	inf.declFilePending = false
	if prog.Filename != "" {
		inf.filename = prog.Filename
	}
	for _, stmt := range prog.Body {
		if err := inf.inferStmt(stmt); err != nil {
			return inf.nodeErr(stmt, "%s", err.Error())
		}
	}
	if inf.PatternTypes != nil && !inf.legacyEvaluation {
		inf.checkedProgram = prog
	}
	return nil
}

func (inf *Inferencer) inferStmt(stmt ast.Stmt) error {
	_, err := inf.inferStmtWithFallthrough(stmt)
	return err
}

func (inf *Inferencer) inferExprWithFallthrough(expr ast.Expr) (Type, bool, error) {
	switch e := expr.(type) {
	case *ast.MatchExpr:
		t, canFT, err := inf.inferMatchExpr(e)
		if err == nil && inf.ExprTypes != nil {
			inf.ExprTypes[e] = t
		}
		return t, canFT, err
	case *ast.ElseExpr:
		t, canFT, err := inf.inferElseExpr(e)
		if err == nil && inf.ExprTypes != nil {
			inf.ExprTypes[e] = t
		}
		return t, canFT, err
	default:
		t, err := inf.inferExpr(expr)
		if err != nil {
			return nil, false, err
		}
		return t, !isExitCall(expr), nil
	}
}

func (inf *Inferencer) inferStmtWithFallthrough(stmt ast.Stmt) (bool, error) {
	switch s := stmt.(type) {
	case *ast.VarDecl:
		valType, valCanFT, err := inf.inferExprWithFallthrough(s.Value)
		if err != nil {
			return false, err
		}
		targetType := valType
		if s.TypeAnnot != "" {
			expected, err := inf.parseTypeAnnot(s.TypeAnnot)
			if err != nil {
				return false, err
			}
			if valCanFT && !IsAssignableTo(valType, expected) {
				return false, inf.nodeErr(s, "type mismatch for variable '%s': expected %s, got %s", s.Name, qual(expected, valType), qual(valType, expected))
			}
			targetType = expected
		} else if valCanFT && targetType == TypeUnknown && !isEmptyCollection(s.Value) {
			inf.addWarning(s.Pos(), "Unknown type of variable '%s'", s.Name)
		}
		// Enforce same-scope duplicate declaration prohibition
		if err := inf.scope.Declare(s.Name, targetType); err != nil {
			return false, inf.nodeErr(s, "%s", err.Error())
		}
		return valCanFT, nil

	case *ast.UnpackDecl:
		valT, valCanFT, err := inf.inferExprWithFallthrough(s.Value)
		if err != nil {
			return false, err
		}
		if !valCanFT {
			valT = TypeUnknown
		}
		if valT != TypeUnknown && !TypesCanOverlap(valT, &TupleType{IsVariadic: true}) {
			return false, inf.nodeErr(s, "cannot unpack non-tuple type %s", valT.String())
		}
		if tup, ok := valT.(*TupleType); ok {
			reqCount := len(s.Pattern.Elements)
			if s.Pattern.RestName != "" {
				if !tup.IsVariadic && len(tup.Elems) < reqCount {
					return false, inf.nodeErr(s, "not enough elements to unpack into tuple pattern: got %d, need at least %d", len(tup.Elems), reqCount)
				}
			} else {
				if tup.IsVariadic {
					return false, inf.nodeErr(s, "cannot unpack infinite tuple into fixed-length pattern")
				}
				if len(tup.Elems) != reqCount {
					return false, inf.nodeErr(s, "element count mismatch in unpack: expected %d, got %d", reqCount, len(tup.Elems))
				}
			}
		}
		elemTypes, restType, _ := extractTupleBindingTypes(valT, len(s.Pattern.Elements), s.Pattern.RestName != "")
		seenNames := make(map[string]bool)
		for i, name := range s.Pattern.Elements {
			if name != "_" {
				if seenNames[name] {
					return false, inf.nodeErr(s, "duplicate variable %s in unpack pattern", name)
				}
				seenNames[name] = true
				if err := inf.scope.Declare(name, elemTypes[i]); err != nil {
					return false, inf.nodeErr(s, "%s", err.Error())
				}
			}
		}
		if s.Pattern.RestName != "" && s.Pattern.RestName != "_" {
			if seenNames[s.Pattern.RestName] {
				return false, inf.nodeErr(s, "duplicate variable %s in unpack pattern", s.Pattern.RestName)
			}
			seenNames[s.Pattern.RestName] = true
			if err := inf.scope.Declare(s.Pattern.RestName, restType); err != nil {
				return false, inf.nodeErr(s, "%s", err.Error())
			}
		}
		return valCanFT, nil

	default:
		return true, inf.inferOtherStmt(stmt)
	}
}

func (inf *Inferencer) inferOtherStmt(stmt ast.Stmt) error {
	switch s := stmt.(type) {
	case *ast.FuncDef:
		var origScope *Scope
		var typeParamDefs []TypeParamDef
		if len(s.TypeParams) > 0 {
			origScope = inf.scope
			tpScope := NewScope(inf.scope)
			tpTypes := make([]*TypeParamType, len(s.TypeParams))
			for i, tp := range s.TypeParams {
				tpType := &TypeParamType{Name: inf.paramName(&s.TypeParams[i])}
				inf.recordParamOrigin(tpType, tp)
				tpTypes[i] = tpType
				_ = tpScope.DeclareType(tp.Name, tpType)
			}
			inf.scope = tpScope
			typeParamDefs = make([]TypeParamDef, len(s.TypeParams))
			for i, tp := range s.TypeParams {
				if tp.Constraint != "" {
					cType, err := inf.parseConstraint(tp.Constraint, tpTypes[i])
					if err != nil {
						inf.scope = origScope
						return err
					}
					tpTypes[i].Constraint = cType
				}
				var defType Type
				if tp.Default != "" {
					dType, err := inf.parseTypeAnnot(tp.Default)
					if err != nil {
						inf.scope = origScope
						return err
					}
					defType = dType
				}
				typeParamDefs[i] = TypeParamDef{Name: tpTypes[i].Name, Constraint: tpTypes[i].Constraint, Default: defType}
			}
			defaultBindings := make(map[string]Type)
			for _, tp := range typeParamDefs {
				curDefault := tp.Default
				if curDefault != nil {
					curDefault = Substitute(curDefault, defaultBindings)
					defaultBindings[tp.Name] = curDefault
				}
				if tp.Constraint != nil && curDefault != nil {
					curConstraint := Substitute(tp.Constraint, defaultBindings)
					if !ContainsSelfOrParam(curConstraint) && !ContainsSelfOrParam(curDefault) {
						if !IsAssignableTo(curDefault, curConstraint) {
							inf.scope = origScope
							return inf.nodeErr(s, "default type %s does not satisfy constraint %s for type parameter %s", qual(curDefault, curConstraint), qual(curConstraint, curDefault), shownName(tp.Name))
						}
					}
				}
			}
		}

		paramTypes := make([]Type, len(s.Params))
		callerParamTypes := make([]Type, len(s.Params))
		isVariadic := false
		minArity := 0
		for i, p := range s.Params {
			var elemType Type = TypeUnknown
			if p.TypeAnnot != "" {
				t, err := inf.parseTypeAnnot(p.TypeAnnot)
				if err != nil {
					if origScope != nil {
						inf.scope = origScope
					}
					return err
				}
				elemType = t
			} else {
				inf.addWarning(p.Pos(), "Unknown type of parameter '%s' in function '%s'", p.Name, s.Name)
			}
			if p.DefaultValue != nil {
				defT, err := inf.inferExpr(p.DefaultValue)
				if err != nil {
					if origScope != nil {
						inf.scope = origScope
					}
					return err
				}
				if elemType != TypeUnknown && !IsAssignableTo(defT, elemType) {
					if origScope != nil {
						inf.scope = origScope
					}
					return inf.nodeErr(p.DefaultValue, "type mismatch in default value for parameter '%s': expected %s, got %s", p.Name, qual(elemType, defT), qual(defT, elemType))
				}
			} else if !p.IsVariadic {
				minArity++
			}
			if p.IsVariadic {
				isVariadic = true
				callerParamTypes[i] = elemType
				emptyTuple := &TupleType{Elems: []Type{}}
				streamTuple := &TupleType{Elems: []Type{elemType}, IsVariadic: true}
				paramTypes[i] = NewUnionType(emptyTuple, streamTuple)
			} else {
				callerParamTypes[i] = elemType
				paramTypes[i] = elemType
			}
		}
		maxArity := len(s.Params)
		if isVariadic {
			maxArity = -1
		}
		var blockT Type
		blockOpt := false
		if s.BlockParam != nil {
			blockT = TypeUnknown
			if s.BlockParam.TypeAnnot != "" {
				t, err := inf.parseTypeAnnot(s.BlockParam.TypeAnnot)
				if err != nil {
					if origScope != nil {
						inf.scope = origScope
					}
					return err
				}
				blockT = t
			} else {
				inf.addWarning(s.BlockParam.Pos(), "Unknown type of block parameter '&%s' in function '%s'", s.BlockParam.Name, s.Name)
			}
			blockOpt = (s.BlockParam.DefaultValue != nil)
			if s.BlockParam.DefaultValue != nil {
				defT, err := inf.inferExpr(s.BlockParam.DefaultValue)
				if err != nil {
					if origScope != nil {
						inf.scope = origScope
					}
					return err
				}
				if blockT != TypeUnknown && !IsAssignableTo(defT, blockT) {
					if origScope != nil {
						inf.scope = origScope
					}
					return inf.nodeErr(s.BlockParam.DefaultValue, "type mismatch in default value for block parameter '&%s': expected %s, got %s", s.BlockParam.Name, qual(blockT, defT), qual(defT, blockT))
				}
			}
		}

		var declaredRetType Type = TypeUnknown
		if s.ReturnType != "" {
			t, err := inf.parseTypeAnnot(s.ReturnType)
			if err != nil {
				if origScope != nil {
					inf.scope = origScope
				}
				return err
			}
			declaredRetType = t
		}

		fnType := &FuncType{
			TypeParams: typeParamDefs,
			Arg: &TupleType{
				Elems:      callerParamTypes,
				IsVariadic: isVariadic,
			},
			MinArity:   minArity,
			MaxArity:   maxArity,
			BlockParam: blockT,
			BlockOpt:   blockOpt,
			Ret:        declaredRetType,
		}
		if inf.StmtTypes != nil {
			inf.StmtTypes[s] = fnType
		}
		// Function declaration in enclosing scope
		declScope := inf.scope
		if origScope != nil {
			declScope = origScope
		}
		if err := declScope.Declare(s.Name, fnType); err != nil {
			if origScope != nil {
				inf.scope = origScope
			}
			return inf.nodeErr(s, "%s", err.Error())
		}

		// Create child scope for function parameters and body (shadowing allowed)
		childScope := NewScope(inf.scope)
		for i, p := range s.Params {
			if err := childScope.Declare(p.Name, paramTypes[i]); err != nil {
				if origScope != nil {
					inf.scope = origScope
				}
				return inf.nodeErr(s, "duplicate parameter '%s' in function '%s'", p.Name, s.Name)
			}
		}
		if s.BlockParam != nil {
			if err := childScope.Declare(s.BlockParam.Name, blockT); err != nil {
				if origScope != nil {
					inf.scope = origScope
				}
				return inf.nodeErr(s, "duplicate parameter '&%s' in function '%s'", s.BlockParam.Name, s.Name)
			}
		}

		prevScope := inf.scope
		inf.scope = childScope
		err := inf.inferFuncBody(s.Body, fnType, declaredRetType, s.Pos(), s.Name, false, "", nil)
		inf.scope = prevScope
		if origScope != nil {
			inf.scope = origScope
		}
		if err != nil {
			return err
		}
		return nil

	case *ast.ExprStmt:
		_, err := inf.inferExpr(s.Value)
		return err

	case *ast.ReturnStmt:
		if s.Value != nil {
			_, err := inf.inferExpr(s.Value)
			return err
		}
		return nil

	case *ast.BreakStmt:
		if s.Value != nil {
			_, err := inf.inferExpr(s.Value)
			return err
		}
		return nil

	case *ast.ContinueStmt:
		return nil

	case *ast.ForStmt:
		if s.Cond != nil {
			_, err := inf.inferExpr(s.Cond)
			if err != nil {
				return err
			}
		}
		for _, bStmt := range s.Body {
			if err := inf.inferStmt(bStmt); err != nil {
				return err
			}
		}
		return nil

	case *ast.IfStmt:
		if s.Cond != nil {
			if _, err := inf.inferExpr(s.Cond); err != nil {
				return err
			}
		}
		thenScope, elseScope := inf.setupIfScopes(s.Cond)
		prevScope := inf.scope
		inf.scope = thenScope
		for _, bStmt := range s.ThenBody {
			if err := inf.inferStmt(bStmt); err != nil {
				inf.scope = prevScope
				return err
			}
		}
		inf.scope = prevScope
		if len(s.ElseBody) > 0 {
			inf.scope = elseScope
			for _, bStmt := range s.ElseBody {
				if err := inf.inferStmt(bStmt); err != nil {
					inf.scope = prevScope
					return err
				}
			}
			inf.scope = prevScope
		}
		return nil

	case *ast.MemberAssignStmt:
		targetT, err := inf.inferExpr(s.Target)
		if err != nil {
			return err
		}
		effTargetT := targetT
		if tp, ok := targetT.(*TypeParamType); ok && tp.Constraint != nil {
			effTargetT = tp.Constraint
		}
		st, ok := effTargetT.(*StructType)
		if !ok {
			return inf.nodeErr(s, "cannot assign member '%s' on non-struct type %s", s.Member, targetT)
		}
		expectedT, ok := st.Fields[s.Member]
		if !ok {
			return inf.nodeErr(s, "struct '%s' has no field '%s'", st.Name, s.Member)
		}
		valT, err := inf.inferExpr(s.Value)
		if err != nil {
			return err
		}
		if !IsAssignableTo(valT, expectedT) {
			return inf.nodeErr(s, "cannot assign type %s to field '%s' of type %s in struct '%s'", qual(valT, expectedT), s.Member, qual(expectedT, valT), st.Name)
		}
		return nil

	case *ast.StructDef:
		if err := inf.checkDuplicateStructMembers(s); err != nil {
			return err
		}
		var origScope *Scope
		prevSelfType := inf.selfType
		defer func() { inf.selfType = prevSelfType }()

		st := &StructType{
			Name:            s.Name,
			DeclID:          inf.DeclarationID(s.Pos()),
			DeclModule:      inf.declModule,
			DeclModuleName:  inf.declModuleName,
			DeclFilename:    inf.filename,
			Fields:          make(map[string]Type),
			FieldOrder:      make([]string, 0),
			Embedded:        make([]*StructType, 0),
			DirectFields:    make(map[string]bool),
			AmbiguousFields: make(map[string]bool),
			Methods:         make(map[string]*FuncType),
		}
		inf.selfType = st
		if inf.StmtTypes != nil {
			inf.StmtTypes[s] = st
		}

		var typeParamDefs []TypeParamDef
		if len(s.TypeParams) > 0 {
			origScope = inf.scope
			tpScope := NewScope(inf.scope)
			tpTypes := make([]*TypeParamType, len(s.TypeParams))
			for i, tp := range s.TypeParams {
				tpType := &TypeParamType{Name: inf.paramName(&s.TypeParams[i])}
				inf.recordParamOrigin(tpType, tp)
				tpTypes[i] = tpType
				_ = tpScope.DeclareType(tp.Name, tpType)
			}
			inf.scope = tpScope
			typeParamDefs = make([]TypeParamDef, len(s.TypeParams))
			for i, tp := range s.TypeParams {
				if tp.Constraint != "" {
					cType, err := inf.parseConstraint(tp.Constraint, tpTypes[i])
					if err != nil {
						inf.scope = origScope
						return err
					}
					tpTypes[i].Constraint = cType
				}
				var defType Type
				if tp.Default != "" {
					dType, err := inf.parseTypeAnnot(tp.Default)
					if err != nil {
						inf.scope = origScope
						return err
					}
					defType = dType
				}
				/* struct type param */
				typeParamDefs[i] = TypeParamDef{Name: tpTypes[i].Name, Constraint: tpTypes[i].Constraint, Default: defType}
			}
		}
		st.TypeParams = typeParamDefs

		// Declare struct type in enclosing scope so methods/self can reference it
		declScope := inf.scope
		if origScope != nil {
			declScope = origScope
		}
		if err := declScope.DeclareType(s.Name, st); err != nil {
			if origScope != nil {
				inf.scope = origScope
			}
			return inf.nodeErr(s, "%s", err.Error())
		}

		// Process fields
		embSeen := make(map[string]bool)
		for _, f := range s.Fields {
			if f.IsEmbedded {
				if embSeen[f.Name] {
					st.AmbiguousFields[f.Name] = true
				}
				embSeen[f.Name] = true
				embType, err := inf.parseTypeAnnot(f.TypeAnnot)
				if err != nil {
					if origScope != nil {
						inf.scope = origScope
					}
					return inf.nodeErr(s, "undefined embedded struct '%s' in struct '%s'", f.TypeAnnot, s.Name)
				}
				embStruct, ok := embType.(*StructType)
				if !ok {
					if origScope != nil {
						inf.scope = origScope
					}
					return inf.nodeErr(s, "cannot embed non-struct type '%s' in struct '%s'", f.TypeAnnot, s.Name)
				}
				st.Embedded = append(st.Embedded, embStruct)
				st.Fields[f.Name] = embStruct
				st.FieldOrder = append(st.FieldOrder, f.Name)
			} else {
				st.DirectFields[f.Name] = true
				fieldType, err := inf.parseTypeAnnot(f.TypeAnnot)
				if err != nil {
					if origScope != nil {
						inf.scope = origScope
					}
					return err
				}
				st.Fields[f.Name] = fieldType
				st.FieldOrder = append(st.FieldOrder, f.Name)
			}
		}

		// A field and a method with the same name in one struct are rejected, like in Go.
		// Promoted members of embedded structs are not affected.
		for _, m := range s.Methods {
			for _, f := range s.Fields {
				if f.Name != m.Name {
					continue
				}
				pos := m.Position
				if f.Position.Line > pos.Line || (f.Position.Line == pos.Line && f.Position.Col > pos.Col) {
					pos = f.Position
				}
				if origScope != nil {
					inf.scope = origScope
				}
				return inf.posErr(pos, "field and method with the same name '%s' in struct '%s'", m.Name, s.Name)
			}
		}

		// Process methods in two passes:
		// Pass A: Build and register method signatures on st.Methods so self-calls and forward calls work
		type methodWorkItem struct {
			methodDef       *ast.FuncDef
			methodType      *FuncType
			methodScope     *Scope
			declaredRetType Type
		}
		var methodItems []*methodWorkItem

		for _, m := range s.Methods {
			fieldScope := NewScope(inf.scope)
			fieldScope.isFieldScope = true
			_ = fieldScope.Declare("self", st)
			for fName, fType := range st.Fields {
				_ = fieldScope.Declare(fName, fType)
			}
			methodScope := NewScope(fieldScope)

			var mTypeParams []TypeParamDef
			prevInfScope := inf.scope
			if len(m.TypeParams) > 0 {
				mScope := NewScope(methodScope)
				tpTypes := make([]*TypeParamType, len(m.TypeParams))
				for i, tp := range m.TypeParams {
					tpTypes[i] = &TypeParamType{Name: inf.paramName(&m.TypeParams[i])}
					inf.recordParamOrigin(tpTypes[i], tp)
					_ = mScope.DeclareType(tp.Name, tpTypes[i])
				}
				inf.scope = mScope
				mTypeParams = make([]TypeParamDef, len(m.TypeParams))
				for i, tp := range m.TypeParams {
					if tp.Constraint != "" {
						cType, err := inf.parseConstraint(tp.Constraint, tpTypes[i])
						if err != nil {
							inf.scope = prevInfScope
							if origScope != nil {
								inf.scope = origScope
							}
							return err
						}
						tpTypes[i].Constraint = cType
					}
					var defType Type
					if tp.Default != "" {
						dType, err := inf.parseTypeAnnot(tp.Default)
						if err != nil {
							inf.scope = prevInfScope
							if origScope != nil {
								inf.scope = origScope
							}
							return err
						}
						defType = dType
					}
					mTypeParams[i] = TypeParamDef{Name: tpTypes[i].Name, Constraint: tpTypes[i].Constraint, Default: defType}
				}
				defaultBindings := make(map[string]Type)
				for _, tp := range mTypeParams {
					curDefault := tp.Default
					if curDefault != nil {
						curDefault = Substitute(curDefault, defaultBindings)
						defaultBindings[tp.Name] = curDefault
					}
					if tp.Constraint != nil && curDefault != nil {
						curConstraint := Substitute(tp.Constraint, defaultBindings)
						if !ContainsSelfOrParam(curConstraint) && !ContainsSelfOrParam(curDefault) {
							if !IsAssignableTo(curDefault, curConstraint) {
								if len(m.TypeParams) > 0 {
									inf.scope = prevInfScope
								}
								if origScope != nil {
									inf.scope = origScope
								}
								return inf.nodeErr(s, "default type %s does not satisfy constraint %s for type parameter %s in method '%s'", qual(curDefault, curConstraint), qual(curConstraint, curDefault), shownName(tp.Name), m.Name)
							}
						}
					}
				}
				methodScope = mScope
			}

			isVariadic := false
			callerParamTypes := make([]Type, 0, len(m.Params))
			for _, p := range m.Params {
				if p.Name == "self" {
					continue
				}
				var pType Type = TypeUnknown
				if p.TypeAnnot != "" {
					t, err := inf.parseTypeAnnot(p.TypeAnnot)
					if err != nil {
						if len(m.TypeParams) > 0 {
							inf.scope = prevInfScope
						}
						if origScope != nil {
							inf.scope = origScope
						}
						return err
					}
					pType = t
				} else if m.Name == "init" {
					if fieldT, ok := st.Fields[p.Name]; ok {
						if p.IsVariadic {
							if tup, isTup := fieldT.(*TupleType); isTup && len(tup.Elems) > 0 {
								pType = tup.Elems[0]
							} else {
								pType = fieldT
							}
						} else {
							pType = fieldT
						}
					}
				}
				if pType == TypeUnknown {
					inf.addWarning(p.Pos(), "Unknown type of parameter '%s' in method '%s' of struct '%s'", p.Name, m.Name, s.Name)
				}

				if p.IsVariadic {
					isVariadic = true
					callerParamTypes = append(callerParamTypes, pType)
					emptyTuple := &TupleType{Elems: []Type{}}
					streamTuple := &TupleType{Elems: []Type{pType}, IsVariadic: true}
					_ = methodScope.Declare(p.Name, NewUnionType(emptyTuple, streamTuple))
				} else {
					callerParamTypes = append(callerParamTypes, pType)
					_ = methodScope.Declare(p.Name, pType)
				}
			}

			minArity := 0
			for _, p := range m.Params {
				if p.Name == "self" {
					continue
				}
				if p.DefaultValue == nil && !p.IsVariadic {
					minArity++
				}
			}
			maxArity := len(callerParamTypes)
			if isVariadic {
				maxArity = -1
			}
			var blockT Type
			blockOpt := false
			if m.BlockParam != nil {
				blockT = TypeUnknown
				if m.BlockParam.TypeAnnot != "" {
					t, err := inf.parseTypeAnnot(m.BlockParam.TypeAnnot)
					if err != nil {
						if len(m.TypeParams) > 0 {
							inf.scope = prevInfScope
						}
						if origScope != nil {
							inf.scope = origScope
						}
						return err
					}
					blockT = t
				} else {
					inf.addWarning(m.BlockParam.Pos(), "Unknown type of block parameter '&%s' in method '%s' of struct '%s'", m.BlockParam.Name, m.Name, s.Name)
				}
				blockOpt = (m.BlockParam.DefaultValue != nil)
				_ = methodScope.Declare(m.BlockParam.Name, blockT)
			}

			var declaredRetType Type = TypeUnknown
			if m.ReturnType != "" {
				t, err := inf.parseTypeAnnot(m.ReturnType)
				if err != nil {
					if len(m.TypeParams) > 0 {
						inf.scope = prevInfScope
					}
					if origScope != nil {
						inf.scope = origScope
					}
					return inf.nodeErr(m, "%s", err.Error())
				}
				declaredRetType = t
			} else if m.Name == "init" {
				declaredRetType = st
			}

			if len(m.TypeParams) > 0 {
				inf.scope = prevInfScope
			}

			mType := &FuncType{
				TypeParams: mTypeParams,
				Arg: &TupleType{
					Elems:      callerParamTypes,
					IsVariadic: isVariadic,
				},
				MinArity:   minArity,
				MaxArity:   maxArity,
				BlockParam: blockT,
				BlockOpt:   blockOpt,
				Ret:        declaredRetType,
			}

			methodItems = append(methodItems, &methodWorkItem{
				methodDef:       m,
				methodType:      mType,
				methodScope:     methodScope,
				declaredRetType: declaredRetType,
			})

			if existing, ok := st.Methods[m.Name]; ok && (m.Name == "+" || m.Name == "-") {
				var unaryFT, binaryFT *FuncType
				if mType.MaxArity == 0 && existing.MinArity >= 1 {
					unaryFT = mType
					binaryFT = existing
				} else if existing.MaxArity == 0 && mType.MinArity >= 1 {
					unaryFT = existing
					binaryFT = mType
				}
				if unaryFT != nil && binaryFT != nil {
					ret := binaryFT.Ret
					if !unaryFT.Ret.Equals(binaryFT.Ret) {
						ret = NewUnionType(unaryFT.Ret, binaryFT.Ret)
					}
					st.Methods[m.Name] = &FuncType{
						TypeParams:    binaryFT.TypeParams,
						Arg:           binaryFT.Arg,
						OverloadUnion: fmt.Sprintf("%s | %s", unaryFT.String(), binaryFT.String()),
						Overloads:     []*FuncType{unaryFT, binaryFT},
						MinArity:      0,
						MaxArity:      binaryFT.MaxArity,
						Ret:           ret,
					}
				} else {
					st.Methods[m.Name] = mType
				}
			} else {
				st.Methods[m.Name] = mType
			}
		}

		if _, hasInit := st.Methods["init"]; !hasInit {
			var initParamTypes []Type
			minArity := 0
			for _, f := range s.Fields {
				if f.IsEmbedded {
					continue
				}
				initParamTypes = append(initParamTypes, st.Fields[f.Name])
				if f.DefaultValue == nil {
					minArity++
				}
			}
			st.Methods["init"] = &FuncType{
				Arg: &TupleType{
					Elems: initParamTypes,
				},
				MinArity: minArity,
				MaxArity: len(initParamTypes),
				Ret:      st,
			}
		}

		// Validate default type parameters against constraints now that methods and fields are registered
		defaultBindings := make(map[string]Type)
		for _, tp := range st.TypeParams {
			curDefault := tp.Default
			if curDefault != nil {
				curDefault = Substitute(curDefault, defaultBindings)
				defaultBindings[tp.Name] = curDefault
			}
			if tp.Constraint != nil && curDefault != nil {
				curConstraint := Substitute(tp.Constraint, defaultBindings)
				if !ContainsSelfOrParam(curConstraint) && !ContainsSelfOrParam(curDefault) {
					if !IsAssignableTo(curDefault, curConstraint) {
						if origScope != nil {
							inf.scope = origScope
						}
						return inf.nodeErr(s, "default type %s does not satisfy constraint %s for type parameter %s", qual(curDefault, curConstraint), qual(curConstraint, curDefault), shownName(tp.Name))
					}
				}
			}
		}

		// Pass B: Infer method bodies using inferFuncBody
		// If struct is generic, Self and self in method bodies must refer to Box[T1, T2] instead of bare Box.
		passBSelfType := Type(st)
		var pInst *StructType
		if len(st.TypeParams) > 0 {
			tpArgs := make([]Type, len(st.TypeParams))
			for i, tp := range st.TypeParams {
				tpArgs[i] = &TypeParamType{Name: tp.Name, Constraint: tp.Constraint}
				inf.recordParamOrigin(tpArgs[i].(*TypeParamType), s.TypeParams[i])
			}
			passBSelfType = InstantiateStruct(st, tpArgs)
			if p, ok := passBSelfType.(*StructType); ok {
				pInst = p
			}
		}
		prevPassBSelf := inf.selfType
		inf.selfType = passBSelfType

		for _, item := range methodItems {
			m := item.methodDef
			prevScope := inf.scope
			inf.scope = item.methodScope
			checkDeclaredRet := item.declaredRetType
			if passBSelfType != st {
				checkDeclaredRet = ReplaceType(checkDeclaredRet, st, passBSelfType)
				for sc := item.methodScope; sc != nil && sc != origScope && sc != prevScope; sc = sc.parent {
					if _, hasSelf := sc.bindings["self"]; hasSelf {
						sc.bindings["self"] = passBSelfType
					}
					for name, bType := range sc.bindings {
						if name != "self" {
							subB := ReplaceType(bType, st, passBSelfType)
							if subB != bType {
								sc.bindings[name] = subB
							}
						}
					}
				}
			} else if checkDeclaredRet != nil && checkDeclaredRet.Equals(st) {
				checkDeclaredRet = passBSelfType
			}
			if m.Name == "init" {
				checkDeclaredRet = TypeUnknown
			}

			var mirrorFn *FuncType
			if pInst != nil {
				if pm, ok := pInst.Methods[m.Name]; ok && pm != nil {
					if len(pm.Overloads) > 0 {
						for _, ov := range pm.Overloads {
							if ov.MinArity == item.methodType.MinArity && ov.MaxArity == item.methodType.MaxArity {
								mirrorFn = ov
								break
							}
						}
					} else {
						mirrorFn = pm
					}
				}
			}

			paramIdx := 0
			for _, p := range m.Params {
				if p.Name == "self" {
					continue
				}
				if p.DefaultValue != nil {
					defT, err := inf.inferExpr(p.DefaultValue)
					if err != nil {
						inf.selfType = prevPassBSelf
						inf.scope = prevScope
						if origScope != nil {
							inf.scope = origScope
						}
						return err
					}
					var pExpected Type = TypeUnknown
					if tup, ok := item.methodType.Arg.(*TupleType); ok && paramIdx < len(tup.Elems) {
						pExpected = tup.Elems[paramIdx]
						if passBSelfType != st {
							pExpected = ReplaceType(pExpected, st, passBSelfType)
						}
					}
					if pExpected != TypeUnknown && !IsAssignableTo(defT, pExpected) {
						inf.selfType = prevPassBSelf
						inf.scope = prevScope
						if origScope != nil {
							inf.scope = origScope
						}
						return inf.nodeErr(p.DefaultValue, "type mismatch in default value for parameter '%s': expected %s, got %s", p.Name, qual(pExpected, defT), qual(defT, pExpected))
					}
				}
				paramIdx++
			}

			if m.BlockParam != nil && m.BlockParam.DefaultValue != nil {
				defT, err := inf.inferExpr(m.BlockParam.DefaultValue)
				if err != nil {
					inf.selfType = prevPassBSelf
					inf.scope = prevScope
					if origScope != nil {
						inf.scope = origScope
					}
					return err
				}
				bExpected := item.methodType.BlockParam
				if passBSelfType != st && bExpected != nil {
					bExpected = ReplaceType(bExpected, st, passBSelfType)
				}
				if bExpected != nil && bExpected != TypeUnknown && !IsAssignableTo(defT, bExpected) {
					inf.selfType = prevPassBSelf
					inf.scope = prevScope
					if origScope != nil {
						inf.scope = origScope
					}
					return inf.nodeErr(m.BlockParam.DefaultValue, "type mismatch in default value for block parameter '&%s': expected %s, got %s", m.BlockParam.Name, qual(bExpected, defT), qual(defT, bExpected))
				}
			}

			err := inf.inferFuncBody(m.Body, item.methodType, checkDeclaredRet, m.Pos(), m.Name, true, s.Name, mirrorFn)
			inf.scope = prevScope
			if err != nil {
				inf.selfType = prevPassBSelf
				if origScope != nil {
					inf.scope = origScope
				}
				return err
			}
			if m.Name == "init" {
				item.methodType.Ret = st
				if mirrorFn != nil {
					mirrorFn.Ret = passBSelfType
				}
			}
		}
		inf.selfType = prevPassBSelf

		// Rebuild overloaded operator method types (+ / -) now that method bodies have inferred Ret
		for _, opName := range []string{"+", "-"} {
			if existing, ok := st.Methods[opName]; ok && len(existing.Overloads) == 2 {
				unaryFT := existing.Overloads[0]
				binaryFT := existing.Overloads[1]
				ret := binaryFT.Ret
				if !unaryFT.Ret.Equals(binaryFT.Ret) {
					ret = NewUnionType(unaryFT.Ret, binaryFT.Ret)
				}
				existing.Ret = ret
				existing.OverloadUnion = fmt.Sprintf("%s | %s", unaryFT.String(), binaryFT.String())
				if passBSelfType != st {
					if pInst, ok := passBSelfType.(*StructType); ok {
						if pExisting, pOk := pInst.Methods[opName]; pOk && pExisting != nil && len(pExisting.Overloads) == 2 {
							pUnary := pExisting.Overloads[0]
							pBinary := pExisting.Overloads[1]
							pRet := pBinary.Ret
							if !pUnary.Ret.Equals(pBinary.Ret) {
								pRet = NewUnionType(pUnary.Ret, pBinary.Ret)
							}
							pExisting.Ret = pRet
							pExisting.OverloadUnion = fmt.Sprintf("%s | %s", pUnary.String(), pBinary.String())
						}
					}
				}
			}
		}

		st.ClearInstCache()
		if origScope != nil {
			inf.scope = origScope
		}
		return nil

	case *ast.InterfaceDef:
		var origScope *Scope
		prevSelfType := inf.selfType
		inf.selfType = TypeSelf
		defer func() { inf.selfType = prevSelfType }()
		var typeParamDefs []TypeParamDef
		if len(s.TypeParams) > 0 {
			origScope = inf.scope
			tpScope := NewScope(inf.scope)
			tpTypes := make([]*TypeParamType, len(s.TypeParams))
			for i, tp := range s.TypeParams {
				tpType := &TypeParamType{Name: inf.paramName(&s.TypeParams[i])}
				inf.recordParamOrigin(tpType, tp)
				tpTypes[i] = tpType
				_ = tpScope.DeclareType(tp.Name, tpType)
			}
			inf.scope = tpScope
			typeParamDefs = make([]TypeParamDef, len(s.TypeParams))
			for i, tp := range s.TypeParams {
				if tp.Constraint != "" {
					cType, err := inf.parseConstraint(tp.Constraint, tpTypes[i])
					if err != nil {
						inf.scope = origScope
						return err
					}
					tpTypes[i].Constraint = cType
				}
				var defType Type
				if tp.Default != "" {
					dType, err := inf.parseTypeAnnot(tp.Default)
					if err != nil {
						inf.scope = origScope
						return err
					}
					defType = dType
				}
				/* iface type param */
				typeParamDefs[i] = TypeParamDef{Name: tpTypes[i].Name, Constraint: tpTypes[i].Constraint, Default: defType}
			}
		}

		iface := &InterfaceType{
			Name:       s.Name,
			TypeParams: typeParamDefs,
			Methods:    make(map[string]*FuncType),
			Embedded:   make([]*InterfaceType, 0),
		}

		// First, collect methods and check for conflicts from embedded interfaces
		for _, embName := range s.Embedded {
			embType, err := inf.parseTypeAnnot(embName)
			if err != nil {
				if origScope != nil {
					inf.scope = origScope
				}
				return inf.nodeErr(s, "undefined embedded interface '%s' in interface '%s'", embName, s.Name)
			}
			embIface, ok := embType.(*InterfaceType)
			if !ok {
				if origScope != nil {
					inf.scope = origScope
				}
				return inf.nodeErr(s, "cannot embed non-interface type '%s' in interface '%s'", embName, s.Name)
			}
			resolvedEmb := ResolveInterfaceForReceiver(embIface, TypeSelf)
			iface.Embedded = append(iface.Embedded, resolvedEmb)

			for mName, mSig := range resolvedEmb.Methods {
				if existingSig, exists := iface.Methods[mName]; exists {
					if inst, existing := mSig.instantiateFor(existingSig, nil); !existing.Equals(inst) {
						if origScope != nil {
							inf.scope = origScope
						}
						return inf.nodeErr(s, "conflicting method signatures for '%s' in embedded interface '%s' of '%s'", mName, embName, s.Name)
					}
				} else {
					iface.Methods[mName] = mSig
				}
			}
		}

		declScope := inf.scope
		if origScope != nil {
			declScope = origScope
		}
		if err := declScope.DeclareType(s.Name, iface); err != nil {
			if origScope != nil {
				inf.scope = origScope
			}
			return inf.nodeErr(s, "%s", err.Error())
		}

		// Next, process direct methods on interface
		for _, m := range s.Methods {
			var mTypeParams []TypeParamDef
			prevInfScope := inf.scope
			if len(m.TypeParams) > 0 {
				mScope := NewScope(inf.scope)
				tpTypes := make([]*TypeParamType, len(m.TypeParams))
				for i, tp := range m.TypeParams {
					tpTypes[i] = &TypeParamType{Name: inf.paramName(&m.TypeParams[i])}
					inf.recordParamOrigin(tpTypes[i], tp)
					_ = mScope.DeclareType(tp.Name, tpTypes[i])
				}
				inf.scope = mScope
				mTypeParams = make([]TypeParamDef, len(m.TypeParams))
				for i, tp := range m.TypeParams {
					if tp.Constraint != "" {
						cType, err := inf.parseConstraint(tp.Constraint, tpTypes[i])
						if err != nil {
							inf.scope = prevInfScope
							if origScope != nil {
								inf.scope = origScope
							}
							return err
						}
						tpTypes[i].Constraint = cType
					}
					var defType Type
					if tp.Default != "" {
						dType, err := inf.parseTypeAnnot(tp.Default)
						if err != nil {
							inf.scope = prevInfScope
							if origScope != nil {
								inf.scope = origScope
							}
							return err
						}
						defType = dType
					}
					mTypeParams[i] = TypeParamDef{Name: tpTypes[i].Name, Constraint: tpTypes[i].Constraint, Default: defType}
				}
				defaultBindings := make(map[string]Type)
				for _, tp := range mTypeParams {
					curDefault := tp.Default
					if curDefault != nil {
						curDefault = Substitute(curDefault, defaultBindings)
						defaultBindings[tp.Name] = curDefault
					}
					if tp.Constraint != nil && curDefault != nil {
						curConstraint := Substitute(tp.Constraint, defaultBindings)
						if !ContainsSelfOrParam(curConstraint) && !ContainsSelfOrParam(curDefault) {
							if !IsAssignableTo(curDefault, curConstraint) {
								if len(m.TypeParams) > 0 {
									inf.scope = prevInfScope
								}
								if origScope != nil {
									inf.scope = origScope
								}
								return inf.nodeErr(s, "default type %s does not satisfy constraint %s for type parameter %s in method '%s'", qual(curDefault, curConstraint), qual(curConstraint, curDefault), shownName(tp.Name), m.Name)
							}
						}
					}
				}
			}

			paramTypes := make([]Type, 0, len(m.Params))
			minArity := 0
			isVariadic := false
			for _, p := range m.Params {
				if p.Name == "self" {
					continue
				}
				if p.IsVariadic {
					isVariadic = true
				}
				var pType Type = TypeUnknown
				if p.TypeAnnot != "" {
					t, err := inf.parseTypeAnnot(p.TypeAnnot)
					if err != nil {
						if len(m.TypeParams) > 0 {
							inf.scope = prevInfScope
						}
						if origScope != nil {
							inf.scope = origScope
						}
						return err
					}
					pType = t
				} else {
					inf.addWarning(p.Pos(), "Unknown type of parameter '%s' in method '%s' of interface '%s'", p.Name, m.Name, s.Name)
				}
				paramTypes = append(paramTypes, pType)
				if p.DefaultValue == nil && !p.IsVariadic {
					minArity++
				}
			}
			maxArity := len(paramTypes)
			if isVariadic {
				maxArity = -1
			}
			var blockT Type
			blockOpt := false
			if m.BlockParam != nil {
				blockT = TypeUnknown
				if m.BlockParam.TypeAnnot != "" {
					t, err := inf.parseTypeAnnot(m.BlockParam.TypeAnnot)
					if err != nil {
						if len(m.TypeParams) > 0 {
							inf.scope = prevInfScope
						}
						if origScope != nil {
							inf.scope = origScope
						}
						return err
					}
					blockT = t
				} else {
					inf.addWarning(m.BlockParam.Pos(), "Unknown type of block parameter '&%s' in method '%s' of interface '%s'", m.BlockParam.Name, m.Name, s.Name)
				}
				blockOpt = (m.BlockParam.DefaultValue != nil)
			}
			var retType Type = TypeUnknown
			if m.ReturnType != "" {
				t, err := inf.parseTypeAnnot(m.ReturnType)
				if err != nil {
					if len(m.TypeParams) > 0 {
						inf.scope = prevInfScope
					}
					if origScope != nil {
						inf.scope = origScope
					}
					return err
				}
				retType = t
			} else {
				inf.addWarning(m.Pos(), "Unknown type of return value in method '%s' of interface '%s'", m.Name, s.Name)
			}

			if len(m.TypeParams) > 0 {
				inf.scope = prevInfScope
			}

			mSig := &FuncType{
				TypeParams: mTypeParams,
				Arg:        &TupleType{Elems: paramTypes, IsVariadic: isVariadic},
				MinArity:   minArity,
				MaxArity:   maxArity,
				BlockParam: blockT,
				BlockOpt:   blockOpt,
				Ret:        retType,
			}

			if existingSig, exists := iface.Methods[m.Name]; exists {
				if inst, existing := mSig.instantiateFor(existingSig, nil); !existing.Equals(inst) {
					if origScope != nil {
						inf.scope = origScope
					}
					return inf.nodeErr(s, "method '%s' in interface '%s' conflicts with embedded method signature", m.Name, s.Name)
				}
			}
			iface.Methods[m.Name] = mSig
		}

		// Validate default type parameters against constraints now that interface methods are registered
		defaultBindings := make(map[string]Type)
		for _, tp := range iface.TypeParams {
			curDefault := tp.Default
			if curDefault != nil {
				curDefault = Substitute(curDefault, defaultBindings)
				defaultBindings[tp.Name] = curDefault
			}
			if tp.Constraint != nil && curDefault != nil {
				curConstraint := Substitute(tp.Constraint, defaultBindings)
				if !ContainsSelfOrParam(curConstraint) && !ContainsSelfOrParam(curDefault) {
					if !IsAssignableTo(curDefault, curConstraint) {
						if origScope != nil {
							inf.scope = origScope
						}
						return inf.nodeErr(s, "default type %s does not satisfy constraint %s for type parameter %s", qual(curDefault, curConstraint), qual(curConstraint, curDefault), shownName(tp.Name))
					}
				}
			}
		}

		iface.ClearInstCache()
		if origScope != nil {
			inf.scope = origScope
		}
		return nil

	case *ast.ImportStmt:
		if inf.registeredModules[s.Path] {
			mod := inf.modules[s.Path]
			if s.Alias != "" && mod != nil {
				inf.modules[s.Alias] = mod
			}
			return nil
		}
		if factory, ok := builtinModuleFactories[s.Path]; ok {
			alias := s.Alias
			if alias == "" {
				alias = s.Path
			}
			mod := factory(alias)
			inf.modules[alias] = mod
			inf.modules[s.Path] = mod
		} else {
			loader := inf.moduleLoader
			if loader == nil && stdlib.IsStdlibPath(s.Path) {
				if inf.stdlibLoader == nil {
					inf.stdlibLoader = NewStdlibModuleLoader()
					if inf.legacyEvaluation {
						inf.stdlibLoader.UseLegacyEvaluation()
					}
				}
				loader = inf.stdlibLoader.Load
			}
			if loader != nil {
				mod, err := loader(s.Path)
				if err != nil {
					return err
				}
				if s.Alias != "" {
					inf.modules[s.Alias] = mod
				}
				if s.Path != "" {
					inf.modules[s.Path] = mod
				}
				if mod != nil && mod.Name != "" && (s.Alias == "" || s.Alias == s.Path) {
					inf.modules[mod.Name] = mod
				}
			}
		}
		return nil
	case *ast.ModuleDecl:
		return nil

	default:
		return nil
	}
}

func (inf *Inferencer) inferExpr(expr ast.Expr) (Type, error) {
	t, err := inf.inferExprInternal(expr)
	if err == nil && t != nil && inf != nil && inf.ExprTypes != nil && expr != nil {
		inf.ExprTypes[expr] = t
	}
	return t, err
}

func isCallableFieldType(t Type) bool {
	if t == nil || t == TypeUnknown {
		return true
	}
	switch v := t.(type) {
	case *FuncType:
		return true
	case *UnionType:
		for _, m := range v.Members {
			if isCallableFieldType(m) {
				return true
			}
		}
		return false
	case *TypeParamType:
		if v.Constraint != nil {
			return isCallableFieldType(v.Constraint)
		}
		return true
	default:
		return false
	}
}

func isGenericCalleeType(t Type) bool {
	switch v := t.(type) {
	case *StructType:
		origin := v
		if origin.GenericOrigin != nil {
			origin = origin.GenericOrigin
		}
		return len(origin.TypeParams) > 0
	case *FuncType:
		return len(v.TypeParams) > 0 && len(v.TypeArgs) == 0
	case *InterfaceType:
		origin := v
		if origin.GenericOrigin != nil {
			origin = origin.GenericOrigin
		}
		return len(origin.TypeParams) > 0
	default:
		return false
	}
}

func (inf *Inferencer) instantiateExplicitTypeArgs(e ast.Expr, targetT Type, args []Type, requireTypeParams bool) (Type, bool, error) {
	if st, ok := targetT.(*StructType); ok {
		origin := st
		if origin.GenericOrigin != nil {
			origin = origin.GenericOrigin
		}
		if !requireTypeParams || len(origin.TypeParams) > 0 {
			if err := ValidateTypeConstraints(origin.TypeParams, args); err != nil {
				return nil, false, inf.nodeErr(e, "%s", err.Error())
			}
			return InstantiateStruct(origin, args), true, nil
		}
	}
	if fnT, ok := targetT.(*FuncType); ok {
		if !requireTypeParams || (len(fnT.TypeParams) > 0 && len(fnT.TypeArgs) == 0) {
			if err := ValidateTypeConstraints(fnT.TypeParams, args); err != nil {
				return nil, false, inf.nodeErr(e, "%s", err.Error())
			}
			bindings := make(map[string]Type)
			fullArgs := make([]Type, len(fnT.TypeParams))
			for i, tp := range fnT.TypeParams {
				if i < len(args) {
					fullArgs[i] = args[i]
				} else if tp.Default != nil {
					fullArgs[i] = Substitute(tp.Default, bindings)
				} else {
					fullArgs[i] = TypeUnknown
				}
				bindings[tp.Name] = fullArgs[i]
			}
			instFn := Substitute(fnT, bindings).(*FuncType)
			instFn.TypeParams = nil
			instFn.TypeArgs = fullArgs
			return instFn, true, nil
		}
	}
	if iface, ok := targetT.(*InterfaceType); ok {
		origin := iface
		if origin.GenericOrigin != nil {
			origin = origin.GenericOrigin
		}
		if !requireTypeParams || len(origin.TypeParams) > 0 {
			if err := ValidateTypeConstraints(origin.TypeParams, args); err != nil {
				return nil, false, inf.nodeErr(e, "%s", err.Error())
			}
			return InstantiateInterface(origin, args), true, nil
		}
	}
	return nil, false, nil
}

// inferCallee resolves the callee of a CallExpr. A receiver field whose static
// type is non-callable does not shadow an outer function, generic function, or
// struct definition of the same name, including explicit type applications.
func (inf *Inferencer) inferCallee(callee ast.Expr) (Type, error) {
	switch e := callee.(type) {
	case *ast.Identifier:
		t, err := inf.inferIdentCallee(e)
		if err == nil && t != nil && inf.ExprTypes != nil {
			inf.ExprTypes[e] = t
		}
		return t, err
	case *ast.IndexExpr:
		if t, ok, err := inf.inferIndexCallee(e); err != nil {
			return nil, err
		} else if ok {
			if inf.ExprTypes != nil {
				inf.ExprTypes[e] = t
			}
			return t, nil
		}
	case *ast.TypeInstExpr:
		if t, ok, err := inf.inferTypeInstCallee(e); err != nil {
			return nil, err
		} else if ok {
			if inf.ExprTypes != nil {
				inf.ExprTypes[e] = t
			}
			return t, nil
		}
	}
	return inf.inferExpr(callee)
}

// lookupOuterCallable looks up a callee beyond field scopes, rejecting struct
// instance variables (which hold values rather than type constructors).
func lookupOuterCallable(sc *Scope, name string) (Type, bool) {
	outerT, outerSc, found := sc.parent.lookupBeyondFieldsWithScope(name)
	if !found {
		return nil, false
	}
	// A variable holding a struct instance (not a named struct type) is
	// not a constructor; do not type-check calls or instantiations on it as outerT.
	if _, isStructVal := outerT.(*StructType); isStructVal && !outerSc.typeNames[name] {
		return nil, false
	}
	return outerT, true
}

func (inf *Inferencer) inferIdentCallee(id *ast.Identifier) (Type, error) {
	t, sc, ok := inf.scope.lookupWithScope(id.Name)
	if !ok {
		return TypeUnknown, nil
	}
	if sc.isFieldBinding(id.Name) && !isCallableFieldType(t) {
		if outerT, found := lookupOuterCallable(sc, id.Name); found {
			if inf.SkipFieldScope != nil {
				inf.SkipFieldScope[id] = true
			}
			return outerT, nil
		}
	}
	return t, nil
}

func (inf *Inferencer) inferIndexCallee(e *ast.IndexExpr) (Type, bool, error) {
	targetId, ok := e.Target.(*ast.Identifier)
	if !ok || e.TypeArg == "" {
		return nil, false, nil
	}
	fieldT, sc, found := inf.scope.lookupWithScope(targetId.Name)
	if !found || !sc.isFieldBinding(targetId.Name) || isCallableFieldType(fieldT) {
		return nil, false, nil
	}
	outerT, outerFound := lookupOuterCallable(sc, targetId.Name)
	if !outerFound || !isGenericCalleeType(outerT) {
		// A struct-typed field holds an instance, not a generic type constructor.
		if _, isStructField := fieldT.(*StructType); isStructField {
			isValueIndex := false
			if idxId, isId := e.Index.(*ast.Identifier); isId {
				if _, idxSc, bound := inf.scope.lookupWithScope(idxId.Name); bound && !idxSc.typeNames[idxId.Name] {
					isValueIndex = true
				}
			}
			if !isValueIndex {
				if _, err := inf.parseTypeAnnot(e.TypeArg); err == nil {
					return TypeUnknown, true, nil
				}
			}
		}
		return nil, false, nil
	}
	argT, err := inf.parseTypeAnnot(e.TypeArg)
	if err != nil {
		return nil, false, nil
	}
	instT, handled, err := inf.instantiateExplicitTypeArgs(e, outerT, []Type{argT}, true)
	if err != nil || !handled {
		return nil, false, err
	}
	if inf.SkipFieldScope != nil {
		inf.SkipFieldScope[targetId] = true
	}
	if inf.TypeAppExprs != nil {
		inf.TypeAppExprs[e] = true
	}
	if inf.ExprTypes != nil {
		inf.ExprTypes[targetId] = outerT
	}
	return instT, true, nil
}

func (inf *Inferencer) inferTypeInstCallee(e *ast.TypeInstExpr) (Type, bool, error) {
	targetId, ok := e.Target.(*ast.Identifier)
	if !ok {
		return nil, false, nil
	}
	fieldT, sc, found := inf.scope.lookupWithScope(targetId.Name)
	if !found || !sc.isFieldBinding(targetId.Name) || isCallableFieldType(fieldT) {
		return nil, false, nil
	}
	outerT, outerFound := lookupOuterCallable(sc, targetId.Name)
	if !outerFound {
		if _, isStructField := fieldT.(*StructType); isStructField {
			return nil, false, inf.nodeErr(e, "cannot instantiate type arguments on %s", fieldT.String())
		}
		return nil, false, nil
	}
	args := make([]Type, len(e.TypeArgs))
	for i, aStr := range e.TypeArgs {
		t, err := inf.parseTypeAnnot(aStr)
		if err != nil {
			return nil, false, err
		}
		args[i] = t
	}
	instT, handled, err := inf.instantiateExplicitTypeArgs(e, outerT, args, false)
	if err != nil {
		return nil, false, err
	}
	if !handled {
		return nil, false, inf.nodeErr(e, "cannot instantiate type arguments on %s", outerT.String())
	}
	if inf.SkipFieldScope != nil {
		inf.SkipFieldScope[targetId] = true
	}
	if inf.ExprTypes != nil {
		inf.ExprTypes[targetId] = outerT
	}
	return instT, true, nil
}

// appendToTuple adds addedElems to base tuple type, taking variadic tail into account.
func appendToTuple(base *TupleType, addedElems []Type, addedIsVariadic bool) *TupleType {
	if !base.IsVariadic {
		merged := append(append([]Type(nil), base.Elems...), addedElems...)
		return &TupleType{Elems: merged, IsVariadic: addedIsVariadic}
	}
	// base is variadic: fixed prefix is base.Elems[:len(base.Elems)-1],
	// and anything appended merges into the variadic tail.
	prefixLen := len(base.Elems) - 1
	var tail Type = TypeUnknown
	if len(base.Elems) > 0 {
		tail = base.Elems[prefixLen]
	}
	var prefix []Type
	if prefixLen > 0 {
		prefix = append([]Type(nil), base.Elems[:prefixLen]...)
	}
	for _, el := range addedElems {
		if tail == TypeUnknown || el == TypeUnknown {
			tail = TypeUnknown
		} else {
			tail = NewUnionType(tail, el)
		}
	}
	return &TupleType{Elems: append(prefix, tail), IsVariadic: true}
}

// mergeTupleUnion returns the tuple type that every member of a union of
// tuple types is assignable to: a variadic tuple whose element type is the
// union of all member element types (Unknown if any is Unknown), or the empty
// tuple if all members are empty. It returns nil if any member is not a tuple.
func mergeTupleUnion(u *UnionType) *TupleType {
	var elems []Type
	for _, m := range u.Members {
		tup, ok := m.(*TupleType)
		if !ok {
			return nil
		}
		if tup.IsVariadic && len(tup.Elems) == 0 {
			elems = append(elems, TypeUnknown)
		}
		elems = append(elems, tup.Elems...)
	}
	if len(elems) == 0 {
		return &TupleType{Elems: []Type{}}
	}
	for _, el := range elems {
		if el == TypeUnknown {
			return &TupleType{Elems: []Type{TypeUnknown}, IsVariadic: true}
		}
	}
	return &TupleType{Elems: []Type{NewUnionType(elems...)}, IsVariadic: true}
}

func (inf *Inferencer) inferExprInternal(expr ast.Expr) (Type, error) {
	if expr == nil {
		return TypeUnknown, nil
	}
	switch e := expr.(type) {
	case *ast.IntLit:
		return TypeInt, nil
	case *ast.FloatLit:
		return TypeFloat, nil
	case *ast.StringLit:
		return TypeString, nil
	case *ast.BoolLit:
		return TypeBool, nil
	case *ast.NilLit:
		return TypeNil, nil
	case *ast.RegexLit:
		if err := ValidateRegex(e.Pattern, e.Flags); err != nil {
			return nil, inf.nodeErr(e, "%s", err.Error())
		}
		return TypeRegex, nil
	case *ast.ForceExpr:
		return inf.inferExpr(e.Expr)
	case *ast.Identifier:
		if t, ok := inf.scope.Lookup(e.Name); ok {
			return t, nil
		}
		return TypeUnknown, nil // forward reference or flexible variable
	case *ast.TupleLit:
		curTuple := &TupleType{Elems: []Type{}}
		for _, el := range e.Elements {
			if sp, ok := el.(*ast.SpreadExpr); ok {
				spT, err := inf.inferExpr(sp.Expr)
				if err != nil {
					return nil, err
				}
				effSpT := spT
				if tp, ok := spT.(*TypeParamType); ok && tp.Constraint != nil {
					effSpT = tp.Constraint
				}
				if effSpT == TypeUnknown {
					curTuple = appendToTuple(curTuple, []Type{TypeUnknown}, true)
					continue
				}
				if u, ok := effSpT.(*UnionType); ok {
					if merged := mergeTupleUnion(u); merged != nil {
						effSpT = merged
					}
				}
				spTuple, ok := effSpT.(*TupleType)
				if !ok {
					return nil, inf.nodeErr(sp.Expr, "cannot spread non-tuple value of type %s", spT)
				}
				curTuple = appendToTuple(curTuple, spTuple.Elems, spTuple.IsVariadic)
			} else {
				t, err := inf.inferExpr(el)
				if err != nil {
					return nil, err
				}
				curTuple = appendToTuple(curTuple, []Type{t}, false)
			}
		}
		if e.IsVariadic {
			curTuple.IsVariadic = true
			if len(curTuple.Elems) == 0 {
				curTuple.Elems = []Type{TypeUnknown}
			}
		}
		return curTuple, nil
	case *ast.DictLit:
		if len(e.Entries) == 0 {
			return &DictType{Key: TypeUnknown, Value: TypeUnknown}, nil
		}
		var keyTypes []Type
		var valTypes []Type
		for _, entry := range e.Entries {
			k, err := inf.inferExpr(entry.Key)
			if err != nil {
				return nil, err
			}
			v, err := inf.inferExpr(entry.Value)
			if err != nil {
				return nil, err
			}
			keyTypes = append(keyTypes, k)
			valTypes = append(valTypes, v)
		}
		return &DictType{Key: NewUnionType(keyTypes...), Value: NewUnionType(valTypes...)}, nil
	case *ast.UnaryExpr:
		t, err := inf.inferExpr(e.Expr)
		if err != nil {
			return nil, err
		}
		effT := t
		if tp, ok := t.(*TypeParamType); ok && tp.Constraint != nil {
			effT = tp.Constraint
		}
		if st, ok := effT.(*StructType); ok {
			if m, err := st.LookupMember(e.Op); err == nil {
				if fnT, ok := m.(*FuncType); ok {
					if len(fnT.Overloads) > 0 {
						for _, ov := range fnT.Overloads {
							if ov.MinArity == 0 && ov.MaxArity == 0 {
								return ov.Ret, nil
							}
						}
						return nil, inf.nodeErr(e, "operator %s requires 0 arguments", e.Op)
					}
					if fnT.MinArity > 0 {
						return nil, inf.nodeErr(e, "operator %s requires 0 arguments, got %d", e.Op, fnT.MinArity)
					}
					return fnT.Ret, nil
				}
			}
		}
		if it, ok := effT.(*InterfaceType); ok {
			resolvedIt := ResolveInterfaceForReceiver(it, t)
			if m, ok := resolvedIt.LookupMethod(e.Op); ok {
				if m.MinArity > 0 {
					return nil, inf.nodeErr(e, "operator %s requires 0 arguments, got %d", e.Op, m.MinArity)
				}
				return m.Ret, nil
			}
		}
		if tp, ok := t.(*TypeParamType); ok && tp.Constraint != nil {
			if bSig, ok := LookupBuiltinTypeMethod(tp.Constraint, e.Op); ok {
				return bSig.Ret, nil
			}
			switch e.Op {
			case "+", "-":
				if IsAssignableTo(tp.Constraint, NewUnionType(TypeInt, TypeFloat)) {
					return tp, nil
				}
			case "!":
				return TypeBool, nil
			case "~":
				if IsAssignableTo(tp.Constraint, TypeInt) {
					return tp, nil
				}
			}
		}
		switch e.Op {
		case "+", "-":
			if effT == TypeUnknown {
				return TypeUnknown, nil
			}
			if effT == TypeFloat {
				return TypeFloat, nil
			}
			return TypeInt, nil
		case "!":
			return TypeBool, nil
		case "~":
			if effT == TypeUnknown {
				return TypeUnknown, nil
			}
			if effT == TypeInt {
				return TypeInt, nil
			}
			return nil, inf.nodeErr(e, "cannot perform ~ operation on %s", t)
		default:
			return TypeUnknown, nil
		}
	case *ast.BinaryExpr:
		leftT, err := inf.inferExpr(e.Left)
		if err != nil {
			return nil, err
		}
		rightT, err := inf.inferExpr(e.Right)
		if err != nil {
			return nil, err
		}
		if e.Op == "!=" {
			// Desugars to !(left == right)
			if st, ok := leftT.(*StructType); ok {
				if m, err := st.LookupMember("=="); err == nil {
					if fnT, ok := m.(*FuncType); ok {
						fnT = fnT.forArgs(rightT)
						if pT, ok := getFirstParamType(fnT); ok && !IsAssignableTo(rightT, pT) {
							return nil, inf.nodeErr(e.Right, "type mismatch in operator '!=': expected %s, got %s", qual(operandType(fnT, pT, rightT), rightT), qual(rightT, operandType(fnT, pT, rightT)))
						}
						return fnT.Ret, nil
					}
				}
			}
			if it, ok := leftT.(*InterfaceType); ok {
				resolvedIt := ResolveInterfaceForReceiver(it, it)
				if m, ok := resolvedIt.LookupMethod("=="); ok {
					if pT, ok := getFirstParamType(m); ok && !IsAssignableTo(rightT, pT) {
						return nil, inf.nodeErr(e.Right, "type mismatch in operator '!=': expected %s, got %s", qual(pT, rightT), qual(rightT, pT))
					}
					return m.Ret, nil
				}
			}
			if tp, ok := leftT.(*TypeParamType); ok && tp.Constraint != nil {
				if it, ok := tp.Constraint.(*InterfaceType); ok {
					resolvedIt := ResolveInterfaceForReceiver(it, tp)
					if m, ok := resolvedIt.LookupMethod("=="); ok {
						if pT, ok := getFirstParamType(m); ok && !IsAssignableTo(rightT, pT) {
							return nil, inf.nodeErr(e.Right, "type mismatch in operator '!=': expected %s, got %s", qual(pT, rightT), qual(rightT, pT))
						}
						return m.Ret, nil
					}
				}
			}
			return TypeBool, nil
		}
		if st, ok := leftT.(*StructType); ok {
			if m, err := st.LookupMember(e.Op); err == nil {
				if fnT, ok := m.(*FuncType); ok {
					if len(fnT.Overloads) > 0 {
						for _, ov := range fnT.Overloads {
							if ov.MinArity <= 1 && (ov.MaxArity < 0 || ov.MaxArity >= 1) {
								ov = ov.forArgs(rightT)
								if pT, ok := getFirstParamType(ov); ok && !IsAssignableTo(rightT, pT) {
									return nil, inf.nodeErr(e.Right, "type mismatch in operator '%s': expected %s, got %s", e.Op, qual(operandType(ov, pT, rightT), rightT), qual(rightT, operandType(ov, pT, rightT)))
								}
								return ov.Ret, nil
							}
						}
						return nil, inf.nodeErr(e, "no matching overload for operator '%s' with 1 argument", e.Op)
					}
					if fnT.MinArity > 1 || (fnT.MaxArity >= 0 && fnT.MaxArity < 1) {
						return nil, inf.nodeErr(e, "operator %s requires 1 argument, but method has arity %d..%d", e.Op, fnT.MinArity, fnT.MaxArity)
					}
					fnT = fnT.forArgs(rightT)
					if pT, ok := getFirstParamType(fnT); ok && !IsAssignableTo(rightT, pT) {
						return nil, inf.nodeErr(e.Right, "type mismatch in operator '%s': expected %s, got %s", e.Op, qual(operandType(fnT, pT, rightT), rightT), qual(rightT, operandType(fnT, pT, rightT)))
					}
					return fnT.Ret, nil
				}
			}
			if e.Op == "<=" || e.Op == ">" || e.Op == ">=" {
				if m, err := st.LookupMember("<"); err == nil {
					if fnT, ok := m.(*FuncType); ok {
						// The operand on the right is the one whose < is called.
						switch rightT.(type) {
						case *StructType, *InterfaceType, *TypeParamType, *UnionType:
							fnT = fnT.forArgs(rightT)
						}
						if pT, ok := getFirstParamType(fnT); ok && !IsAssignableTo(rightT, pT) {
							return nil, inf.nodeErr(e.Right, "type mismatch in operator '%s': expected %s, got %s", e.Op, qual(operandType(fnT, pT, rightT), rightT), qual(rightT, operandType(fnT, pT, rightT)))
						}
						return fnT.Ret, nil
					}
				}
			}
		}
		if it, ok := leftT.(*InterfaceType); ok {
			resolvedIt := ResolveInterfaceForReceiver(it, it)
			if m, ok := resolvedIt.LookupMethod(e.Op); ok {
				if m.MinArity > 1 || (m.MaxArity >= 0 && m.MaxArity < 1) {
					return nil, inf.nodeErr(e, "operator %s requires 1 argument, but interface method has arity %d..%d", e.Op, m.MinArity, m.MaxArity)
				}
				if pT, ok := getFirstParamType(m); ok && !IsAssignableTo(rightT, pT) {
					return nil, inf.nodeErr(e.Right, "type mismatch in operator '%s': expected %s, got %s", e.Op, qual(pT, rightT), qual(rightT, pT))
				}
				return m.Ret, nil
			}
			if e.Op == "<=" || e.Op == ">" || e.Op == ">=" {
				if m, ok := resolvedIt.LookupMethod("<"); ok {
					if pT, ok := getFirstParamType(m); ok && !IsAssignableTo(rightT, pT) {
						return nil, inf.nodeErr(e.Right, "type mismatch in operator '%s': expected %s, got %s", e.Op, qual(pT, rightT), qual(rightT, pT))
					}
					return m.Ret, nil
				}
			}
		}
		if tp, ok := leftT.(*TypeParamType); ok && tp.Constraint != nil {
			if it, ok := tp.Constraint.(*InterfaceType); ok {
				resolvedIt := ResolveInterfaceForReceiver(it, tp)
				if m, ok := resolvedIt.LookupMethod(e.Op); ok {
					if pT, ok := getFirstParamType(m); ok && !IsAssignableTo(rightT, pT) {
						return nil, inf.nodeErr(e.Right, "type mismatch in operator '%s': expected %s, got %s", e.Op, qual(pT, rightT), qual(rightT, pT))
					}
					return m.Ret, nil
				}
				if e.Op == "<=" || e.Op == ">" || e.Op == ">=" {
					if m, ok := resolvedIt.LookupMethod("<"); ok {
						if pT, ok := getFirstParamType(m); ok && !IsAssignableTo(rightT, pT) {
							return nil, inf.nodeErr(e.Right, "type mismatch in operator '%s': expected %s, got %s", e.Op, qual(pT, rightT), qual(rightT, pT))
						}
						return m.Ret, nil
					}
				}
			}
			switch e.Op {
			case "==", "!=", "<", "<=", ">", ">=":
				return TypeBool, nil
			case "+", "-", "*", "/", "%":
				if IsAssignableTo(tp.Constraint, NewUnionType(TypeInt, TypeFloat)) {
					if rightT.Equals(tp) {
						return tp, nil
					}
				}
				if e.Op == "+" && (IsAssignableTo(tp.Constraint, TypeString) || IsAssignableTo(tp.Constraint, TypeBytes)) {
					if rightT.Equals(tp) {
						return tp, nil
					}
				}
			case "&", "|", "^", "<<", ">>":
				if IsAssignableTo(tp.Constraint, TypeInt) {
					if rightT.Equals(tp) {
						return tp, nil
					}
				}
			}
			// If constraint is a TupleType, let it fall through to effLeftT handling
			// so that operand types and concatenation are correctly validated and computed.
			if _, isTupleConstraint := tp.Constraint.(*TupleType); !isTupleConstraint {
				if bSig, ok := LookupBuiltinTypeMethod(tp.Constraint, e.Op); ok {
					if pT, ok := getFirstParamType(bSig); ok && !IsAssignableTo(rightT, pT) {
						return nil, inf.nodeErr(e.Right, "type mismatch in operator '%s': expected %s, got %s", e.Op, qual(pT, rightT), qual(rightT, pT))
					}
					if bSig.Ret == TypeBool {
						return TypeBool, nil
					}
					if rightT.Equals(tp) {
						return tp, nil
					}
					return bSig.Ret, nil
				}
			}
		}
		effLeftT := leftT
		if tp, ok := leftT.(*TypeParamType); ok && tp.Constraint != nil {
			effLeftT = tp.Constraint
		}
		effRightT := rightT
		if tp, ok := rightT.(*TypeParamType); ok && tp.Constraint != nil {
			effRightT = tp.Constraint
		}
		switch e.Op {
		case "+":
			if leftTuple, ok := effLeftT.(*TupleType); ok {
				if effRightT == TypeUnknown {
					return appendToTuple(leftTuple, []Type{TypeUnknown}, true), nil
				}
				rightTuple, ok := effRightT.(*TupleType)
				if !ok {
					return nil, inf.nodeErr(e.Right, "type mismatch in operator '+': expected tuple, got %s", qual(rightT, rightT))
				}
				return appendToTuple(leftTuple, rightTuple.Elems, rightTuple.IsVariadic), nil
			}
			if _, ok := effRightT.(*TupleType); ok {
				return nil, inf.nodeErr(e.Left, "type mismatch in operator '+': expected tuple, got %s", qual(leftT, leftT))
			}
			if leftT == TypeUnknown || rightT == TypeUnknown {
				return TypeUnknown, nil
			}
			if leftT == TypeBytes && rightT == TypeBytes {
				return TypeBytes, nil
			}
			if leftT == TypeBytes || rightT == TypeBytes {
				return nil, inf.nodeErr(e, "cannot add %s and %s", qual(leftT, rightT), qual(rightT, leftT))
			}
			if leftT == TypeString || rightT == TypeString {
				return TypeString, nil
			}
			if leftT == TypeFloat || rightT == TypeFloat {
				return TypeFloat, nil
			}
			return TypeInt, nil
		case "-", "*", "/", "%":
			if leftT == TypeUnknown || rightT == TypeUnknown {
				return TypeUnknown, nil
			}
			if leftT == TypeBytes || rightT == TypeBytes {
				return nil, inf.nodeErr(e, "cannot perform %s operation on %s and %s", e.Op, qual(leftT, rightT), qual(rightT, leftT))
			}
			if leftT == TypeFloat || rightT == TypeFloat {
				return TypeFloat, nil
			}
			return TypeInt, nil
		case "=~":
			if (effLeftT == TypeString && effRightT == TypeRegex) || (effLeftT == TypeRegex && effRightT == TypeString) {
				return NewUnionType(TypeMatch, TypeNil), nil
			}
			if effLeftT == TypeUnknown || effRightT == TypeUnknown {
				if effLeftT == TypeString || effLeftT == TypeRegex || effRightT == TypeString || effRightT == TypeRegex {
					return NewUnionType(TypeMatch, TypeNil), nil
				}
				return TypeUnknown, nil
			}
			return nil, inf.nodeErr(e, "operator =~ expects String and Regex, got %s and %s", qual(leftT, rightT), qual(rightT, leftT))
		case "==", "!=", "<", "<=", ">", ">=":
			return TypeBool, nil
		case "&&", "||":
			return TypeBool, nil
		case "<<":
			if leftTuple, ok := effLeftT.(*TupleType); ok {
				return appendToTuple(leftTuple, []Type{rightT}, false), nil
			}
			if leftT == TypeUnknown || rightT == TypeUnknown {
				if leftT != TypeUnknown && leftT != TypeInt {
					return nil, inf.nodeErr(e, "cannot perform << operation on %s and %s", qual(leftT, rightT), qual(rightT, leftT))
				}
				if rightT != TypeUnknown && rightT != TypeInt {
					return nil, inf.nodeErr(e, "cannot perform << operation on %s and %s", qual(leftT, rightT), qual(rightT, leftT))
				}
				return TypeUnknown, nil
			}
			if leftT == TypeInt && rightT == TypeInt {
				return TypeInt, nil
			}
			return nil, inf.nodeErr(e, "cannot perform << operation on %s and %s", qual(leftT, rightT), qual(rightT, leftT))
		case "&", "|", "^", ">>":
			if leftT == TypeUnknown || rightT == TypeUnknown {
				if leftT != TypeUnknown && leftT != TypeInt {
					return nil, inf.nodeErr(e, "cannot perform %s operation on %s and %s", e.Op, qual(leftT, rightT), qual(rightT, leftT))
				}
				if rightT != TypeUnknown && rightT != TypeInt {
					return nil, inf.nodeErr(e, "cannot perform %s operation on %s and %s", e.Op, qual(leftT, rightT), qual(rightT, leftT))
				}
				return TypeUnknown, nil
			}
			if leftT == TypeInt && rightT == TypeInt {
				return TypeInt, nil
			}
			return nil, inf.nodeErr(e, "cannot perform %s operation on %s and %s", e.Op, qual(leftT, rightT), qual(rightT, leftT))
		default:
			return TypeUnknown, nil
		}
	case *ast.TernaryExpr:
		_, err := inf.inferExpr(e.Cond)
		if err != nil {
			return nil, err
		}
		thenScope, elseScope := inf.setupIfScopes(e.Cond)
		prevScope := inf.scope
		inf.scope = thenScope
		thenT, err := inf.inferExpr(e.Then)
		inf.scope = prevScope
		if err != nil {
			return nil, err
		}
		inf.scope = elseScope
		elseT, err := inf.inferExpr(e.Else)
		inf.scope = prevScope
		if err != nil {
			return nil, err
		}
		if thenT.Equals(elseT) {
			return thenT, nil
		}
		return NewUnionType(thenT, elseT), nil
	case *ast.CallExpr:
		if mem, ok := e.Callee.(*ast.MemberAccessExpr); ok {
			targetT, err := inf.inferExpr(mem.Target)
			if err != nil {
				return nil, err
			}
			if retT, handled, err := inf.inferTupleMethodCall(e, targetT, mem.Member, e.Args); err != nil {
				return nil, err
			} else if handled {
				return retT, nil
			}
		}
		calleeT, err := inf.inferCallee(e.Callee)
		if err != nil {
			return nil, err
		}
		return inf.inferCallWithCalleeType(e, e.Callee, e.Args, e.Block, calleeT)
	case *ast.MemberAccessExpr:
		targetT, err := inf.inferExpr(e.Target)
		if err != nil {
			return nil, err
		}
		return inf.inferMemberOnType(e, targetT, e.Member)
	case *ast.NamedArgExpr:
		return inf.inferExpr(e.Value)
	case *ast.TypeInstExpr:
		targetT, err := inf.inferExpr(e.Target)
		if err != nil {
			return nil, err
		}
		args := make([]Type, len(e.TypeArgs))
		for i, aStr := range e.TypeArgs {
			t, err := inf.parseTypeAnnot(aStr)
			if err != nil {
				return nil, err
			}
			args[i] = t
		}
		if resT, handled, err := inf.instantiateExplicitTypeArgs(e, targetT, args, false); err != nil {
			return nil, err
		} else if handled {
			return resT, nil
		}
		return nil, inf.nodeErr(e, "cannot instantiate type arguments on %s", targetT.String())

	case *ast.IndexExpr:
		targetT, err := inf.inferExpr(e.Target)
		if err != nil {
			return nil, err
		}
		return inf.inferIndexOnType(e, targetT, e.Index, e.TypeArg)
	case *ast.ModuleAccessExpr:
		if mod, ok := inf.modules[e.Module]; ok {
			if len(e.Member) == 0 {
				return nil, inf.nodeErr(e, "empty member name in module access")
			}
			if e.Member[0] < 'A' || e.Member[0] > 'Z' {
				return nil, inf.nodeErr(e, "cannot access private member '%s' from module '%s'", e.Member, e.Module)
			}
			if t, ok := mod.Exports[e.Member]; ok {
				return t, nil
			}
			return nil, inf.nodeErr(e, "undefined member '%s' in module '%s'", e.Member, e.Module)
		}
		return nil, inf.nodeErr(e, "module '%s' not found or not imported", e.Module)
	case *ast.IsExpr:
		_, err := inf.inferExpr(e.Expr)
		if err != nil {
			return nil, err
		}
		_, _, err = inf.inferObservedPattern(e, -1, e.TypeAnnot)
		if err != nil {
			return nil, inf.nodeErr(e, "%s", err.Error())
		}
		return TypeBool, nil
	case *ast.MatchExpr:
		t, _, err := inf.inferMatchExpr(e)
		return t, err
	case *ast.ElseExpr:
		t, _, err := inf.inferElseExpr(e)
		return t, err
	case *ast.CoalesceExpr:
		return inf.inferCoalesceExpr(e)
	case *ast.OptionalChainExpr:
		return inf.inferOptionalChainExpr(e)

	case *ast.LambdaExpr:
		paramTypes := make([]Type, len(e.Params))
		callerParamTypes := make([]Type, len(e.Params))
		isVariadic := false
		minArity := 0
		var propagated []Type
		if inf.lambdaParamTypes != nil {
			propagated = inf.lambdaParamTypes[e]
		}
		for i, p := range e.Params {
			var elemType Type = TypeUnknown
			if p.TypeAnnot != "" {
				t, err := inf.parseTypeAnnot(p.TypeAnnot)
				if err != nil {
					return nil, err
				}
				elemType = t
			} else if t, ok := inf.blockParamTypes[&e.Params[i]]; ok {
				elemType = t
			} else if i < len(propagated) && propagated[i] != nil && propagated[i] != TypeUnknown {
				elemType = propagated[i]
			} else {
				inf.addWarning(p.Pos(), "Unknown type of parameter '%s' in lambda", p.Name)
			}
			if p.DefaultValue != nil {
				defT, err := inf.inferExpr(p.DefaultValue)
				if err != nil {
					return nil, err
				}
				if elemType != TypeUnknown && !IsAssignableTo(defT, elemType) {
					return nil, inf.nodeErr(p.DefaultValue, "type mismatch in default value for parameter '%s': expected %s, got %s", p.Name, qual(elemType, defT), qual(defT, elemType))
				}
			} else if !p.IsVariadic {
				minArity++
			}
			if p.IsVariadic {
				isVariadic = true
				callerParamTypes[i] = elemType
				emptyTuple := &TupleType{Elems: []Type{}}
				streamTuple := &TupleType{Elems: []Type{elemType}, IsVariadic: true}
				paramTypes[i] = NewUnionType(emptyTuple, streamTuple)
			} else {
				callerParamTypes[i] = elemType
				paramTypes[i] = elemType
			}
		}
		maxArity := len(e.Params)
		if isVariadic {
			maxArity = -1
		}

		childScope := NewScope(inf.scope)
		for i, p := range e.Params {
			_ = childScope.Declare(p.Name, paramTypes[i])
		}

		closureCtx := &breakTargetCtx{
			parent: inf.breakCtx,
			isLoop: false,
		}
		prevBreakCtx := inf.breakCtx
		inf.breakCtx = closureCtx

		prevScope := inf.scope
		inf.scope = childScope

		ftTypes, canFT, err := inf.inferBlock(e.Body)

		inf.scope = prevScope
		inf.breakCtx = prevBreakCtx

		if err != nil {
			return nil, err
		}

		var allRetTypes []Type
		allRetTypes = append(allRetTypes, closureCtx.breakTypes...)
		if canFT {
			allRetTypes = append(allRetTypes, ftTypes...)
		}

		var retT Type = TypeUnknown
		if len(allRetTypes) > 0 {
			retT = NewUnionType(allRetTypes...)
		} else if canFT {
			retT = &TupleType{Elems: []Type{}}
		}

		return &FuncType{
			Arg: &TupleType{
				Elems:      callerParamTypes,
				IsVariadic: isVariadic,
			},
			MinArity: minArity,
			MaxArity: maxArity,
			Ret:      retT,
		}, nil
	case *ast.BlockLiteral:
		return inf.inferExpr(&ast.LambdaExpr{
			Params: e.Params,
			Body:   e.Body,
		})

	default:
		return TypeUnknown, nil
	}
}

func ParseTypeAnnot(annot string) (Type, error) {
	return (*Inferencer)(nil).parseTypeAnnot(annot)
}

// ParseTypeAnnotWithParams parses a type annotation string with known type parameters and optional selfType.
func ParseTypeAnnotWithParams(annot string, typeParams []ast.TypeParam, selfType ...Type) (Type, error) {
	inf := &Inferencer{scope: NewScope(nil)}
	for _, tp := range typeParams {
		_ = inf.scope.DeclareType(tp.Name, &TypeParamType{Name: tp.Name})
	}
	if len(selfType) > 0 && selfType[0] != nil {
		inf.selfType = selfType[0]
	}
	return inf.parseTypeAnnot(annot)
}

// ParseTypeAnnotWithEnv parses a type annotation string using baseInf (or new Inferencer) with additional known types.
func ParseTypeAnnotWithEnv(annot string, baseInf *Inferencer, extraTypes map[string]Type, selfType ...Type) (Type, error) {
	var parentScope *Scope
	var modules map[string]*ModuleType
	if baseInf != nil {
		parentScope = baseInf.scope
		modules = baseInf.modules
	}
	inf := &Inferencer{
		scope:   NewScope(parentScope),
		modules: modules,
	}
	for name, typ := range extraTypes {
		_ = inf.scope.DeclareType(name, typ)
	}
	if len(selfType) > 0 && selfType[0] != nil {
		inf.selfType = selfType[0]
	}
	return inf.parseTypeAnnot(annot)
}

func (inf *Inferencer) ParseTypeAnnot(annot string) (Type, error) {
	return inf.parseTypeAnnot(annot)
}

func parseTypeAnnot(annot string) (Type, error) {
	return (*Inferencer)(nil).parseTypeAnnot(annot)
}

func (inf *Inferencer) parseTypeAnnot(annot string) (Type, error) {
	annot = strings.TrimSpace(annot)
	if annot == "" {
		return TypeUnknown, nil
	}

	// 1. Check top-level Union: A | B
	// Careful not to split inside parentheses, brackets, or braces
	var parts []string
	parenDepth := 0
	bracketDepth := 0
	braceDepth := 0
	start := 0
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
			parenDepth++
		} else if r == ')' {
			parenDepth--
		} else if r == '[' {
			bracketDepth++
		} else if r == ']' {
			bracketDepth--
		} else if r == '{' {
			braceDepth++
		} else if r == '}' {
			braceDepth--
		} else if r == '|' && parenDepth == 0 && bracketDepth == 0 && braceDepth == 0 {
			parts = append(parts, string(runes[start:i]))
			start = i + 1
		}
	}
	if len(parts) > 0 {
		parts = append(parts, string(runes[start:]))
		var memberTypes []Type
		for _, p := range parts {
			pt := strings.TrimSpace(p)
			if pt == "" {
				return nil, fmt.Errorf("invalid union type: empty member in '%s'", annot)
			}
			mt, err := inf.parseTypeAnnot(pt)
			if err != nil {
				return nil, err
			}
			memberTypes = append(memberTypes, mt)
		}
		return NewUnionType(memberTypes...), nil
	}

	// 2. Check top-level Function Type: Arg -> Ret
	// Arrow '->' is right-associative: A -> B -> C is A -> (B -> C)
	arrowIdx := -1
	parenDepth = 0
	bracketDepth = 0
	braceDepth = 0
	for i := 0; i < len(runes)-1; i++ {
		r := runes[i]
		if r == '/' {
			nextIdx := ast.SkipRegexInTypeAnnot(runes, i)
			if nextIdx > i {
				i = nextIdx - 1
				continue
			}
		}
		if r == '(' {
			parenDepth++
		} else if r == ')' {
			parenDepth--
		} else if r == '[' {
			bracketDepth++
		} else if r == ']' {
			bracketDepth--
		} else if r == '{' {
			braceDepth++
		} else if r == '}' {
			braceDepth--
		} else if parenDepth == 0 && bracketDepth == 0 && braceDepth == 0 && r == '-' && runes[i+1] == '>' {
			arrowIdx = i
			break
		}
	}

	if arrowIdx != -1 {
		argStr := strings.TrimSpace(string(runes[:arrowIdx]))
		retStr := strings.TrimSpace(string(runes[arrowIdx+2:]))

		var argType Type
		if ast.HasEnclosingDelims(argStr, '(', ')') {
			inner := strings.TrimSpace(argStr[1 : len(argStr)-1])
			if inner == "" {
				argType = &TupleType{Elems: []Type{}}
			} else {
				elems, isVar, err := inf.parseTupleElements(inner)
				if err != nil {
					return nil, err
				}
				argType = &TupleType{Elems: elems, IsVariadic: isVar}
			}
		} else if argStr == "" {
			argType = &TupleType{Elems: []Type{}}
		} else {
			elemType, err := inf.parseTypeAnnot(argStr)
			if err != nil {
				return nil, err
			}
			argType = &TupleType{Elems: []Type{elemType}}
		}

		retType, err := inf.parseTypeAnnot(retStr)
		if err != nil {
			return nil, err
		}
		return &FuncType{
			Arg: argType,
			Ret: retType,
		}, nil
	}

	switch annot {
	case "Int":
		return TypeInt, nil
	case "Regex":
		return TypeRegex, nil
	case "Match":
		return TypeMatch, nil
	case "Float":
		return TypeFloat, nil
	case "String":
		return TypeString, nil
	case "Bytes":
		return TypeBytes, nil
	case "Bool":
		return TypeBool, nil
	case "Nil", "nil":
		return TypeNil, nil
	case "Tuple":
		return &TupleType{Elems: []Type{TypeUnknown}, IsVariadic: true}, nil
	case "Dict":
		return &DictType{Key: TypeUnknown, Value: TypeUnknown}, nil
	case "Self":
		if inf != nil && inf.selfType != nil {
			return inf.selfType, nil
		}
		return nil, fmt.Errorf("'Self' type is only valid inside struct or interface definitions")
	case "Error":
		return BuiltinErrorIface, nil
	case "Show":
		return BuiltinShowIface, nil
	case "Equatable":
		return BuiltinEquatableIface, nil
	case "Comparable":
		return BuiltinComparableIface, nil
	case "Numeric":
		return BuiltinNumericIface, nil
	case "Indexable":
		return BuiltinIndexableIface, nil
	}

	// Tuple annotation or grouping: (...) or (Int, ...) or (Int, String) or ((Int) -> String)
	if ast.HasEnclosingDelims(annot, '(', ')') {
		inner := strings.TrimSpace(annot[1 : len(annot)-1])
		if inner == "" {
			return &TupleType{Elems: []Type{}}, nil
		}
		if inner == "..." {
			return &TupleType{Elems: []Type{TypeUnknown}, IsVariadic: true}, nil
		}
		if !ast.HasTopLevelComma(inner) {
			// Single item in parens: grouping like ((Int) -> String) or (Int)
			return inf.parseTypeAnnot(inner)
		}

		elems, isVariadic, err := inf.parseTupleElements(inner)
		if err != nil {
			return nil, err
		}
		return &TupleType{
			Elems:      elems,
			IsVariadic: isVariadic,
		}, nil
	}

	// Dict annotation: {...} or {Key: Value}
	if ast.HasEnclosingDelims(annot, '{', '}') {
		inner := strings.TrimSpace(annot[1 : len(annot)-1])
		if inner == "..." {
			return &DictType{Key: TypeUnknown, Value: TypeUnknown}, nil
		}
		colonIdx := -1
		pDepth := 0
		bDepth := 0
		brDepth := 0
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
				if i+1 < len(innerRunes) && innerRunes[i+1] == ':' {
					i++ // skip '::' scope resolution operator
					continue
				}
				colonIdx = i
				break
			}
		}

		if colonIdx != -1 {
			keyStr := strings.TrimSpace(string(innerRunes[:colonIdx]))
			valStr := strings.TrimSpace(string(innerRunes[colonIdx+1:]))
			if keyStr != "" && valStr != "" {
				keyType, err := inf.parseTypeAnnot(keyStr)
				if err != nil {
					return nil, err
				}
				valType, err := inf.parseTypeAnnot(valStr)
				if err != nil {
					return nil, err
				}
				return &DictType{Key: keyType, Value: valType}, nil
			}
		}
		return nil, fmt.Errorf("unknown type '%s'", annot)
	}

	// Parameterized type annotation: Name[T1, T2] or mod::Name[T1, T2]
	if strings.HasSuffix(annot, "]") {
		depth := 0
		pDepth := 0
		brDepth := 0
		bracketIdx := -1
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
		if bracketIdx > 0 && depth == 0 && pDepth == 0 && brDepth == 0 {
			baseStr := strings.TrimSpace(string(runes[:bracketIdx]))
			baseCheck := strings.ReplaceAll(baseStr, "::", "")
			if !strings.ContainsAny(baseCheck, "->()[]{}:|, \t\n") {
				argsStr := strings.TrimSpace(string(runes[bracketIdx+1 : len(runes)-1]))
				baseType, err := inf.parseTypeAnnot(baseStr)
				if err != nil {
					return nil, err
				}
				argTypes, _, err := inf.parseTupleElements(argsStr)
				if err != nil {
					return nil, err
				}
				if st, ok := baseType.(*StructType); ok {
					origin := st
					if origin.GenericOrigin != nil {
						origin = origin.GenericOrigin
					}
					if err := ValidateTypeConstraints(origin.TypeParams, argTypes); err != nil {
						return nil, err
					}
					return InstantiateStruct(origin, argTypes), nil
				}
				if iface, ok := baseType.(*InterfaceType); ok {
					origin := iface
					if origin.GenericOrigin != nil {
						origin = origin.GenericOrigin
					}
					if err := ValidateTypeConstraints(origin.TypeParams, argTypes); err != nil {
						return nil, err
					}
					return InstantiateInterface(origin, argTypes), nil
				}
				return nil, fmt.Errorf("type '%s' does not take type arguments", baseStr)
			}
		}
	}

	maybeInstantiateDefaultType := func(t Type) Type {
		if st, isSt := t.(*StructType); isSt && len(st.TypeParams) > 0 && len(st.TypeArgs) == 0 && (inf == nil || inf.selfType == nil || st != inf.selfType) {
			allHaveDefault := true
			defaultArgs := make([]Type, len(st.TypeParams))
			bindings := make(map[string]Type)
			for i, tp := range st.TypeParams {
				if tp.Default != nil {
					defT := Substitute(tp.Default, bindings)
					if !ContainsSelfOrParam(defT) {
						defaultArgs[i] = defT
						bindings[tp.Name] = defaultArgs[i]
					} else {
						allHaveDefault = false
						break
					}
				} else {
					allHaveDefault = false
					break
				}
			}
			if allHaveDefault {
				if err := ValidateTypeConstraints(st.TypeParams, defaultArgs); err == nil {
					return InstantiateStruct(st, defaultArgs)
				}
			}
		}
		if it, isIt := t.(*InterfaceType); isIt && len(it.TypeParams) > 0 && len(it.TypeArgs) == 0 {
			allHaveDefault := true
			defaultArgs := make([]Type, len(it.TypeParams))
			bindings := make(map[string]Type)
			for i, tp := range it.TypeParams {
				if tp.Default != nil {
					defT := Substitute(tp.Default, bindings)
					if !ContainsSelfOrParam(defT) {
						defaultArgs[i] = defT
						bindings[tp.Name] = defaultArgs[i]
					} else {
						allHaveDefault = false
						break
					}
				} else {
					allHaveDefault = false
					break
				}
			}
			if allHaveDefault {
				if err := ValidateTypeConstraints(it.TypeParams, defaultArgs); err == nil {
					return InstantiateInterface(it, defaultArgs)
				}
			}
		}
		return t
	}

	if strings.Contains(annot, "::") {
		parts := strings.SplitN(annot, "::", 2)
		if len(parts) == 2 {
			modName := parts[0]
			typeName := parts[1]
			var mod *ModuleType
			if inf != nil && inf.modules != nil {
				mod = inf.modules[modName]
			}
			if mod == nil {
				mod = defaultBuiltinModules[modName]
			}
			if mod != nil {
				if mod.Types != nil {
					if t, ok := mod.Types[typeName]; ok {
						return maybeInstantiateDefaultType(t), nil
					}
				}
				if t, ok := mod.Exports[typeName]; ok {
					return maybeInstantiateDefaultType(t), nil
				}
			}
		}
	}
	if inf != nil && inf.scope != nil {
		if t, ok := inf.scope.LookupType(annot); ok {
			return maybeInstantiateDefaultType(t), nil
		}
	}

	return nil, fmt.Errorf("unknown type '%s'", annot)
}

func (inf *Inferencer) parsePatternTypeAnnot(annot string) (Type, Type, error) {
	narrow, covered, err := inf.parsePatternTypeAnnotInternal(annot)
	if err == nil && inf != nil && inf.patternSink != nil {
		key := strings.TrimSpace(annot)
		inf.patternSink[key] = narrow
	}
	return narrow, covered, err
}

func (inf *Inferencer) parsePatternTypeAnnotInternal(annot string) (Type, Type, error) {
	annot = strings.TrimSpace(annot)
	if annot == "" {
		return nil, nil, fmt.Errorf("empty type annotation or pattern")
	}
	if annot == "_" {
		return TypeUnknown, TypeUnknown, nil
	}
	if annot == "true" || annot == "false" {
		return TypeBool, nil, nil
	}

	// 1. Check top-level Union FIRST: A | B
	var parts []string
	parenDepth := 0
	bracketDepth := 0
	braceDepth := 0
	start := 0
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
			parenDepth++
		} else if r == ')' {
			parenDepth--
		} else if r == '[' {
			bracketDepth++
		} else if r == ']' {
			bracketDepth--
		} else if r == '{' {
			braceDepth++
		} else if r == '}' {
			braceDepth--
		} else if r == '|' && parenDepth == 0 && bracketDepth == 0 && braceDepth == 0 {
			parts = append(parts, string(runes[start:i]))
			start = i + 1
		}
	}
	if len(parts) > 0 {
		parts = append(parts, string(runes[start:]))
		var narrowMembers []Type
		var coveredMembers []Type
		hasTrueMember := false
		hasFalseMember := false
		for _, p := range parts {
			pt := strings.TrimSpace(p)
			if pt == "" {
				return nil, nil, fmt.Errorf("invalid union type: empty member in '%s'", annot)
			}
			unwrapped := pt
			for ast.HasEnclosingDelims(unwrapped, '(', ')') {
				in := strings.TrimSpace(unwrapped[1 : len(unwrapped)-1])
				if ast.HasTopLevelComma(in) {
					break
				}
				unwrapped = in
			}
			if unwrapped == "true" {
				hasTrueMember = true
			} else if unwrapped == "false" {
				hasFalseMember = true
			}
			nMember, cMember, err := inf.parsePatternTypeAnnot(pt)
			if err != nil {
				return nil, nil, err
			}
			narrowMembers = append(narrowMembers, nMember)
			if cMember != nil {
				coveredMembers = append(coveredMembers, cMember)
			}
		}
		if hasTrueMember && hasFalseMember {
			coveredMembers = append(coveredMembers, TypeBool)
		}
		var finalCovered Type
		if len(coveredMembers) > 0 {
			finalCovered = NewUnionType(coveredMembers...)
		}
		return NewUnionType(narrowMembers...), finalCovered, nil
	}

	// 2. Tuple pattern or grouping: (...)
	if ast.HasEnclosingDelims(annot, '(', ')') {
		inner := strings.TrimSpace(annot[1 : len(annot)-1])
		if inner == "" {
			emptyTup := &TupleType{Elems: []Type{}}
			return emptyTup, emptyTup, nil
		}
		if inner == "..." {
			varTup := &TupleType{Elems: []Type{TypeUnknown}, IsVariadic: true}
			return varTup, varTup, nil
		}

		if !ast.HasTopLevelComma(inner) {
			// Single grouped pattern e.g. (/^\d+$/) or (Int)
			return inf.parsePatternTypeAnnot(inner)
		}

		// Tuple pattern with top-level comma
		var rawParts []string
		pD := 0
		bD := 0
		brD := 0
		innerRunes := []rune(inner)
		elemStart := 0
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
			} else if r == ',' && pD == 0 && bD == 0 && brD == 0 {
				rawParts = append(rawParts, string(innerRunes[elemStart:i]))
				elemStart = i + 1
			}
		}
		rawParts = append(rawParts, string(innerRunes[elemStart:]))

		var narrowElems []Type
		var coveredElems []Type
		allCovered := true
		isVariadic := false

		for idx, p := range rawParts {
			trimmed := strings.TrimSpace(p)
			if trimmed == "..." {
				isVariadic = true
				continue
			}
			if trimmed == "" {
				if idx == len(rawParts)-1 && len(rawParts) >= 2 {
					continue
				}
				return nil, nil, fmt.Errorf("empty element in tuple pattern '%s'", annot)
			}
			if isVariadic {
				return nil, nil, fmt.Errorf("elements cannot follow '...' in tuple pattern '%s'", annot)
			}
			nEl, cEl, err := inf.parsePatternTypeAnnot(trimmed)
			if err != nil {
				return nil, nil, err
			}
			narrowElems = append(narrowElems, nEl)
			if cEl == nil {
				allCovered = false
			} else {
				coveredElems = append(coveredElems, cEl)
			}
		}

		if isVariadic && len(narrowElems) == 0 {
			narrowElems = []Type{TypeUnknown}
		}
		if isVariadic && len(coveredElems) == 0 {
			coveredElems = []Type{TypeUnknown}
		}
		narrowT := &TupleType{Elems: narrowElems, IsVariadic: isVariadic}
		var coveredT Type
		if allCovered && len(coveredElems) == len(narrowElems) {
			coveredT = &TupleType{Elems: coveredElems, IsVariadic: isVariadic}
		}
		return narrowT, coveredT, nil
	}

	// 3. Dict pattern: {...}
	if ast.HasEnclosingDelims(annot, '{', '}') {
		inner := strings.TrimSpace(annot[1 : len(annot)-1])
		if inner == "..." {
			varDict := &DictType{Key: TypeUnknown, Value: TypeUnknown}
			return varDict, varDict, nil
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
				colonIdx = i
				break
			}
		}

		if colonIdx != -1 {
			keyStr := strings.TrimSpace(string(innerRunes[:colonIdx]))
			valStr := strings.TrimSpace(string(innerRunes[colonIdx+1:]))
			if keyStr != "" && valStr != "" {
				nKey, cKey, err := inf.parsePatternTypeAnnot(keyStr)
				if err != nil {
					return nil, nil, err
				}
				nVal, cVal, err := inf.parsePatternTypeAnnot(valStr)
				if err != nil {
					return nil, nil, err
				}
				narrowT := &DictType{Key: nKey, Value: nVal}
				var coveredT Type
				if cKey != nil && cVal != nil {
					coveredT = &DictType{Key: cKey, Value: cVal}
				}
				return narrowT, coveredT, nil
			}
		}
		return nil, nil, fmt.Errorf("invalid dictionary pattern '%s'", annot)
	}

	// 4. Single regex literal: /pattern/flags
	if strings.HasPrefix(annot, "/") {
		annotRunes := []rune(annot)
		if ast.SkipRegexInTypeAnnot(annotRunes, 0) == len(annotRunes) {
			lastSlash := strings.LastIndex(annot, "/")
			if lastSlash <= 0 {
				return nil, nil, fmt.Errorf("invalid regex literal in pattern: %s", annot)
			}
			rawPat := annot[1:lastSlash]
			flags := annot[lastSlash+1:]
			pat := ast.UnescapeRegexPattern(rawPat)
			if err := ValidateRegex(pat, flags); err != nil {
				return nil, nil, err
			}
			return TypeString, nil, nil
		}
	}

	// 5. Ordinary type annotation
	t, err := inf.parseTypeAnnot(annot)
	if err != nil {
		return nil, nil, err
	}
	return t, t, nil
}

// ParsePatternTypeAnnot parses a pattern type annotation on an Inferencer instance.
func (inf *Inferencer) ParsePatternTypeAnnot(annot string) (Type, Type, error) {
	return inf.parsePatternTypeAnnot(annot)
}

// ParsePatternTypeAnnot parses a pattern type annotation using a fresh Inferencer.
func ParsePatternTypeAnnot(annot string) (Type, Type, error) {
	inf := NewInferencer()
	return inf.parsePatternTypeAnnot(annot)
}

func (inf *Inferencer) parseTupleElements(inner string) ([]Type, bool, error) {
	var parts []string
	parenDepth := 0
	bracketDepth := 0
	braceDepth := 0
	start := 0
	runes := []rune(inner)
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
			parenDepth++
		} else if r == ')' {
			parenDepth--
		} else if r == '[' {
			bracketDepth++
		} else if r == ']' {
			bracketDepth--
		} else if r == '{' {
			braceDepth++
		} else if r == '}' {
			braceDepth--
		} else if r == ',' && parenDepth == 0 && bracketDepth == 0 && braceDepth == 0 {
			parts = append(parts, string(runes[start:i]))
			start = i + 1
		}
	}
	parts = append(parts, string(runes[start:]))

	var elems []Type
	isVariadic := false
	for idx, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed == "..." {
			isVariadic = true
			continue
		}
		if trimmed == "" {
			if idx == len(parts)-1 && len(parts) >= 2 {
				continue
			}
			return nil, false, fmt.Errorf("empty element in tuple type")
		}
		if isVariadic {
			return nil, false, fmt.Errorf("elements cannot follow '...' in tuple type")
		}
		elem, err := inf.parseTypeAnnot(trimmed)
		if err != nil {
			return nil, false, err
		}
		elems = append(elems, elem)
	}
	if isVariadic && len(elems) == 0 {
		elems = []Type{TypeUnknown}
	}
	return elems, isVariadic, nil
}

func unifyTypeParams(paramType, argType Type, bindings map[string]Type) {
	if paramType == nil || argType == nil || argType == TypeUnknown {
		return
	}
	switch pt := paramType.(type) {
	case *TypeParamType:
		if existing, ok := bindings[pt.Name]; ok {
			if !existing.Equals(argType) {
				bindings[pt.Name] = NewUnionType(existing, argType)
			}
		} else {
			bindings[pt.Name] = argType
		}
	case *TupleType:
		if at, ok := argType.(*TupleType); ok {
			for i := 0; i < len(pt.Elems) && i < len(at.Elems); i++ {
				unifyTypeParams(pt.Elems[i], at.Elems[i], bindings)
			}
			if pt.IsVariadic && len(pt.Elems) > 0 {
				varElem := pt.Elems[len(pt.Elems)-1]
				for i := len(pt.Elems) - 1; i < len(at.Elems); i++ {
					unifyTypeParams(varElem, at.Elems[i], bindings)
				}
			}
		}
	case *DictType:
		if at, ok := argType.(*DictType); ok {
			unifyTypeParams(pt.Key, at.Key, bindings)
			unifyTypeParams(pt.Value, at.Value, bindings)
		}
	case *FuncType:
		if at, ok := argType.(*FuncType); ok {
			if len(at.TypeParams) > 0 && at.needsInstance(Substitute(pt, bindings).(*FuncType)) {
				unifyInstance(pt, at, bindings)
				break
			}
			unifyTypeParams(pt.effectiveArgType(), at.effectiveArgType(), bindings)
			unifyTypeParams(pt.Ret, at.Ret, bindings)
		}
	case *UnionType:
		unifyUnionTypeParams(pt, argType, bindings)
	case *StructType:
		if at, ok := argType.(*StructType); ok && sameStructDecl(pt, at) {
			for i := 0; i < len(pt.TypeArgs) && i < len(at.TypeArgs); i++ {
				unifyTypeParams(pt.TypeArgs[i], at.TypeArgs[i], bindings)
			}
		}
	case *InterfaceType:
		if at, ok := argType.(*InterfaceType); ok && pt.Name == at.Name {
			for i := 0; i < len(pt.TypeArgs) && i < len(at.TypeArgs); i++ {
				unifyTypeParams(pt.TypeArgs[i], at.TypeArgs[i], bindings)
			}
		}
	}
}

// unifyInstance is unifyTypeParams for a generic function at that needs an
// instance for what pt is bound to. Meanwhile the unbound parameters of pt have
// names of their own: at can bring in a parameter of the scope that is written
// like one of them, which would otherwise look like it coming back unbound.
func unifyInstance(pt, at *FuncType, bindings map[string]Type) {
	// maps.Clone would move the bindings of every call to the heap.
	open, back := make(map[string]Type), make(map[string]Type)
	maps.Copy(open, bindings)
	var mark func(Type) bool
	mark = func(t Type) bool {
		if p, ok := t.(*TypeParamType); ok && bindings[p.Name] == nil {
			open[p.Name] = &TypeParamType{Name: p.Name + "@?", Constraint: p.Constraint}
			back[p.Name+"@?"] = p
		}
		return anyTypePart(t, mark)
	}
	mark(pt)
	inst, _ := at.instantiateFor(Substitute(pt, open).(*FuncType), nil)
	found := make(map[string]Type, len(bindings))
	maps.Copy(found, bindings)
	unifyTypeParams(pt.effectiveArgType(), inst.effectiveArgType(), found)
	unifyTypeParams(pt.Ret, inst.Ret, found)
	for name, bound := range found {
		// An unbound parameter of pt can come back as itself.
		if p, ok := bound.(*TypeParamType); !ok || p.Name != name+"@?" {
			bindings[name] = Substitute(bound, back)
		}
	}
}

// unifyUnionTypeParams unifies a union parameter type such as `T | Error` or
// `T | Nil` with an argument type. The argument type is treated as a set of
// members: members assignable to a parameter member that contains no type
// parameter (Error, Nil, ...) are taken by that member and do not bind any
// type parameter. Only the remaining members are unified with the parameter
// members that contain type parameters. If nothing remains, the argument
// does not bind anything.
//
// When more than one parameter member contains type parameters (e.g. `T | U`),
// which remaining member belongs to which type parameter is ambiguous. In that
// case the remaining members are matched positionally if they form a union,
// and otherwise the single remaining type is unified with every such member,
// as before.
func unifyUnionTypeParams(pt *UnionType, argType Type, bindings map[string]Type) {
	var paramMembers, fixedMembers []Type
	for _, m := range pt.Members {
		if ContainsSelfOrParam(m) {
			paramMembers = append(paramMembers, m)
		} else {
			fixedMembers = append(fixedMembers, m)
		}
	}
	if len(paramMembers) == 0 {
		return
	}
	argMembers := []Type{argType}
	if au, ok := argType.(*UnionType); ok {
		argMembers = au.Members
	}
	var rest []Type
	for _, am := range argMembers {
		covered := false
		for _, fm := range fixedMembers {
			if IsAssignableTo(am, fm) {
				covered = true
				break
			}
		}
		if !covered {
			rest = append(rest, am)
		}
	}
	if len(rest) == 0 {
		return
	}
	restT := NewUnionType(rest...)
	if len(paramMembers) == 1 {
		unifyTypeParams(paramMembers[0], restT, bindings)
		return
	}
	if ru, ok := restT.(*UnionType); ok {
		for i := 0; i < len(paramMembers) && i < len(ru.Members); i++ {
			unifyTypeParams(paramMembers[i], ru.Members[i], bindings)
		}
		return
	}
	for _, m := range paramMembers {
		unifyTypeParams(m, restT, bindings)
	}
}

func isEmptyCollection(expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	switch e := expr.(type) {
	case *ast.DictLit:
		return len(e.Entries) == 0
	case *ast.TupleLit:
		return len(e.Elements) == 0
	default:
		return false
	}
}

func containsUnknown(t Type) bool {
	if t == nil || t == TypeUnknown {
		return true
	}
	switch v := t.(type) {
	case *TupleType:
		for _, el := range v.Elems {
			if containsUnknown(el) {
				return true
			}
		}
	case *DictType:
		return containsUnknown(v.Key) || containsUnknown(v.Value)
	case *UnionType:
		for _, m := range v.Members {
			if containsUnknown(m) {
				return true
			}
		}
	case *FuncType:
		return containsUnknown(v.Arg) || containsUnknown(v.Ret)
	}
	return false
}

func (inf *Inferencer) inferMatchExpr(e *ast.MatchExpr) (Type, bool, error) {
	emptyTuple := &TupleType{Elems: []Type{}}
	targetT, err := inf.inferExpr(e.Target)
	if err != nil {
		return nil, false, err
	}
	var caseTypes []Type
	allCasesTerminated := (len(e.Cases) > 0)
	hasWildcard := false
	hasTrue := false
	hasFalse := false
	var coveredTypes []Type

	for caseIndex, c := range e.Cases {
		caseScope := NewScope(inf.scope)
		if c.RegexPattern != nil {
			if err := ValidateRegex(c.RegexPattern.Pattern, c.RegexPattern.Flags); err != nil {
				return nil, false, inf.nodeErr(c.RegexPattern, "%s", err.Error())
			}
			narrowedTargetT := narrowTypeByPattern(targetT, TypeString)
			if id, isId := e.Target.(*ast.Identifier); isId {
				caseScope.declareNarrowed(inf.scope, id.Name, narrowedTargetT)
			}
			if c.AsName != "" && c.AsName != "_" {
				_ = caseScope.Declare(c.AsName, TypeMatch)
			}
		} else if c.TuplePattern != nil {
			elemUnknowns := make([]Type, len(c.TuplePattern.Elements))
			for i := range elemUnknowns {
				elemUnknowns[i] = TypeUnknown
			}
			var tupleCovered Type
			if c.TuplePattern.RestName != "" {
				tupleCovered = &TupleType{Elems: append(elemUnknowns, TypeUnknown), IsVariadic: true}
			} else {
				tupleCovered = &TupleType{Elems: elemUnknowns, IsVariadic: false}
			}
			coveredTypes = append(coveredTypes, tupleCovered)

			narrowedTupleT := narrowTypeByPattern(targetT, tupleCovered)
			if id, isId := e.Target.(*ast.Identifier); isId {
				caseScope.declareNarrowed(inf.scope, id.Name, narrowedTupleT)
			}

			elemTypes, restType, _ := extractTupleBindingTypes(narrowedTupleT, len(c.TuplePattern.Elements), c.TuplePattern.RestName != "")
			for i, name := range c.TuplePattern.Elements {
				if name != "_" {
					_ = caseScope.Declare(name, elemTypes[i])
				}
			}
			if c.TuplePattern.RestName != "" && c.TuplePattern.RestName != "_" {
				_ = caseScope.Declare(c.TuplePattern.RestName, restType)
			}

			if c.AsName != "" && c.AsName != "_" {
				_ = caseScope.Declare(c.AsName, narrowedTupleT)
			}
		} else {
			pat := strings.TrimSpace(c.Pattern)
			for ast.HasEnclosingDelims(pat, '(', ')') {
				inner := strings.TrimSpace(pat[1 : len(pat)-1])
				if ast.HasTopLevelComma(inner) {
					break
				}
				pat = inner
			}
			parts := splitTopLevelUnionParts(pat)
			for _, p := range parts {
				tp := strings.TrimSpace(p)
				for ast.HasEnclosingDelims(tp, '(', ')') {
					inner := strings.TrimSpace(tp[1 : len(tp)-1])
					if ast.HasTopLevelComma(inner) {
						break
					}
					tp = inner
				}
				if tp == "true" {
					hasTrue = true
				} else if tp == "false" {
					hasFalse = true
				} else if tp == "_" {
					hasWildcard = true
				}
			}

			if pat == "_" {
				hasWildcard = true
				if c.AsName != "" && c.AsName != "_" {
					asT := targetT
					if asT == nil {
						asT = TypeUnknown
					}
					_ = caseScope.Declare(c.AsName, asT)
				}
			} else if pat == "true" || pat == "false" {
				narrowedTargetT := narrowTypeByPattern(targetT, TypeBool)
				if id, isId := e.Target.(*ast.Identifier); isId {
					caseScope.declareNarrowed(inf.scope, id.Name, narrowedTargetT)
				}
				if c.AsName != "" && c.AsName != "_" {
					_ = caseScope.Declare(c.AsName, narrowedTargetT)
				}
			} else if pat != "" {
				narrowT, coveredT, err := inf.inferObservedPattern(e, caseIndex, pat)
				if err != nil {
					return nil, false, err
				}
				if coveredT == TypeUnknown {
					hasWildcard = true
				} else if coveredT != nil {
					coveredTypes = append(coveredTypes, coveredT)
				}
				narrowedTargetT := narrowTypeByPattern(targetT, narrowT)
				// If target is an identifier, narrow its type inside this case scope
				if id, isId := e.Target.(*ast.Identifier); isId {
					caseScope.declareNarrowed(inf.scope, id.Name, narrowedTargetT)
				}
				if c.AsName != "" && c.AsName != "_" {
					_ = caseScope.Declare(c.AsName, narrowedTargetT)
				}
			}
		}

		prevScope := inf.scope
		inf.scope = caseScope

		ftTypes, canFT, err := inf.inferBlock(c.Body)
		inf.scope = prevScope
		if err != nil {
			return nil, false, err
		}

		if canFT {
			allCasesTerminated = false
			caseTypes = append(caseTypes, ftTypes...)
		}
	}

	if hasTrue && hasFalse {
		coveredTypes = append(coveredTypes, TypeBool)
	}

	isExhaustive := hasWildcard
	if !isExhaustive && targetT != nil && targetT != TypeUnknown {
		if len(coveredTypes) > 0 && IsAssignableTo(targetT, NewUnionType(coveredTypes...)) {
			isExhaustive = true
		}
	}

	if allCasesTerminated && isExhaustive {
		return TypeUnknown, false, nil
	}

	if len(caseTypes) == 0 {
		return emptyTuple, true, nil
	}

	if !isExhaustive {
		caseTypes = append(caseTypes, emptyTuple)
	}
	return NewUnionType(caseTypes...), true, nil
}

func isStaticErrorType(t Type) bool {
	return t != nil && t != TypeUnknown && ImplementsInterface(t, BuiltinErrorIface)
}

func removeErrorMembers(t Type) (Type, bool) {
	if t == nil || t == TypeUnknown {
		return TypeUnknown, true
	}
	if u, ok := t.(*UnionType); ok {
		var kept []Type
		for _, m := range u.Members {
			if !isStaticErrorType(m) {
				kept = append(kept, m)
			}
		}
		if len(kept) == 0 {
			return nil, false
		}
		return NewUnionType(kept...), true
	}
	if isStaticErrorType(t) {
		return nil, false
	}
	return t, true
}

func canValueSatisfyError(t Type) bool {
	if t == nil || t == TypeUnknown {
		return true
	}
	switch typ := t.(type) {
	case *TypeParamType, *SelfType, *InterfaceType:
		return true
	case *UnionType:
		for _, m := range typ.Members {
			if canValueSatisfyError(m) {
				return true
			}
		}
		return false
	case *StructType:
		if ImplementsInterface(typ, BuiltinErrorIface) {
			return true
		}
		if ContainsSelfOrParam(typ) {
			if _, errMsg := typ.LookupMember("Message"); errMsg == nil {
				if _, errInsp := typ.LookupMember("Inspect"); errInsp == nil {
					return true
				}
			}
		}
		return false
	default:
		return false
	}
}

func narrowElseErrorType(lhsT Type) Type {
	if lhsT == nil || lhsT == TypeUnknown {
		return BuiltinErrorIface
	}
	narrowed := narrowTypeByPattern(lhsT, BuiltinErrorIface)
	if narrowed == nil || narrowed == TypeUnknown {
		return BuiltinErrorIface
	}
	if _, isUnion := narrowed.(*UnionType); isUnion {
		// UnionType does not support direct member calls like err.Message(),
		// so widen multiple error variants to Error.
		return BuiltinErrorIface
	}
	if !isStaticErrorType(narrowed) {
		return BuiltinErrorIface
	}
	return narrowed
}

func (inf *Inferencer) inferElseExpr(e *ast.ElseExpr) (Type, bool, error) {
	lhsT, err := inf.inferExpr(e.Left)
	if err != nil {
		return nil, false, err
	}
	if !canValueSatisfyError(lhsT) {
		return nil, false, inf.nodeErr(e, "else handler requires Error-capable type, got %s", lhsT.String())
	}

	successT, hasSuccess := removeErrorMembers(lhsT)

	elseScope := NewScope(inf.scope)
	if e.Binder != "" && e.Binder != "_" {
		if err := elseScope.Declare(e.Binder, narrowElseErrorType(lhsT)); err != nil {
			return nil, false, inf.nodeErr(e, "%s", err.Error())
		}
	}

	prevScope := inf.scope
	inf.scope = elseScope
	ftTypes, handlerCanFT, err := inf.inferBlock(e.Body)
	inf.scope = prevScope
	if err != nil {
		return nil, false, err
	}

	if !hasSuccess && !handlerCanFT {
		return TypeUnknown, false, nil
	}

	var outTypes []Type
	if hasSuccess {
		outTypes = append(outTypes, successT)
	}
	if handlerCanFT {
		outTypes = append(outTypes, ftTypes...)
	}
	if len(outTypes) == 0 {
		return &TupleType{Elems: []Type{}}, true, nil
	}
	return NewUnionType(outTypes...), true, nil
}

func (inf *Inferencer) inferMemberOnType(e ast.Expr, targetT Type, member string) (Type, error) {
	effTargetT := targetT
	if tp, ok := targetT.(*TypeParamType); ok && tp.Constraint != nil {
		effTargetT = tp.Constraint
	}
	if st, ok := effTargetT.(*StructType); ok {
		return st.LookupMember(member)
	}
	if it, ok := effTargetT.(*InterfaceType); ok {
		resolvedIt := ResolveInterfaceForReceiver(it, targetT)
		if mSig, ok := resolvedIt.LookupMethod(member); ok {
			return mSig, nil
		}
		return nil, inf.nodeErr(e, "interface %s has no method '%s'", it.Name, member)
	}
	if targetT == TypeUnknown {
		return TypeUnknown, nil
	}
	if bSig, ok := LookupBuiltinTypeMethod(targetT, member); ok {
		return bSig, nil
	}
	if u, ok := targetT.(*UnionType); ok {
		nonNilT := removeNilFromType(u)
		if nonNilT != TypeNil {
			if bSig, ok := LookupBuiltinTypeMethod(nonNilT, member); ok {
				return bSig, nil
			}
		}
	}
	return nil, inf.nodeErr(e, "cannot access member '%s' on non-struct/interface type %s", member, qual(targetT, targetT))
}

func (inf *Inferencer) inferIndexOnType(e ast.Expr, targetT Type, indexExpr ast.Expr, typeArg string) (Type, error) {
	if typeArg != "" && isGenericCalleeType(targetT) {
		if argT, err := inf.parseTypeAnnot(typeArg); err == nil {
			if resT, handled, err := inf.instantiateExplicitTypeArgs(e, targetT, []Type{argT}, true); err != nil {
				return nil, err
			} else if handled {
				return resT, nil
			}
		}
	}
	idxT, err := inf.inferExpr(indexExpr)
	if err != nil {
		return nil, err
	}
	effTargetT := targetT
	if tp, ok := targetT.(*TypeParamType); ok && tp.Constraint != nil {
		effTargetT = tp.Constraint
	}
	if st, ok := effTargetT.(*StructType); ok {
		if m, err := st.LookupMember("[]"); err == nil {
			if fnT, ok := m.(*FuncType); ok {
				return fnT.forArgs(idxT).Ret, nil
			}
		}
	}
	if it, ok := effTargetT.(*InterfaceType); ok {
		resolvedIt := ResolveInterfaceForReceiver(it, targetT)
		if m, ok := resolvedIt.LookupMethod("[]"); ok {
			return m.Ret, nil
		}
	}
	if tt, ok := effTargetT.(*TupleType); ok {
		if len(tt.Elems) > 0 {
			if !tt.IsVariadic {
				if intLit, ok := indexExpr.(*ast.IntLit); ok && intLit.BigValue == nil {
					idx := int(intLit.Value)
					if idx >= 0 && idx < len(tt.Elems) {
						return tt.Elems[idx], nil
					}
				} else if uExpr, ok := indexExpr.(*ast.UnaryExpr); ok && uExpr.Op == "-" {
					if intLit, ok := uExpr.Expr.(*ast.IntLit); ok && intLit.BigValue == nil {
						idx := len(tt.Elems) - int(intLit.Value)
						if idx >= 0 && idx < len(tt.Elems) {
							return tt.Elems[idx], nil
						}
					}
				}
				return NewUnionType(tt.Elems...), nil
			}
			return NewUnionType(tt.Elems...), nil
		}
	} else if dt, ok := effTargetT.(*DictType); ok {
		return dt.Value, nil
	} else if effTargetT == TypeString {
		return TypeString, nil
	} else if effTargetT == TypeBytes {
		return TypeInt, nil
	} else if effTargetT == TypeMatch || removeNilFromType(effTargetT) == TypeMatch {
		if idxT != TypeUnknown && !IsAssignableTo(idxT, NewUnionType(TypeInt, TypeString)) {
			return nil, inf.nodeErr(indexExpr, "match index must be Int or String, got %s", idxT)
		}
		if intLit, ok := indexExpr.(*ast.IntLit); ok && intLit.BigValue == nil && intLit.Value == 0 {
			return TypeString, nil
		}
		return NewUnionType(TypeString, TypeNil), nil
	}
	return TypeUnknown, nil
}

func (inf *Inferencer) inferTupleMethodCall(e ast.Expr, targetT Type, member string, args []ast.Expr) (Type, bool, error) {
	effTargetT := targetT
	if tp, ok := targetT.(*TypeParamType); ok && tp.Constraint != nil {
		effTargetT = tp.Constraint
	}
	targetTuple, ok := effTargetT.(*TupleType)
	if !ok {
		return nil, false, nil
	}
	switch member {
	case "Append":
		if len(args) == 0 {
			return nil, true, inf.nodeErr(e, "Append expects at least 1 argument, got 0")
		}
		var argT Type
		if len(args) == 1 {
			var err error
			argT, err = inf.inferExpr(args[0])
			if err != nil {
				return nil, true, err
			}
		} else {
			tupElems := make([]Type, len(args))
			for i, a := range args {
				t, err := inf.inferExpr(a)
				if err != nil {
					return nil, true, err
				}
				tupElems[i] = t
			}
			argT = &TupleType{Elems: tupElems}
		}
		return appendToTuple(targetTuple, []Type{argT}, false), true, nil
	case "Prepend":
		if len(args) == 0 {
			return nil, true, inf.nodeErr(e, "Prepend expects at least 1 argument, got 0")
		}
		var argT Type
		if len(args) == 1 {
			var err error
			argT, err = inf.inferExpr(args[0])
			if err != nil {
				return nil, true, err
			}
		} else {
			tupElems := make([]Type, len(args))
			for i, a := range args {
				t, err := inf.inferExpr(a)
				if err != nil {
					return nil, true, err
				}
				tupElems[i] = t
			}
			argT = &TupleType{Elems: tupElems}
		}
		newElems := append([]Type{argT}, targetTuple.Elems...)
		return &TupleType{Elems: newElems, IsVariadic: targetTuple.IsVariadic}, true, nil
	case "Concat":
		if len(args) < 1 {
			return nil, true, inf.nodeErr(e, "Concat expects at least 1 argument, got 0")
		}
		curTuple := targetTuple
		for i, arg := range args {
			argT, err := inf.inferExpr(arg)
			if err != nil {
				return nil, true, err
			}
			effArgT := argT
			if tp, ok := argT.(*TypeParamType); ok && tp.Constraint != nil {
				effArgT = tp.Constraint
			}
			if argTuple, ok := effArgT.(*TupleType); ok {
				curTuple = appendToTuple(curTuple, argTuple.Elems, argTuple.IsVariadic)
			} else if effArgT == TypeUnknown {
				curTuple = appendToTuple(curTuple, []Type{TypeUnknown}, true)
			} else {
				return nil, true, inf.nodeErr(arg, "Concat argument %d must be a tuple, got %s", i+1, argT)
			}
		}
		return curTuple, true, nil
	case "Slice":
		if len(args) < 1 || len(args) > 2 {
			return nil, true, inf.nodeErr(e, "Slice expects 1 or 2 arguments, got %d", len(args))
		}
		for _, arg := range args {
			argT, err := inf.inferExpr(arg)
			if err != nil {
				return nil, true, err
			}
			if argT != TypeInt && argT != TypeUnknown {
				return nil, true, inf.nodeErr(arg, "Slice arguments must be Int, got %s", argT)
			}
		}
		if len(args) == 1 {
			if intLit, ok := args[0].(*ast.IntLit); ok && intLit.BigValue == nil && intLit.Value >= 0 && int(intLit.Value) <= len(targetTuple.Elems) && !targetTuple.IsVariadic {
				return &TupleType{Elems: append([]Type(nil), targetTuple.Elems[int(intLit.Value):]...)}, true, nil
			}
		} else if len(args) == 2 {
			sLit, sOK := args[0].(*ast.IntLit)
			eLit, eOK := args[1].(*ast.IntLit)
			if sOK && eOK && sLit.BigValue == nil && eLit.BigValue == nil && sLit.Value >= 0 && eLit.Value >= sLit.Value && int(eLit.Value) <= len(targetTuple.Elems) && !targetTuple.IsVariadic {
				return &TupleType{Elems: append([]Type(nil), targetTuple.Elems[int(sLit.Value):int(eLit.Value)]...)}, true, nil
			}
		}
		var elemUnion []Type
		for _, el := range targetTuple.Elems {
			elemUnion = append(elemUnion, el)
		}
		var retElem Type = TypeUnknown
		if len(elemUnion) > 0 {
			retElem = NewUnionType(elemUnion...)
		}
		return &TupleType{Elems: []Type{retElem}, IsVariadic: true}, true, nil
	}
	return nil, false, nil
}

// isTypeConstructorCallee reports whether callee statically names a type
// definition (struct/interface) rather than a value expression holding an instance.
func (inf *Inferencer) isTypeConstructorCallee(callee ast.Expr) bool {
	if inf == nil || callee == nil {
		return false
	}
	switch c := callee.(type) {
	case *ast.Identifier:
		if inf.SkipFieldScope != nil && inf.SkipFieldScope[c] {
			_, outerSc, found := inf.scope.lookupBeyondFieldsWithScope(c.Name)
			return found && outerSc.typeNames[c.Name]
		}
		_, sc, ok := inf.scope.lookupWithScope(c.Name)
		return ok && sc.typeNames[c.Name]
	case *ast.ModuleAccessExpr:
		if mod, ok := inf.modules[c.Module]; ok && mod.Types != nil {
			_, isType := mod.Types[c.Member]
			return isType
		}
		return false
	case *ast.IndexExpr:
		if c.TypeArg == "" {
			return false
		}
		return inf.isTypeConstructorCallee(c.Target)
	case *ast.TypeInstExpr:
		return inf.isTypeConstructorCallee(c.Target)
	default:
		return false
	}
}

// canValueBeCallableType reports whether any runtime value of type t can be called.
func canValueBeCallableType(t Type, visited map[*TypeParamType]bool) bool {
	if t == nil || t == TypeUnknown {
		return true
	}
	switch typ := t.(type) {
	case PrimType:
		return typ == TypeUnknown
	case *TupleType, *DictType, *StructType, *ModuleType:
		return false
	case *FuncType, *TypeVar:
		return true
	case *InterfaceType:
		// Function values only provide built-in Inspect/Type methods; interfaces
		// requiring any other method cannot be satisfied by a callable value.
		return ImplementsInterface(&FuncType{Arg: TypeUnknown, Ret: TypeUnknown}, typ)
	case *TypeParamType:
		if typ.Constraint == nil || visited[typ] {
			return true
		}
		if visited == nil {
			visited = make(map[*TypeParamType]bool)
		}
		visited[typ] = true
		return canValueBeCallableType(typ.Constraint, visited)
	case *UnionType:
		for _, m := range typ.Members {
			if canValueBeCallableType(m, visited) {
				return true
			}
		}
		return false
	default:
		return true
	}
}

func (inf *Inferencer) propagateLambdaParams(lam *ast.LambdaExpr, expectedParamT Type) {
	if lam == nil || expectedParamT == nil {
		return
	}
	lamFnT, ok := expectedParamT.(*FuncType)
	if !ok {
		return
	}
	lamArgTup, isTup := lamFnT.Arg.(*TupleType)
	if !isTup {
		return
	}
	if inf.lambdaParamTypes == nil {
		inf.lambdaParamTypes = make(map[*ast.LambdaExpr][]Type)
	}
	slots := inf.lambdaParamTypes[lam]
	if len(slots) < len(lam.Params) {
		grown := make([]Type, len(lam.Params))
		copy(grown, slots)
		slots = grown
	}
	changed := false
	for idx := range lam.Params {
		if lam.Params[idx].TypeAnnot == "" && idx < len(lamArgTup.Elems) {
			elemT := lamArgTup.Elems[idx]
			if elemT != nil && elemT != TypeUnknown && !ContainsSelfOrParam(elemT) {
				if slots[idx] == nil || slots[idx] == TypeUnknown {
					slots[idx] = elemT
					changed = true
				}
			}
		}
	}
	if changed {
		inf.lambdaParamTypes[lam] = slots
	}
}

func (inf *Inferencer) inferCallWithCalleeType(e ast.Expr, calleeExpr ast.Expr, callArgsOrig []ast.Expr, block *ast.BlockLiteral, calleeT Type) (Type, error) {
	effCalleeT := calleeT
	calleeTP, isTypeParam := calleeT.(*TypeParamType)
	if isTypeParam && calleeTP.Constraint != nil {
		effCalleeT = calleeTP.Constraint
	}
	isConstructor := !isTypeParam && inf.isTypeConstructorCallee(calleeExpr)
	if st, ok := effCalleeT.(*StructType); ok && isConstructor {
		if len(st.TypeParams) > 0 && len(st.TypeArgs) == 0 {
			bindings := make(map[string]Type)
			argStartIdx := 0
			if len(callArgsOrig) >= 2 {
				if _, isNamed := callArgsOrig[0].(*ast.NamedArgExpr); !isNamed {
					if firstT, err := inf.inferExpr(callArgsOrig[0]); err == nil {
						if firstSt, ok := firstT.(*StructType); ok && sameStructDecl(firstSt, st) && len(firstSt.TypeArgs) == len(st.TypeParams) {
							hasNamedInRest := false
							for _, a := range callArgsOrig[1:] {
								if _, ok := a.(*ast.NamedArgExpr); ok {
									hasNamedInRest = true
									break
								}
							}
							isCopy := hasNamedInRest
							if !isCopy {
								var firstExpectedT Type
								maxPositional := 0
								if initFn, hasInit := st.Methods["init"]; hasInit {
									maxPositional = initFn.MaxArity
									if tup, ok := initFn.Arg.(*TupleType); ok && len(tup.Elems) > 0 {
										firstExpectedT = tup.Elems[0]
									}
								} else {
									maxPositional = len(st.FieldOrder)
									if len(st.FieldOrder) > 0 {
										firstExpectedT = st.Fields[st.FieldOrder[0]]
									}
								}
								if maxPositional >= 0 && len(callArgsOrig) > maxPositional {
									isCopy = true
								} else if firstExpectedT != nil && firstExpectedT != TypeUnknown {
									testBindings := make(map[string]Type)
									unifyTypeParams(firstExpectedT, firstT, testBindings)
									subExpected := Substitute(firstExpectedT, testBindings)
									if !IsAssignableTo(firstT, subExpected) {
										isCopy = true
									} else {
										for _, tp := range st.TypeParams {
											if bound, hasB := testBindings[tp.Name]; hasB && tp.Constraint != nil {
												subC := Substitute(tp.Constraint, testBindings)
												if !IsAssignableTo(bound, subC) {
													isCopy = true
													break
												}
											}
										}
									}
								}
							}
							if isCopy {
								for i, tp := range st.TypeParams {
									bindings[tp.Name] = firstSt.TypeArgs[i]
								}
								argStartIdx = 1
							}
						}
					}
				}
			}
			var initTuple *TupleType
			if initFn, hasInit := st.Methods["init"]; hasInit {
				if tup, ok := initFn.Arg.(*TupleType); ok {
					initTuple = tup
				}
			}
			posIdx := 0
			for i := argStartIdx; i < len(callArgsOrig); i++ {
				arg := callArgsOrig[i]
				if named, isNamed := arg.(*ast.NamedArgExpr); isNamed {
					if expectedFieldT, hasField := st.Fields[named.Name]; hasField {
						valT, err := inf.inferExpr(named.Value)
						if err == nil {
							unifyTypeParams(expectedFieldT, valT, bindings)
						}
					}
				} else {
					var expectedParamT Type
					if initTuple != nil {
						if posIdx < len(initTuple.Elems) {
							expectedParamT = initTuple.Elems[posIdx]
						}
					} else if posIdx < len(st.FieldOrder) {
						fName := st.FieldOrder[posIdx]
						expectedParamT = st.Fields[fName]
					}
					if expectedParamT != nil {
						valT, err := inf.inferExpr(arg)
						if err == nil {
							unifyTypeParams(expectedParamT, valT, bindings)
						}
					}
					posIdx++
				}
			}
			typeArgs := make([]Type, len(st.TypeParams))
			for i, tp := range st.TypeParams {
				if bound, ok := bindings[tp.Name]; ok {
					typeArgs[i] = bound
				} else if tp.Default != nil {
					typeArgs[i] = Substitute(tp.Default, bindings)
					bindings[tp.Name] = typeArgs[i]
				} else {
					typeArgs[i] = TypeUnknown
				}
			}
			if err := ValidateTypeConstraints(st.TypeParams, typeArgs); err != nil {
				return nil, inf.nodeErr(e, "%s", err.Error())
			}
			st = InstantiateStruct(st, typeArgs)
			calleeT = st
		}
		isCopyUpdate := false
		if len(callArgsOrig) >= 2 {
			if _, isNamed := callArgsOrig[0].(*ast.NamedArgExpr); !isNamed {
				if firstT, err := inf.inferExpr(callArgsOrig[0]); err == nil && firstT.Equals(st) {
					hasNamedInRest := false
					for _, a := range callArgsOrig[1:] {
						if _, ok := a.(*ast.NamedArgExpr); ok {
							hasNamedInRest = true
							break
						}
					}
					if hasNamedInRest {
						isCopyUpdate = true
					} else {
						var firstExpectedT Type
						maxPositional := 0
						if initFn, hasInit := st.Methods["init"]; hasInit {
							maxPositional = initFn.MaxArity
							if tup, ok := initFn.Arg.(*TupleType); ok && len(tup.Elems) > 0 {
								firstExpectedT = tup.Elems[0]
							}
						} else {
							maxPositional = len(st.FieldOrder)
							if len(st.FieldOrder) > 0 {
								firstExpectedT = st.Fields[st.FieldOrder[0]]
							}
						}
						if maxPositional >= 0 && len(callArgsOrig) > maxPositional {
							isCopyUpdate = true
						} else if firstExpectedT != nil && firstExpectedT != TypeUnknown && !IsAssignableTo(firstT, firstExpectedT) {
							isCopyUpdate = true
						}
					}
				}
			}
		}
		if isCopyUpdate {
			posIdx := 0
			for i := 1; i < len(callArgsOrig); i++ {
				arg := callArgsOrig[i]
				if named, isNamed := arg.(*ast.NamedArgExpr); isNamed {
					if expectedFieldT, hasField := st.Fields[named.Name]; hasField {
						valT, err := inf.inferExpr(named.Value)
						if err != nil {
							return nil, err
						}
						if !IsAssignableTo(valT, expectedFieldT) {
							return nil, inf.nodeErr(named.Value, "type mismatch for field '%s' in struct '%s': expected %s, got %s", named.Name, st.Name, qual(expectedFieldT, valT), qual(valT, expectedFieldT))
						}
					} else {
						return nil, inf.nodeErr(named, "unknown field '%s' in struct '%s'", named.Name, st.Name)
					}
				} else {
					if posIdx < len(st.FieldOrder) {
						fName := st.FieldOrder[posIdx]
						expectedFieldT := st.Fields[fName]
						valT, err := inf.inferExpr(arg)
						if err != nil {
							return nil, err
						}
						if !IsAssignableTo(valT, expectedFieldT) {
							return nil, inf.nodeErr(arg, "type mismatch for field '%s' in struct '%s': expected %s, got %s", fName, st.Name, qual(expectedFieldT, valT), qual(valT, expectedFieldT))
						}
						posIdx++
					} else {
						return nil, inf.nodeErr(arg, "too many arguments for struct '%s' update", st.Name)
					}
				}
			}
		} else {
			if initFn, hasInit := st.Methods["init"]; hasInit {
				if initFn.hasRenamedParam() {
					var argTypes []Type
					for _, arg := range callArgsOrig {
						if _, isNamed := arg.(*ast.NamedArgExpr); !isNamed {
							argT, err := inf.inferExpr(arg)
							if err != nil {
								return nil, err
							}
							argTypes = append(argTypes, argT)
						}
					}
					initFn = initFn.forArgs(argTypes...)
				}
				if argTuple, ok := initFn.Arg.(*TupleType); ok {
					var posArgs []ast.Expr
					hasNamed := false
					namedNames := make(map[string]bool)
					for _, arg := range callArgsOrig {
						if named, isNamed := arg.(*ast.NamedArgExpr); isNamed {
							hasNamed = true
							namedNames[named.Name] = true
							if expectedFieldT, hasField := st.Fields[named.Name]; hasField {
								valT, err := inf.inferExpr(named.Value)
								if err != nil {
									return nil, err
								}
								if !IsAssignableTo(valT, expectedFieldT) {
									return nil, inf.nodeErr(named.Value, "type mismatch for field '%s' in struct '%s': expected %s, got %s", named.Name, st.Name, qual(expectedFieldT, valT), qual(valT, expectedFieldT))
								}
							}
						} else {
							posArgs = append(posArgs, arg)
						}
					}

					minArgs := initFn.MinArgs()
					maxArgs := initFn.MaxArgs()
					if !hasNamed {
						if len(posArgs) < minArgs {
							return nil, inf.nodeErr(e, "struct '%s' constructor expects at least %d arguments, got %d", st.Name, minArgs, len(posArgs))
						}
						if maxArgs != -1 && len(posArgs) > maxArgs {
							return nil, inf.nodeErr(e, "struct '%s' constructor expects at most %d arguments, got %d", st.Name, maxArgs, len(posArgs))
						}
					} else {
						if maxArgs != -1 && len(posArgs) > maxArgs {
							return nil, inf.nodeErr(e, "struct '%s' constructor expects at most %d arguments, got %d", st.Name, maxArgs, len(posArgs))
						}
					}

					for i, arg := range posArgs {
						var expectedParamT Type
						if i < len(argTuple.Elems)-1 {
							expectedParamT = argTuple.Elems[i]
						} else if argTuple.IsVariadic && len(argTuple.Elems) > 0 {
							expectedParamT = argTuple.Elems[len(argTuple.Elems)-1]
						} else if i < len(argTuple.Elems) {
							expectedParamT = argTuple.Elems[i]
						}
						if expectedParamT != nil {
							argT, err := inf.inferExpr(arg)
							if err != nil {
								return nil, err
							}
							if !IsAssignableTo(argT, expectedParamT) {
								return nil, inf.nodeErr(arg, "type mismatch in argument %d of struct '%s' constructor: expected %s, got %s", i+1, st.Name, qual(operandType(initFn, expectedParamT, argT), argT), qual(argT, operandType(initFn, expectedParamT, argT)))
							}
						}
					}
				}
			}
		}
		return st, nil
	}
	if iface, ok := effCalleeT.(*InterfaceType); ok && iface == BuiltinErrorIface && isConstructor {
		for _, argExpr := range callArgsOrig {
			if _, err := inf.inferExpr(argExpr); err != nil {
				return nil, err
			}
		}
		return iface, nil
	}
	if fnT, ok := effCalleeT.(*FuncType); ok {
		if len(fnT.TypeParams) > 0 {
			bindings := make(map[string]Type)
			argTuple, isTuple := fnT.Arg.(*TupleType)
			if isTuple {
				callArgs := callArgsOrig
				if fnT.BlockParam == nil && block != nil {
					callArgs = append(append([]ast.Expr(nil), callArgsOrig...), block)
				}
				// Phase A: Non-lambda arguments; generic functions that do not go
				// by their names come last, for what the others bind
				var generic [][2]Type
				for i, argExpr := range callArgs {
					if _, isLambda := argExpr.(*ast.LambdaExpr); !isLambda {
						argT, err := inf.inferExpr(argExpr)
						if err == nil {
							var paramT Type
							if i < len(argTuple.Elems) {
								paramT = argTuple.Elems[i]
							} else if argTuple.IsVariadic && len(argTuple.Elems) > 0 {
								paramT = argTuple.Elems[len(argTuple.Elems)-1]
							}
							argT = inf.renameParams(argT)
							if f, ok := argT.(*FuncType); ok && f.hasRenamedParam() && paramT != nil {
								generic = append(generic, [2]Type{paramT, argT})
							} else if paramT != nil {
								unifyTypeParams(paramT, argT, bindings)
							}
						}
					}
				}
				for _, g := range generic {
					unifyTypeParams(g[0], g[1], bindings)
				}
				// Phase B: Lambda arguments with propagated parameter types
				for i, argExpr := range callArgs {
					if lam, isLambda := argExpr.(*ast.LambdaExpr); isLambda {
						var paramT Type
						if i < len(argTuple.Elems) {
							paramT = argTuple.Elems[i]
						} else if argTuple.IsVariadic && len(argTuple.Elems) > 0 {
							paramT = argTuple.Elems[len(argTuple.Elems)-1]
						}
						if paramT != nil {
							subParamT := Substitute(paramT, bindings)
							inf.propagateLambdaParams(lam, subParamT)
							lamT, err := inf.inferExpr(lam)
							if err == nil {
								unifyTypeParams(paramT, lamT, bindings)
							}
						}
					}
				}
				// Phase B2: block if fnT.BlockParam != nil
				if fnT.BlockParam != nil && block != nil {
					subBp := Substitute(fnT.BlockParam, bindings)
					if bpFunc, isFunc := subBp.(*FuncType); isFunc {
						if argTup, isTup := bpFunc.Arg.(*TupleType); isTup {
							for idx := range block.Params {
								if block.Params[idx].TypeAnnot == "" && idx < len(argTup.Elems) && argTup.Elems[idx] != TypeUnknown {
									inf.setBlockParamType(&block.Params[idx], argTup.Elems[idx])
								}
							}
						}
					}
					bT, err := inf.inferExpr(block)
					if err == nil {
						unifyTypeParams(fnT.BlockParam, bT, bindings)
					}
				}
			}
			typeArgs := make([]Type, len(fnT.TypeParams))
			for i, tp := range fnT.TypeParams {
				if bound, ok := bindings[tp.Name]; ok {
					typeArgs[i] = bound
				} else if tp.Default != nil {
					typeArgs[i] = Substitute(tp.Default, bindings)
					bindings[tp.Name] = typeArgs[i]
				} else {
					typeArgs[i] = TypeUnknown
					bindings[tp.Name] = TypeUnknown
				}
			}
			if err := ValidateTypeConstraints(fnT.TypeParams, typeArgs); err != nil {
				return nil, inf.nodeErr(e, "%s", err.Error())
			}
			if inf.CallTypeArgs != nil {
				inf.CallTypeArgs[e] = typeArgs
			}
			origFnT := fnT
			instFn := Substitute(fnT, bindings).(*FuncType)
			instFn.TypeParams = nil
			instFn.TypeArgs = typeArgs
			fnT = instFn
			calleeT = instFn
			if inf.funcCtx != nil && (inf.funcCtx.fnType == origFnT || inf.funcCtx.fnType == fnT || (inf.funcCtx.mirrorFnType != nil && (inf.funcCtx.mirrorFnType == origFnT || inf.funcCtx.mirrorFnType == fnT))) {
				inf.funcCtx.selfCalled = true
			}
		}
		if inf.funcCtx != nil && (inf.funcCtx.fnType == fnT || (inf.funcCtx.mirrorFnType != nil && inf.funcCtx.mirrorFnType == fnT)) {
			inf.funcCtx.selfCalled = true
		}
		if len(fnT.Overloads) > 0 && fnT.BlockParam == nil && block == nil {
			argTypes := make([]Type, len(callArgsOrig))
			for i, argExpr := range callArgsOrig {
				argT, err := inf.inferExpr(argExpr)
				if err != nil {
					return nil, err
				}
				argTypes[i] = argT
			}
			var matchedRets []Type
			var lastMismatch error
			for _, ov := range fnT.Overloads {
				ovArgTup, isTup := ov.Arg.(*TupleType)
				if !isTup {
					continue
				}
				if len(argTypes) < ov.MinArgs() {
					continue
				}
				if ov.MaxArgs() != -1 && len(argTypes) > ov.MaxArgs() {
					continue
				}
				allOK := true
				for i, argT := range argTypes {
					var expectedParamT Type
					if i < len(ovArgTup.Elems) {
						expectedParamT = ovArgTup.Elems[i]
					} else if ovArgTup.IsVariadic && len(ovArgTup.Elems) > 0 {
						expectedParamT = ovArgTup.Elems[len(ovArgTup.Elems)-1]
					}
					if expectedParamT != nil && !IsAssignableTo(argT, expectedParamT) {
						allOK = false
						lastMismatch = inf.nodeErr(callArgsOrig[i], "type mismatch in argument %d: expected %s, got %s", i+1, qual(expectedParamT, argT), qual(argT, expectedParamT))
						break
					}
				}
				if allOK {
					matchedRets = append(matchedRets, ov.Ret)
				}
			}
			if len(matchedRets) == 0 {
				if lastMismatch != nil {
					return nil, lastMismatch
				}
				return nil, inf.nodeErr(e, "no matching overload for function call with %d arguments", len(callArgsOrig))
			}
			if len(matchedRets) == 1 {
				return matchedRets[0], nil
			}
			return NewUnionType(matchedRets...), nil
		}
		args := callArgsOrig
		if fnT.BlockParam != nil {
			if block != nil {
				if bpFunc, isFunc := fnT.BlockParam.(*FuncType); isFunc {
					if argTup, isTup := bpFunc.Arg.(*TupleType); isTup {
						for idx := range block.Params {
							if block.Params[idx].TypeAnnot == "" {
								if idx < len(argTup.Elems) && argTup.Elems[idx] != TypeUnknown {
									inf.setBlockParamType(&block.Params[idx], argTup.Elems[idx])
								}
							}
						}
					}
				}
				bT, err := inf.inferExpr(block)
				if err != nil {
					return nil, err
				}
				if fnT.BlockParam != TypeUnknown && !IsAssignableTo(bT, fnT.BlockParam) {
					return nil, inf.nodeErr(block, "type mismatch for block argument: expected %s, got %s", qual(fnT.BlockParam, bT), qual(bT, fnT.BlockParam))
				}
			} else if !fnT.BlockOpt {
				return nil, inf.nodeErr(e, "function requires a block argument (&block)")
			}
		} else {
			if block != nil {
				args = append(append([]ast.Expr(nil), callArgsOrig...), block)
			}
		}

		if argTuple, ok := fnT.Arg.(*TupleType); ok {
			minArgs := fnT.MinArgs()
			maxArgs := fnT.MaxArgs()
			if len(args) < minArgs {
				return nil, inf.nodeErr(e, "function expects at least %d arguments, got %d", minArgs, len(args))
			}
			if maxArgs != -1 && len(args) > maxArgs {
				return nil, inf.nodeErr(e, "function expects at most %d arguments, got %d", maxArgs, len(args))
			}
			for i, argExpr := range args {
				var expectedParamT Type
				if i < len(argTuple.Elems) {
					expectedParamT = argTuple.Elems[i]
				} else if argTuple.IsVariadic && len(argTuple.Elems) > 0 {
					expectedParamT = argTuple.Elems[len(argTuple.Elems)-1]
				}
				if lam, isLambda := argExpr.(*ast.LambdaExpr); isLambda && expectedParamT != nil {
					inf.propagateLambdaParams(lam, expectedParamT)
				}
				argT, err := inf.inferExpr(argExpr)
				if err != nil {
					return nil, err
				}
				argT = inf.renameParams(argT)
				if i < len(argTuple.Elems) {
					if !IsAssignableTo(argT, expectedParamT) {
						return nil, inf.nodeErr(argExpr, "type mismatch in argument %d: expected %s, got %s", i+1, qual(expectedParamT, argT), qual(argT, expectedParamT))
					}
				} else if argTuple.IsVariadic && len(argTuple.Elems) > 0 {
					if !IsAssignableTo(argT, expectedParamT) {
						return nil, inf.nodeErr(argExpr, "type mismatch in variadic argument %d: expected %s, got %s", i+1, qual(expectedParamT, argT), qual(argT, expectedParamT))
					}
				}
			}
		} else if ut, ok := fnT.Arg.(*UnionType); ok {
			argTypes := make([]Type, len(args))
			for i, argExpr := range args {
				argT, err := inf.inferExpr(argExpr)
				if err != nil {
					return nil, err
				}
				argTypes[i] = argT
			}
			matched := false
			var lastMismatch error
			for _, cand := range ut.Members {
				if optTuple, ok := cand.(*TupleType); ok {
					if !optTuple.IsVariadic && len(args) != len(optTuple.Elems) {
						continue
					}
					if optTuple.IsVariadic && len(optTuple.Elems) > 0 && len(args) < len(optTuple.Elems)-1 {
						continue
					}
					typesMatch := true
					for i, argT := range argTypes {
						var expectedParamT Type
						if i < len(optTuple.Elems) {
							expectedParamT = optTuple.Elems[i]
						} else if optTuple.IsVariadic && len(optTuple.Elems) > 0 {
							expectedParamT = optTuple.Elems[len(optTuple.Elems)-1]
						}
						if expectedParamT != nil && !IsAssignableTo(argT, expectedParamT) {
							typesMatch = false
							lastMismatch = inf.nodeErr(args[i], "type mismatch in argument %d: expected %s, got %s", i+1, qual(expectedParamT, argT), qual(argT, expectedParamT))
							break
						}
					}
					if typesMatch {
						matched = true
						break
					}
				}
			}
			if !matched {
				if lastMismatch != nil {
					return nil, lastMismatch
				}
				return nil, inf.nodeErr(e, "no matching signature for function call with %d arguments", len(args))
			}
		} else {
			for _, argExpr := range args {
				if _, err := inf.inferExpr(argExpr); err != nil {
					return nil, err
				}
			}
		}
		return fnT.Ret, nil
	}
	for _, argExpr := range callArgsOrig {
		if _, err := inf.inferExpr(argExpr); err != nil {
			return nil, err
		}
	}
	if block != nil {
		if _, err := inf.inferExpr(block); err != nil {
			return nil, err
		}
	}
	// Reject non-callable types (primitives, tuples, dicts, struct/error instances,
	// non-Error interface definitions or non-callable interfaces, non-callable-only
	// unions, and type parameters constrained to non-callable types).
	if iface, isIface := effCalleeT.(*InterfaceType); isConstructor && isIface && iface != BuiltinErrorIface {
		return nil, inf.nodeErr(e, "cannot call non-function type %s", calleeT)
	}
	if !isConstructor && !canValueBeCallableType(calleeT, nil) {
		return nil, inf.nodeErr(e, "cannot call non-function type %s", calleeT)
	}
	return TypeUnknown, nil
}

func canValueSatisfyNil(t Type) bool {
	if t == nil || t == TypeUnknown {
		return true
	}
	switch typ := t.(type) {
	case *TypeVar:
		return true
	case PrimType:
		return typ == TypeNil
	case *InterfaceType:
		return ImplementsInterface(TypeNil, typ)
	case *TypeParamType:
		if typ.Constraint != nil {
			return canValueSatisfyNil(typ.Constraint)
		}
		return true
	case *UnionType:
		for _, m := range typ.Members {
			if canValueSatisfyNil(m) {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func canValueSatisfyNilOrError(t Type) bool {
	return canValueSatisfyNil(t) || canValueSatisfyError(t)
}

func removeNilMembers(t Type) (Type, bool) {
	if t == nil || t == TypeUnknown {
		return TypeUnknown, true
	}
	if t == TypeNil {
		return nil, false
	}
	if u, ok := t.(*UnionType); ok {
		var kept []Type
		for _, m := range u.Members {
			if m != TypeNil {
				kept = append(kept, m)
			}
		}
		if len(kept) == 0 {
			return nil, false
		}
		return NewUnionType(kept...), true
	}
	return t, true
}

func splitSafeNavType(t Type) (remaining Type, hasRemaining bool, shortTypes []Type) {
	if t == nil || t == TypeUnknown {
		return TypeUnknown, true, nil
	}
	if _, isTV := t.(*TypeVar); isTV {
		return t, true, nil
	}
	switch typ := t.(type) {
	case PrimType:
		if typ == TypeNil {
			return nil, false, []Type{TypeNil}
		}
		return t, true, nil
	case *StructType:
		if isStaticErrorType(typ) {
			return nil, false, []Type{typ}
		}
		return t, true, nil
	case *InterfaceType:
		if isStaticErrorType(typ) {
			return nil, false, []Type{typ}
		}
		var shorts []Type
		if ImplementsInterface(TypeNil, typ) {
			shorts = append(shorts, TypeNil)
		}
		shorts = append(shorts, BuiltinErrorIface)
		return typ, true, shorts
	case *TypeParamType:
		var shorts []Type
		if canValueSatisfyNil(typ) {
			shorts = append(shorts, TypeNil)
		}
		if canValueSatisfyError(typ) {
			shorts = append(shorts, BuiltinErrorIface)
		}
		return typ, true, shorts
	case *UnionType:
		var kept []Type
		var shorts []Type
		for _, m := range typ.Members {
			if m == TypeNil {
				shorts = append(shorts, TypeNil)
				continue
			}
			if isStaticErrorType(m) {
				shorts = append(shorts, m)
				continue
			}
			kept = append(kept, m)
		}
		if len(kept) == 0 {
			return nil, false, shorts
		}
		return NewUnionType(kept...), true, shorts
	default:
		return t, true, nil
	}
}

func (inf *Inferencer) inferCoalesceExpr(e *ast.CoalesceExpr) (Type, error) {
	leftT, err := inf.inferExpr(e.Left)
	if err != nil {
		return nil, err
	}
	rightT, err := inf.inferExpr(e.Right)
	if err != nil {
		return nil, err
	}
	if !canValueSatisfyNil(leftT) {
		inf.addRedundantWarning(e.Pos(), "coalescing operator '??' on non-Nil type %s; right-hand side is unreachable", leftT.String())
		return leftT, nil
	}
	nonNilLeft, hasNonNil := removeNilMembers(leftT)
	if !hasNonNil {
		return rightT, nil
	}
	if nonNilLeft.Equals(rightT) {
		return nonNilLeft, nil
	}
	return NewUnionType(nonNilLeft, rightT), nil
}

func (inf *Inferencer) inferOptionalChainExpr(e *ast.OptionalChainExpr) (Type, error) {
	base, steps := ast.UnwindOptionalChain(e)
	curT, err := inf.inferExpr(base)
	if err != nil {
		return nil, err
	}
	var shortTypes []Type
	narrowForSafe := func(step ast.Expr, t Type) (Type, error) {
		if !canValueSatisfyNilOrError(t) {
			inf.addRedundantWarning(step.Pos(), "null-safe operator on non-Nil/non-Error type %s", t.String())
			return t, nil
		}
		rem, hasRem, shorts := splitSafeNavType(t)
		if !hasRem {
			return nil, inf.nodeErr(step, "cannot apply null-safe operation on %s", t.String())
		}
		shortTypes = append(shortTypes, shorts...)
		return rem, nil
	}

	for i := 0; i < len(steps); i++ {
		step := steps[i]
		var stepCalleeExpr ast.Expr
		if i == 0 {
			stepCalleeExpr = base
		}
		switch s := step.(type) {
		case *ast.SafeMemberAccessExpr:
			curT, err = narrowForSafe(s, curT)
			if err != nil {
				return nil, err
			}
			if i+1 < len(steps) {
				if call, ok := steps[i+1].(*ast.CallExpr); ok && call.Callee == s {
					if retT, handled, err := inf.inferTupleMethodCall(call, curT, s.Member, call.Args); err != nil {
						return nil, err
					} else if handled {
						curT = retT
						if inf.ExprTypes != nil {
							inf.ExprTypes[call] = curT
						}
						i++
						continue
					}
				}
			}
			curT, err = inf.inferMemberOnType(s, curT, s.Member)
			if err != nil {
				return nil, err
			}
		case *ast.MemberAccessExpr:
			if i+1 < len(steps) {
				if call, ok := steps[i+1].(*ast.CallExpr); ok && call.Callee == s {
					if retT, handled, err := inf.inferTupleMethodCall(call, curT, s.Member, call.Args); err != nil {
						return nil, err
					} else if handled {
						curT = retT
						if inf.ExprTypes != nil {
							inf.ExprTypes[call] = curT
						}
						i++
						continue
					}
				}
			}
			curT, err = inf.inferMemberOnType(s, curT, s.Member)
			if err != nil {
				return nil, err
			}
		case *ast.SafeIndexExpr:
			curT, err = narrowForSafe(s, curT)
			if err != nil {
				return nil, err
			}
			curT, err = inf.inferIndexOnType(s, curT, s.Index, "")
			if err != nil {
				return nil, err
			}
		case *ast.IndexExpr:
			curT, err = inf.inferIndexOnType(s, curT, s.Index, s.TypeArg)
			if err != nil {
				return nil, err
			}
		case *ast.TypeInstExpr:
			args := make([]Type, len(s.TypeArgs))
			for j, aStr := range s.TypeArgs {
				t, err := inf.parseTypeAnnot(aStr)
				if err != nil {
					return nil, err
				}
				args[j] = t
			}
			resT, handled, err := inf.instantiateExplicitTypeArgs(s, curT, args, false)
			if err != nil {
				return nil, err
			}
			if !handled {
				return nil, inf.nodeErr(s, "cannot instantiate type arguments on %s", curT.String())
			}
			curT = resT
		case *ast.SafeCallExpr:
			curT, err = narrowForSafe(s, curT)
			if err != nil {
				return nil, err
			}
			curT, err = inf.inferCallWithCalleeType(s, stepCalleeExpr, s.Args, s.Block, curT)
			if err != nil {
				return nil, err
			}
		case *ast.CallExpr:
			curT, err = inf.inferCallWithCalleeType(s, stepCalleeExpr, s.Args, s.Block, curT)
			if err != nil {
				return nil, err
			}
		case *ast.ForceExpr:
			// Strict force does not change the static type.
		}
		if inf.ExprTypes != nil {
			inf.ExprTypes[step] = curT
		}
	}

	if len(shortTypes) == 0 {
		return curT, nil
	}
	all := make([]Type, 0, len(shortTypes)+1)
	all = append(all, curT)
	all = append(all, shortTypes...)
	return NewUnionType(all...), nil
}

func getFirstParamType(fnT *FuncType) (Type, bool) {
	if fnT == nil {
		return nil, false
	}
	if tup, ok := fnT.Arg.(*TupleType); ok && len(tup.Elems) > 0 {
		return tup.Elems[0], true
	}
	return nil, false
}

// EnableTypeEvidence requests pattern resolution evidence before InferProgram.
// Declaration provenance and the checked identity rule are independent of this map.
func (inf *Inferencer) EnableTypeEvidence() {
	if inf.PatternTypes == nil {
		inf.PatternTypes = make(map[ast.Expr]map[int]map[string]Type)
	}
}

// DeclarationID identifies a lexical declaration in this inference unit.
func (inf *Inferencer) DeclarationID(pos ast.Position) typeid.ID {
	if inf.legacyEvaluation {
		return typeid.ID{}
	}
	return typeid.ID{Source: inf.unit, Line: pos.Line, Col: pos.Col}
}

// recordParamOrigin records provenance, without changing parameter equality.
func (inf *Inferencer) recordParamOrigin(t *TypeParamType, p ast.TypeParam) {
	t.ParamID = inf.DeclarationID(p.Pos())
}

// setBlockParamType gives the unannotated block parameter p the type t, as the
// text of an annotation unless that names a type parameter hidden in the block.
func (inf *Inferencer) setBlockParamType(p *ast.FuncParam, t Type) {
	if !inf.mentionsHiddenParam(t) {
		p.TypeAnnot = t.String()
		return
	}
	if inf.blockParamTypes == nil {
		inf.blockParamTypes = make(map[*ast.FuncParam]Type)
	}
	inf.blockParamTypes[p] = t
}

// mentionsHiddenParam reports whether t has a type parameter whose name, as
// written, is not that parameter in the current scope.
func (inf *Inferencer) mentionsHiddenParam(t Type) bool {
	if typ, ok := t.(*TypeParamType); ok {
		inScope, ok := inf.scope.LookupType(shownName(typ.Name))
		p, isParam := inScope.(*TypeParamType)
		return ok && isParam && p.Name != typ.Name || typ.Name != shownName(typ.Name) && !ok
	}
	return anyTypePart(t, inf.mentionsHiddenParam)
}

// paramName returns the name by which the checker knows the type parameter p,
// declared in the current scope. That is p.Name unless another type parameter
// is in scope: then the position of the declaration is added, which keeps the
// two apart wherever parameters are compared or bound by name. The name is
// kept in p for the evaluator.
func (inf *Inferencer) paramName(p *ast.TypeParam) string {
	if p.Renamed == "" && inf.typeParamInScope(false) {
		p.Renamed = fmt.Sprintf("%s@%s:%d:%d", p.Name, inf.unit, p.Pos().Line, p.Pos().Col)
	}
	return p.CheckerName()
}

// typeParamInScope reports whether a type parameter is in scope, or, if renamed
// is set, one that has another name than the one it is written with.
func (inf *Inferencer) typeParamInScope(renamed bool) bool {
	for sc := inf.scope; sc != nil; sc = sc.parent {
		for name := range sc.typeNames {
			if p, ok := sc.bindings[name].(*TypeParamType); ok && (!renamed || p.Name != name) {
				return true
			}
		}
	}
	return false
}

// parseConstraint parses the constraint of the type parameter p. A generic
// interface given without arguments, with a parameter written like p, takes p
// for it, and for its other parameters those of the same declaration that are
// written like them. Renamed ones no longer have these names, so the arguments
// are then given.
func (inf *Inferencer) parseConstraint(annot string, p *TypeParamType) (Type, error) {
	constraint, err := inf.parseTypeAnnot(annot)
	if err != nil || p.Name == shownName(p.Name) {
		return constraint, err
	}
	return inf.withRenamedArgs(constraint, p), nil
}

func (inf *Inferencer) withRenamedArgs(constraint Type, p *TypeParamType) Type {
	switch c := constraint.(type) {
	case *InterfaceType:
		if len(c.TypeArgs) > 0 {
			break
		}
		args := make([]Type, len(c.TypeParams))
		renamed := make(map[string]Type)
		own, hasP := true, false
		for i, tp := range c.TypeParams {
			// The current scope is the one that declares the parameters.
			_, inScope := inf.scope.bindings[tp.Name]
			t, _ := inf.scope.LookupType(tp.Name)
			q, ok := t.(*TypeParamType)
			own = own && inScope && ok
			if ok {
				args[i] = q
				hasP = hasP || q == p
				if q.Name != shownName(q.Name) {
					renamed[tp.Name] = q
				}
			}
		}
		// Where every parameter has a default, as in Comparable, the interface
		// takes the defaults and none of the parameters in scope.
		defaulted := len(c.TypeParams) > 0 && !slices.ContainsFunc(c.TypeParams, func(tp TypeParamDef) bool { return tp.Default == nil })
		if own && (hasP || !defaulted) {
			return InstantiateInterface(c, args)
		}
		// With a default for some of them only, the names stay: a type argument
		// of the same name can still take the place of any of them.
		if !defaulted && slices.ContainsFunc(c.TypeParams, func(tp TypeParamDef) bool { return tp.Default != nil }) {
			break
		}
		bare := *c
		if defaulted {
			// Its parameters get names that nothing else can bind: withFreshParams
			// does not make these either.
			renamed = make(map[string]Type)
			bare.TypeParams = slices.Clone(c.TypeParams)
			for i, tp := range c.TypeParams {
				free := &TypeParamType{Name: tp.Name + "@="}
				bare.TypeParams[i] = TypeParamDef{Name: free.Name, Constraint: Substitute(tp.Constraint, renamed), Default: Substitute(tp.Default, renamed)}
				renamed[tp.Name] = free
			}
		}
		if len(renamed) > 0 {
			// The interface stays without arguments, but its methods and what
			// it embeds use these names.
			bare.instCache = nil
			bare.Embedded = make([]*InterfaceType, len(c.Embedded))
			for i, e := range c.Embedded {
				bare.Embedded[i] = Substitute(e, renamed).(*InterfaceType)
			}
			bare.Methods = make(map[string]*FuncType, len(c.Methods))
			for name, m := range c.Methods {
				bare.Methods[name] = Substitute(m, renamed).(*FuncType)
			}
			return &bare
		}
	case *UnionType:
		members := make([]Type, len(c.Members))
		for i, m := range c.Members {
			members[i] = inf.withRenamedArgs(m, p)
		}
		return NewUnionType(members...)
	}
	return constraint
}

// renameParams gives the type parameters of a generic function passed as an
// argument other names where a renamed one is in scope, so that they do not
// stand for parameters of the scope.
func (inf *Inferencer) renameParams(t Type) Type {
	f, ok := t.(*FuncType)
	if ok && len(f.TypeParams) > 0 && !f.hasRenamedParam() && inf.typeParamInScope(true) {
		return f.withFreshParams()
	}
	return t
}

// operandType returns the type to name when an argument of type got does not fit
// the parameter type pT of an operator method or init. A renamed parameter of f
// that stayed uninstantiated because got fails its constraint is named by the
// constraint.
func operandType(f *FuncType, pT, got Type) Type {
	p, ok := pT.(*TypeParamType)
	if ok && p.Constraint != nil && p.Name != shownName(p.Name) && !IsAssignableTo(got, p.Constraint) &&
		slices.ContainsFunc(f.TypeParams, func(tp TypeParamDef) bool { return tp.Name == p.Name }) {
		return p.Constraint
	}
	return pT
}

// shownName returns the name of a type parameter as it is written in the program.
func shownName(name string) string {
	shown, _, _ := strings.Cut(name, "@")
	return shown
}

func (inf *Inferencer) inferObservedPattern(e ast.Expr, index int, annot string) (Type, Type, error) {
	if inf.PatternTypes == nil {
		return inf.parsePatternTypeAnnot(annot)
	}
	previous := inf.patternSink
	sink := make(map[string]Type)
	inf.patternSink = sink
	defer func() { inf.patternSink = previous }()
	narrow, covered, err := inf.parsePatternTypeAnnot(annot)
	if err == nil {
		m := inf.PatternTypes[e]
		if m == nil {
			m = make(map[int]map[string]Type)
			inf.PatternTypes[e] = m
		}
		m[index] = sink
	}
	return narrow, covered, err
}
