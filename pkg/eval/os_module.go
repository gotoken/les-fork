package eval

import (
	"fmt"
	"os"

	"les/pkg/types"
)

// initOSModule registers the built-in os module.
func (ev *Evaluator) initOSModule() {
	osModType := types.NewBuiltinModuleType("os")
	osExports := make(map[string]Value)

	osExports["Getpid"] = &BuiltinFunc{
		Name:     "Getpid",
		FuncType: osModType.Exports["Getpid"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 0 {
				return nil, fmt.Errorf("Getpid expects 0 arguments, got %d", len(args))
			}
			return NewIntValue(int64(os.Getpid())), nil
		},
	}

	osExports["Getenv"] = &BuiltinFunc{
		Name:     "Getenv",
		FuncType: osModType.Exports["Getenv"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Getenv expects 1 argument, got %d", len(args))
			}
			forced := Force(args[0])
			sv, ok := forced.(StringValue)
			if !ok {
				return nil, fmt.Errorf("Getenv expects String, got %s", typeNameOf(forced))
			}
			if val, exists := os.LookupEnv(string(sv)); exists {
				return StringValue(val), nil
			}
			return NilValue{}, nil
		},
	}

	osExports["Setenv"] = &BuiltinFunc{
		Name:     "Setenv",
		FuncType: osModType.Exports["Setenv"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("Setenv expects 2 arguments, got %d", len(args))
			}
			key, err := expectStringArg(args, 0, "Setenv")
			if err != nil {
				return nil, err
			}
			val, err := expectStringArg(args, 1, "Setenv")
			if err != nil {
				return nil, err
			}
			if err := os.Setenv(key, val); err != nil {
				return ev.newErrorValue(err.Error()), nil
			}
			return &TupleValue{Elements: []Value{}}, nil
		},
	}

	osExports["Unsetenv"] = &BuiltinFunc{
		Name:     "Unsetenv",
		FuncType: osModType.Exports["Unsetenv"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Unsetenv expects 1 argument, got %d", len(args))
			}
			key, err := expectStringArg(args, 0, "Unsetenv")
			if err != nil {
				return nil, err
			}
			if err := os.Unsetenv(key); err != nil {
				return ev.newErrorValue(err.Error()), nil
			}
			return &TupleValue{Elements: []Value{}}, nil
		},
	}

	osExports["Getwd"] = &BuiltinFunc{
		Name:     "Getwd",
		FuncType: osModType.Exports["Getwd"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 0 {
				return nil, fmt.Errorf("Getwd expects 0 arguments, got %d", len(args))
			}
			wd, err := os.Getwd()
			if err != nil {
				return ev.newErrorValue(err.Error()), nil
			}
			return StringValue(wd), nil
		},
	}

	osExports["Chdir"] = &BuiltinFunc{
		Name:     "Chdir",
		FuncType: osModType.Exports["Chdir"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Chdir expects 1 argument, got %d", len(args))
			}
			dir, err := expectStringArg(args, 0, "Chdir")
			if err != nil {
				return nil, err
			}
			if err := os.Chdir(dir); err != nil {
				return ev.newErrorValue(err.Error()), nil
			}
			return &TupleValue{Elements: []Value{}}, nil
		},
	}

	osExports["TempDir"] = &BuiltinFunc{
		Name:     "TempDir",
		FuncType: osModType.Exports["TempDir"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 0 {
				return nil, fmt.Errorf("TempDir expects 0 arguments, got %d", len(args))
			}
			return StringValue(os.TempDir()), nil
		},
	}

	ev.builtinsEnv.RegisterModule(&ModuleValue{
		Name:    "os",
		Exports: osExports,
	})
}
