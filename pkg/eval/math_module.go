package eval

import (
	"fmt"
	"math"

	"les/pkg/types"
)

// initMathModule registers the built-in math module.
func (ev *Evaluator) initMathModule() {
	modType := types.NewBuiltinModuleType("math")
	exports := make(map[string]Value)

	exports["Pi"] = FloatValue(math.Pi)
	exports["E"] = FloatValue(math.E)

	expectFloat := func(args []Value, idx int, fnName string) (float64, error) {
		v := Force(args[idx])
		fv, ok := v.(FloatValue)
		if !ok {
			return 0, fmt.Errorf("%s expects Float, got %s", fnName, typeNameOf(v))
		}
		return float64(fv), nil
	}

	unaryFloatFn := func(name string, fn func(float64) float64) *BuiltinFunc {
		return &BuiltinFunc{
			Name:     name,
			FuncType: modType.Exports[name].(*types.FuncType),
			Fn: func(args []Value) (Value, error) {
				if len(args) != 1 {
					return nil, fmt.Errorf("%s expects 1 argument, got %d", name, len(args))
				}
				x, err := expectFloat(args, 0, name)
				if err != nil {
					return nil, err
				}
				return FloatValue(fn(x)), nil
			},
		}
	}

	binaryFloatFn := func(name string, fn func(float64, float64) float64) *BuiltinFunc {
		return &BuiltinFunc{
			Name:     name,
			FuncType: modType.Exports[name].(*types.FuncType),
			Fn: func(args []Value) (Value, error) {
				if len(args) != 2 {
					return nil, fmt.Errorf("%s expects 2 arguments, got %d", name, len(args))
				}
				x, err := expectFloat(args, 0, name)
				if err != nil {
					return nil, err
				}
				y, err := expectFloat(args, 1, name)
				if err != nil {
					return nil, err
				}
				return FloatValue(fn(x, y)), nil
			},
		}
	}

	exports["NaN"] = &BuiltinFunc{
		Name:     "NaN",
		FuncType: modType.Exports["NaN"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 0 {
				return nil, fmt.Errorf("NaN expects 0 arguments, got %d", len(args))
			}
			return FloatValue(math.NaN()), nil
		},
	}

	exports["Inf"] = &BuiltinFunc{
		Name:     "Inf",
		FuncType: modType.Exports["Inf"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) > 1 {
				return nil, fmt.Errorf("Inf expects 0 or 1 argument, got %d", len(args))
			}
			sign := 1
			if len(args) == 1 {
				v := Force(args[0])
				iv, ok := v.(IntValue)
				if !ok {
					return nil, fmt.Errorf("Inf sign must be Int, got %s", typeNameOf(v))
				}
				if iv.Cmp(NewIntValue(0)) < 0 {
					sign = -1
				}
			}
			return FloatValue(math.Inf(sign)), nil
		},
	}

	exports["IsNaN"] = &BuiltinFunc{
		Name:     "IsNaN",
		FuncType: modType.Exports["IsNaN"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("IsNaN expects 1 argument, got %d", len(args))
			}
			x, err := expectFloat(args, 0, "IsNaN")
			if err != nil {
				return nil, err
			}
			return BoolValue(math.IsNaN(x)), nil
		},
	}

	exports["IsInf"] = &BuiltinFunc{
		Name:     "IsInf",
		FuncType: modType.Exports["IsInf"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) < 1 || len(args) > 2 {
				return nil, fmt.Errorf("IsInf expects 1 or 2 arguments, got %d", len(args))
			}
			x, err := expectFloat(args, 0, "IsInf")
			if err != nil {
				return nil, err
			}
			sign := 0
			if len(args) == 2 {
				v := Force(args[1])
				iv, ok := v.(IntValue)
				if !ok {
					return nil, fmt.Errorf("IsInf sign must be Int, got %s", typeNameOf(v))
				}
				cmp := iv.Cmp(NewIntValue(0))
				if cmp > 0 {
					sign = 1
				} else if cmp < 0 {
					sign = -1
				}
			}
			return BoolValue(math.IsInf(x, sign)), nil
		},
	}

	exports["IsFinite"] = &BuiltinFunc{
		Name:     "IsFinite",
		FuncType: modType.Exports["IsFinite"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("IsFinite expects 1 argument, got %d", len(args))
			}
			x, err := expectFloat(args, 0, "IsFinite")
			if err != nil {
				return nil, err
			}
			return BoolValue(!math.IsNaN(x) && !math.IsInf(x, 0)), nil
		},
	}

	exports["Abs"] = &BuiltinFunc{
		Name:     "Abs",
		FuncType: modType.Exports["Abs"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Abs expects 1 argument, got %d", len(args))
			}
			v := Force(args[0])
			switch x := v.(type) {
			case IntValue:
				return x.Abs(), nil
			case FloatValue:
				return x.Abs(), nil
			default:
				return nil, fmt.Errorf("Abs expects Int or Float, got %s", typeNameOf(v))
			}
		},
	}

	minMax := func(name string, isMax bool) *BuiltinFunc {
		return &BuiltinFunc{
			Name:     name,
			FuncType: modType.Exports[name].(*types.FuncType),
			Fn: func(args []Value) (Value, error) {
				if len(args) != 2 {
					return nil, fmt.Errorf("%s expects 2 arguments, got %d", name, len(args))
				}
				a, b := Force(args[0]), Force(args[1])
				switch av := a.(type) {
				case IntValue:
					bv, ok := b.(IntValue)
					if !ok {
						return nil, fmt.Errorf("%s expects both arguments to be Int or both Float, got Int and %s", name, typeNameOf(b))
					}
					cmp := av.Cmp(bv)
					if (isMax && cmp >= 0) || (!isMax && cmp <= 0) {
						return av, nil
					}
					return bv, nil
				case FloatValue:
					bv, ok := b.(FloatValue)
					if !ok {
						return nil, fmt.Errorf("%s expects both arguments to be Int or both Float, got Float and %s", name, typeNameOf(b))
					}
					if isMax {
						return FloatValue(math.Max(float64(av), float64(bv))), nil
					}
					return FloatValue(math.Min(float64(av), float64(bv))), nil
				default:
					return nil, fmt.Errorf("%s expects Int or Float, got %s", name, typeNameOf(a))
				}
			},
		}
	}
	exports["Min"] = minMax("Min", false)
	exports["Max"] = minMax("Max", true)

	for name, fn := range map[string]func(float64) float64{
		"Floor": math.Floor,
		"Ceil":  math.Ceil,
		"Round": math.Round,
		"Trunc": math.Trunc,
		"Sqrt":  math.Sqrt,
		"Cbrt":  math.Cbrt,
		"Exp":   math.Exp,
		"Log":   math.Log,
		"Log10": math.Log10,
		"Log2":  math.Log2,
		"Sin":   math.Sin,
		"Cos":   math.Cos,
		"Tan":   math.Tan,
		"Asin":  math.Asin,
		"Acos":  math.Acos,
		"Atan":  math.Atan,
	} {
		exports[name] = unaryFloatFn(name, fn)
	}

	for name, fn := range map[string]func(float64, float64) float64{
		"Pow":   math.Pow,
		"Atan2": math.Atan2,
		"Hypot": math.Hypot,
		"Mod":   math.Mod,
	} {
		exports[name] = binaryFloatFn(name, fn)
	}

	ev.builtinsEnv.RegisterModule(&ModuleValue{
		Name:    "math",
		Exports: exports,
	})
}
