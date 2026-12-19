package eval

import (
	"fmt"
	"path/filepath"

	"les/pkg/types"
)

// initPathModule registers the built-in path module (backed by path/filepath).
func (ev *Evaluator) initPathModule() {
	modType := types.NewBuiltinModuleType("path")
	exports := make(map[string]Value)

	exports["Sep"] = StringValue(string(filepath.Separator))

	unaryStr := func(name string, fn func(string) string) *BuiltinFunc {
		return &BuiltinFunc{
			Name:     name,
			FuncType: modType.Exports[name].(*types.FuncType),
			Fn: func(args []Value) (Value, error) {
				if len(args) != 1 {
					return nil, fmt.Errorf("%s expects 1 argument, got %d", name, len(args))
				}
				p, err := expectStringArg(args, 0, name)
				if err != nil {
					return nil, err
				}
				return StringValue(fn(p)), nil
			},
		}
	}

	exports["Join"] = &BuiltinFunc{
		Name:     "Join",
		FuncType: modType.Exports["Join"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			parts := make([]string, len(args))
			for i := range args {
				p, err := expectStringArg(args, i, "Join")
				if err != nil {
					return nil, err
				}
				parts[i] = p
			}
			return StringValue(filepath.Join(parts...)), nil
		},
	}

	exports["Base"] = unaryStr("Base", filepath.Base)
	exports["Dir"] = unaryStr("Dir", filepath.Dir)
	exports["Ext"] = unaryStr("Ext", filepath.Ext)
	exports["Clean"] = unaryStr("Clean", filepath.Clean)

	exports["IsAbs"] = &BuiltinFunc{
		Name:     "IsAbs",
		FuncType: modType.Exports["IsAbs"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("IsAbs expects 1 argument, got %d", len(args))
			}
			p, err := expectStringArg(args, 0, "IsAbs")
			if err != nil {
				return nil, err
			}
			return BoolValue(filepath.IsAbs(p)), nil
		},
	}

	exports["Split"] = &BuiltinFunc{
		Name:     "Split",
		FuncType: modType.Exports["Split"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Split expects 1 argument, got %d", len(args))
			}
			p, err := expectStringArg(args, 0, "Split")
			if err != nil {
				return nil, err
			}
			dir, file := filepath.Split(p)
			return &TupleValue{Elements: []Value{StringValue(dir), StringValue(file)}}, nil
		},
	}

	exports["Abs"] = &BuiltinFunc{
		Name:     "Abs",
		FuncType: modType.Exports["Abs"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Abs expects 1 argument, got %d", len(args))
			}
			p, err := expectStringArg(args, 0, "Abs")
			if err != nil {
				return nil, err
			}
			abs, err := filepath.Abs(p)
			if err != nil {
				return ev.newErrorValue(err.Error()), nil
			}
			return StringValue(abs), nil
		},
	}

	exports["Rel"] = &BuiltinFunc{
		Name:     "Rel",
		FuncType: modType.Exports["Rel"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("Rel expects 2 arguments, got %d", len(args))
			}
			base, err := expectStringArg(args, 0, "Rel")
			if err != nil {
				return nil, err
			}
			target, err := expectStringArg(args, 1, "Rel")
			if err != nil {
				return nil, err
			}
			rel, err := filepath.Rel(base, target)
			if err != nil {
				return ev.newErrorValue(err.Error()), nil
			}
			return StringValue(rel), nil
		},
	}

	ev.builtinsEnv.RegisterModule(&ModuleValue{
		Name:    "path",
		Exports: exports,
	})
}
