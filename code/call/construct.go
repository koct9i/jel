package call

import (
	"fmt"
	"slices"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// BindIntrinsic binds composition constructors at a checked complete signature.
func BindIntrinsic(name string, signature *types.FuncType) (lang.Intrinsic, bool, error) {
	switch name {
	case "jel.at.v1", "jel.bind.v1", "jel.code.operator.v1", "jel.code.checked.v1":
	default:
		return lang.Intrinsic{}, false, nil
	}
	output, ok := signature.Result().(*types.FuncType)
	if !ok {
		return lang.Intrinsic{}, false, fmt.Errorf("constructor %s must return a function", name)
	}
	params := signature.Parameters()
	constructor := func(apply lang.CallFunc) (lang.Intrinsic, bool, error) {
		return lang.Intrinsic{Name: name, Factory: true, Func: lang.FuncValue{Signature: signature, Apply: apply}}, true, nil
	}
	if name == "jel.at.v1" {
		if len(params) != 2 || !params[0].Equal(types.StrType) || !params[1].Equal(output) {
			return lang.Intrinsic{}, false, fmt.Errorf("invalid location constructor signature %s", signature)
		}
		return constructor(func(_ *lang.Run, _ any, args []any) (any, error) {
			return args[1].(lang.FuncValue).At(args[0].(string)), nil
		})
	}
	if name == "jel.bind.v1" {
		if len(params) != 2 {
			return lang.Intrinsic{}, false, fmt.Errorf("invalid binding constructor signature %s", signature)
		}
		kernel, ok := params[0].(*types.FuncType)
		if !ok || !slices.EqualFunc(kernel.Parameters(), append([]types.Type{params[1]}, output.Parameters()...), types.Type.Equal) || !kernel.Result().AssignableTo(output.Result()) {
			return lang.Intrinsic{}, false, fmt.Errorf("invalid binding constructor signature %s", signature)
		}
		return constructor(func(_ *lang.Run, _ any, args []any) (any, error) {
			fn := args[0].(lang.FuncValue)
			target := args[1]
			return lang.FuncValue{Signature: output, Apply: func(run *lang.Run, _ any, values []any) (any, error) {
				return fn.Apply(run, fn, append([]any{target}, values...))
			}}.Named(fn.IntrinsicName()), nil
		})
	}
	full := output.Parameters()
	if len(full) == 0 {
		return lang.Intrinsic{}, false, fmt.Errorf("kernel %s requires a callable", name)
	}
	if name == "jel.code.operator.v1" {
		if len(params) != 1 {
			return lang.Intrinsic{}, false, fmt.Errorf("invalid operator constructor %s", signature)
		}
		child, ok := params[0].(*types.FuncType)
		if !ok || full[0].Kind() != types.KindOperator || !slices.EqualFunc(full[1:], child.Parameters(), types.Type.Equal) || !output.Result().Equal(child.Result()) {
			return lang.Intrinsic{}, false, fmt.Errorf("invalid operator constructor %s", signature)
		}
		return constructor(func(_ *lang.Run, _ any, args []any) (any, error) {
			fn := args[0].(lang.FuncValue)
			return lang.FuncValue{Signature: output, Apply: func(run *lang.Run, _ any, values []any) (any, error) {
				return fn.Apply(run, fn, values[1:])
			}}.Named(fn.IntrinsicName()), nil
		})
	}
	if name == "jel.code.checked.v1" {
		if len(params) != 1 {
			return lang.Intrinsic{}, false, fmt.Errorf("invalid checked constructor %s", signature)
		}
		child, ok := params[0].(*types.FuncType)
		if !ok || !slices.EqualFunc(child.Parameters(), full, types.Type.Equal) {
			return lang.Intrinsic{}, false, fmt.Errorf("invalid checked constructor %s", signature)
		}
		return constructor(func(_ *lang.Run, _ any, args []any) (any, error) {
			fn := args[0].(lang.FuncValue)
			return lang.FuncValue{Signature: output, Apply: func(run *lang.Run, _ any, values []any) (any, error) {
				v, err := fn.Apply(run, fn, values)
				if err == nil {
					err = output.Result().Validate(v)
				}
				return v, err
			}}, nil
		})
	}
	return lang.Intrinsic{}, false, nil
}
