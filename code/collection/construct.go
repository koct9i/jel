package collection

import (
	"fmt"
	"slices"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// BindIntrinsic binds fused traversal constructors at a checked complete signature.
func BindIntrinsic(name string, signature *types.FuncType) (lang.Intrinsic, bool, error) {
	if name != "jel.code.ScaleShift.v1" && name != "jel.code.list.compare.v1" {
		return lang.Intrinsic{}, false, nil
	}
	output, ok := signature.Result().(*types.FuncType)
	if !ok {
		return lang.Intrinsic{}, false, fmt.Errorf("constructor %s must return a function", name)
	}
	params, full := signature.Parameters(), output.Parameters()
	constructor := func(apply lang.CallFunc) (lang.Intrinsic, bool, error) {
		return lang.Intrinsic{Name: name, Factory: true, Func: lang.FuncValue{Signature: signature, Apply: apply}}, true, nil
	}
	if len(params) != 3 || !params[2].Equal(types.StrType) || len(full) != 4 {
		return lang.Intrinsic{}, false, fmt.Errorf("invalid fusion constructor %s", signature)
	}
	for _, p := range params[:2] {
		fn, ok := p.(*types.FuncType)
		if !ok || len(fn.Parameters()) != 3 || fn.Parameters()[0].Kind() != types.KindOperator {
			return lang.Intrinsic{}, false, fmt.Errorf("fusion children must be binary kernel functions")
		}
	}
	first, second := params[0].(*types.FuncType), params[1].(*types.FuncType)
	a, b := first.Parameters(), second.Parameters()
	if name == "jel.code.ScaleShift.v1" {
		partial := func(op lang.Op) types.Type { return types.PartialOf(op, types.BlankType, types.IntType) }
		if !slices.EqualFunc(full, []types.Type{lang.OpMapEach, types.ListOf(types.FloatType), partial(lang.OpMul), partial(lang.OpAdd)}, types.Type.Equal) ||
			!slices.EqualFunc(a, []types.Type{lang.OpMul, types.FloatType, types.IntType}, types.Type.Equal) ||
			!slices.EqualFunc(b, []types.Type{lang.OpAdd, types.FloatType, types.IntType}, types.Type.Equal) ||
			!first.Result().Equal(types.FloatType) || !second.Result().Equal(types.FloatType) || !output.Result().Equal(full[1]) {
			return lang.Intrinsic{}, false, fmt.Errorf("invalid ScaleShift signature %s", signature)
		}
	} else if full[1].Kind() != types.KindList || !full[0].Equal(b[0]) || !full[1].Element().Equal(a[1]) ||
		!full[2].Equal(a[2]) || !full[3].Equal(b[2]) || !first.Result().Equal(b[1]) ||
		!second.Result().Equal(types.BoolType) || !output.Result().Equal(types.ListOf(types.BoolType)) {
		return lang.Intrinsic{}, false, fmt.Errorf("invalid list comparison signature %s", signature)
	}
	return constructor(func(_ *lang.Run, _ any, args []any) (any, error) {
		first, second := args[0].(lang.FuncValue), args[1].(lang.FuncValue)
		a, b := first.Signature.Parameters()[0].(*types.OperatorType), second.Signature.Parameters()[0].(*types.OperatorType)
		apply := func(run *lang.Run, _ any, values []any) (any, error) {
			values = values[1:]
			left, right := values[1], values[2]
			var firstTarget, secondTarget any = lang.OperatorValue{Op: a}, lang.OperatorValue{Op: b}
			if name == "jel.code.ScaleShift.v1" {
				mul, mok := left.(lang.PartialValue)
				add, aok := right.(lang.PartialValue)
				if !mok || !aok || len(mul.Captures) != 1 || len(add.Captures) != 1 {
					return nil, fmt.Errorf("expected two right partials")
				}
				left, right = mul.Captures[0], add.Captures[0]
				firstTarget, secondTarget = mul.Target, add.Target
			} else {
				var err error
				left, err = lang.Read(run.Context, left)
				if err != nil {
					return nil, err
				}
			}
			return MapList(run.Context, values[0], output.Result(), func(x any) (any, error) {
				v, err := first.Apply(run, first, []any{firstTarget, x, left})
				if err != nil {
					return nil, err
				}
				return second.Apply(run, second, []any{secondTarget, v, right})
			})
		}
		return lang.FuncValue{Signature: output, Apply: apply}.At(args[2].(string)), nil
	})
}
