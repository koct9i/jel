package exec

import (
	"fmt"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
	"slices"
	"strings"
)

func codeChildren(k *Code) []*Code {
	if k.Child != nil {
		return []*Code{k.Child}
	}
	return k.Children
}

func (c *Checker) rebuild(base *Code, children []*Code) (*Code, error) {
	var out *Code
	if build := c.builders[base]; build != nil {
		var err error
		out, err = build(children)
		if err != nil {
			return nil, err
		}
	} else {
		if len(children) != 0 {
			return nil, fmt.Errorf("%s has no kernel constructor", base.Form)
		}
		copy := *base
		out = &copy
	}
	if out == nil || !out.Result.Equal(base.Result) {
		return nil, fmt.Errorf("constructor changed the result of %s", base.Form)
	}
	out.Op, out.Callable, out.Args, out.intrinsic, out.factory = base.Op, base.Callable, slices.Clone(base.Args), base.intrinsic, base.factory
	return out, nil
}

// BindIntrinsic binds a named intrinsic family from its complete signature. Child
// implementations are ordinary functions, never hidden Code backlinks.
func (c *Checker) BindIntrinsic(name string, signature *types.FunctionType) (Intrinsic, bool, error) {
	if err := signature.Check(); err != nil {
		return Intrinsic{}, false, err
	}
	if name == "Cast" {
		return bindCast(signature)
	}
	if name == "TypeOf" {
		return bindTypeOf(signature)
	}
	if name == "TupleAt" {
		return bindTupleAt(signature)
	}
	if !strings.HasPrefix(name, "jel.code.") && name != "jel.bind.v1" && name != "jel.at.v1" {
		return Intrinsic{}, false, nil
	}
	output, ok := signature.Result().(*types.FunctionType)
	if !ok {
		return Intrinsic{}, false, fmt.Errorf("constructor %s must return a function", name)
	}
	params := signature.Parameters()
	constructor := func(apply CallFunc) (Intrinsic, bool, error) {
		return Intrinsic{Name: name, Factory: true, Function: FunctionValue{Signature: signature, Apply: apply}}, true, nil
	}
	if name == "jel.at.v1" {
		if len(params) != 2 || !params[0].Equal(types.StringType) || !params[1].Equal(output) {
			return Intrinsic{}, false, fmt.Errorf("invalid location constructor signature %s", signature)
		}
		return constructor(func(_ *Run, _ Value, args []Value) (Value, error) {
			return args[1].(FunctionValue).At(args[0].(string)), nil
		})
	}
	if name == "jel.bind.v1" {
		if len(params) != 2 {
			return Intrinsic{}, false, fmt.Errorf("invalid binding constructor signature %s", signature)
		}
		kernel, ok := params[0].(*types.FunctionType)
		if !ok || !slices.EqualFunc(kernel.Parameters(), append([]types.Type{params[1]}, output.Parameters()...), types.Type.Equal) || !kernel.Result().AssignableTo(output.Result()) {
			return Intrinsic{}, false, fmt.Errorf("invalid binding constructor signature %s", signature)
		}
		return constructor(func(_ *Run, _ Value, args []Value) (Value, error) {
			fn := args[0].(FunctionValue)
			target := args[1]
			return FunctionValue{Signature: output, Apply: func(run *Run, _ Value, values []Value) (Value, error) {
				return fn.Apply(run, fn, append([]Value{target}, values...))
			}}.Named(fn.IntrinsicName()), nil
		})
	}
	full := output.Parameters()
	if len(full) == 0 {
		return Intrinsic{}, false, fmt.Errorf("kernel %s requires a callable", name)
	}
	if name == "jel.code.operator.v1" {
		if len(params) != 1 {
			return Intrinsic{}, false, fmt.Errorf("invalid operator constructor %s", signature)
		}
		child, ok := params[0].(*types.FunctionType)
		if !ok || full[0].Kind() != types.KindOperator || !slices.EqualFunc(full[1:], child.Parameters(), types.Type.Equal) || !output.Result().Equal(child.Result()) {
			return Intrinsic{}, false, fmt.Errorf("invalid operator constructor %s", signature)
		}
		return constructor(func(_ *Run, _ Value, args []Value) (Value, error) {
			fn := args[0].(FunctionValue)
			return FunctionValue{Signature: output, Apply: func(run *Run, _ Value, values []Value) (Value, error) { return fn.Apply(run, fn, values[1:]) }}.Named(fn.IntrinsicName()), nil
		})
	}
	if name == "jel.code.checked.v1" {
		if len(params) != 1 {
			return Intrinsic{}, false, fmt.Errorf("invalid checked constructor %s", signature)
		}
		child, ok := params[0].(*types.FunctionType)
		if !ok || !slices.EqualFunc(child.Parameters(), full, types.Type.Equal) {
			return Intrinsic{}, false, fmt.Errorf("invalid checked constructor %s", signature)
		}
		return constructor(func(_ *Run, _ Value, args []Value) (Value, error) {
			fn := args[0].(FunctionValue)
			return FunctionValue{Signature: output, Apply: func(run *Run, _ Value, values []Value) (Value, error) {
				v, err := fn.Apply(run, fn, values)
				if err == nil {
					err = output.Result().Validate(v)
				}
				return v, err
			}}, nil
		})
	}
	if name == "jel.code.ScaleShift.v1" || name == "jel.code.array.compare.v1" {
		if len(params) != 3 || !params[2].Equal(types.StringType) || len(full) != 4 {
			return Intrinsic{}, false, fmt.Errorf("invalid fusion constructor %s", signature)
		}
		for _, p := range params[:2] {
			fn, ok := p.(*types.FunctionType)
			if !ok || len(fn.Parameters()) != 3 || fn.Parameters()[0].Kind() != types.KindOperator {
				return Intrinsic{}, false, fmt.Errorf("fusion children must be binary kernel functions")
			}
		}
		first, second := params[0].(*types.FunctionType), params[1].(*types.FunctionType)
		a, b := first.Parameters(), second.Parameters()
		if name == "jel.code.ScaleShift.v1" {
			partial := func(op Op) types.Type { return types.PartialOf(op, types.BlankType, types.IntType) }
			if !slices.EqualFunc(full, []types.Type{OpMapEach, types.ArrayOf(types.FloatType), partial(OpMul), partial(OpAdd)}, types.Type.Equal) ||
				!slices.EqualFunc(a, []types.Type{OpMul, types.FloatType, types.IntType}, types.Type.Equal) ||
				!slices.EqualFunc(b, []types.Type{OpAdd, types.FloatType, types.IntType}, types.Type.Equal) ||
				!first.Result().Equal(types.FloatType) || !second.Result().Equal(types.FloatType) || !output.Result().Equal(full[1]) {
				return Intrinsic{}, false, fmt.Errorf("invalid ScaleShift signature %s", signature)
			}
		} else if full[1].Kind() != types.KindArray || !full[0].Equal(b[0]) || !full[1].Element().Equal(a[1]) ||
			!full[2].Equal(a[2]) || !full[3].Equal(b[2]) || !first.Result().Equal(b[1]) ||
			!second.Result().Equal(types.BoolType) || !output.Result().Equal(types.ArrayOf(types.BoolType)) {
			return Intrinsic{}, false, fmt.Errorf("invalid array comparison signature %s", signature)
		}
		return constructor(func(_ *Run, _ Value, args []Value) (Value, error) {
			first, second := args[0].(FunctionValue), args[1].(FunctionValue)
			a, b := first.Signature.Parameters()[0].(*types.OperatorType), second.Signature.Parameters()[0].(*types.OperatorType)
			apply := func(run *Run, _ Value, values []Value) (Value, error) {
				values = values[1:]
				left, right := values[1], values[2]
				var firstTarget, secondTarget Value = OperatorValue{Op: a}, OperatorValue{Op: b}
				if name == "jel.code.ScaleShift.v1" {
					mul, mok := left.(PartialValue)
					add, aok := right.(PartialValue)
					if !mok || !aok || len(mul.Captures) != 1 || len(add.Captures) != 1 {
						return nil, fmt.Errorf("expected two right partials")
					}
					left, right = mul.Captures[0], add.Captures[0]
					firstTarget, secondTarget = mul.Target, add.Target
				} else {
					var err error
					left, err = Read(run.Context, left)
					if err != nil {
						return nil, err
					}
				}
				return mapArray(run.Context, values[0], output.Result(), func(x Value) (Value, error) {
					v, err := first.Apply(run, first, []Value{firstTarget, x, left})
					if err != nil {
						return nil, err
					}
					return second.Apply(run, second, []Value{secondTarget, v, right})
				})
			}
			return FunctionValue{Signature: output, Apply: apply}.At(args[2].(string)), nil
		})
	}
	if full[0].Kind() == types.KindUnit {
		return c.executorConstructor(name, signature, output)
	}
	base, err := c.Resolve(full[0], full[1:]...)
	if err != nil {
		return Intrinsic{}, false, err
	}
	var chosen *Code
	for _, k := range c.Candidates(base) {
		if k.factory && k.intrinsic == name {
			chosen = k
			break
		}
	}
	if chosen == nil {
		return Intrinsic{}, false, nil
	}
	children := codeChildren(chosen)
	if len(params) != len(children) || !chosen.FunctionType().Equal(output) {
		return Intrinsic{}, false, fmt.Errorf("invalid constructor signature %s", signature)
	}
	for i, child := range children {
		if !params[i].Equal(child.FunctionType()) {
			return Intrinsic{}, false, fmt.Errorf("invalid child signature for %s", name)
		}
	}
	return constructor(func(_ *Run, _ Value, args []Value) (Value, error) {
		children := make([]*Code, len(args))
		for i, arg := range args {
			fn, ok := arg.(FunctionValue)
			if !ok {
				return nil, fmt.Errorf("expected child function")
			}
			children[i] = functionBinding(fn)
		}
		k, err := c.rebuild(chosen, children)
		if err != nil {
			return nil, err
		}
		return k.Function(), nil
	})
}

// functionBinding is a temporary adapter for native registration builders.
// The function owns its implementation; it cannot reveal a Code tree.
func functionBinding(fn FunctionValue) *Code {
	full := fn.Signature.Parameters()
	return &Code{Callable: full[0], Op: operatorType(full[0]), Args: slices.Clone(full[1:]), Overload: Overload{Result: fn.Signature.Result()}, Call: func(run *Run, target Value, args []Value) (Value, error) {
		return fn.Apply(run, fn, append([]Value{target}, args...))
	}}
}
func (c *Checker) executorConstructor(name string, signature, output *types.FunctionType) (Intrinsic, bool, error) {
	params, full := signature.Parameters(), output.Parameters()
	form := strings.TrimSuffix(strings.TrimPrefix(name, "jel.code."), ".v1")
	op, _ := lang.LookupSource(form)
	if form == "field" {
		op = lang.OpField
	}
	if form != "field" && form != "-" && form != "not" && form != "and" && form != "or" && form != "[]" && form != ".()" {
		return Intrinsic{}, false, nil
	}
	want := 0
	if form == "field" {
		want = 1
	}
	if len(params) != want || want == 1 && !params[0].Equal(types.StringType) {
		return Intrinsic{}, false, fmt.Errorf("invalid executor constructor %s", signature)
	}
	if len(full) < 2 {
		return Intrinsic{}, false, fmt.Errorf("missing executor operands")
	}
	lookup := func(field string) (*Executor, error) {
		if form == "field" {
			if len(full) != 2 {
				return nil, fmt.Errorf("field requires one operand")
			}
			return c.LookupField(full[1], field)
		}
		args := slices.Clone(full[1:])
		if form == "and" || form == "or" || form == "[]" || form == ".()" {
			if len(args) != 2 {
				return nil, fmt.Errorf("deferred operation requires two operands")
			}
			body, ok := args[1].(*types.FunctionType)
			if !ok {
				return nil, fmt.Errorf("deferred body must be a function")
			}
			if form == "and" || form == "or" {
				if len(body.Parameters()) != 0 {
					return nil, fmt.Errorf("logical body must have no parameters")
				}
			} else {
				item, ok := lang.ItemType(args[0])
				if !ok || len(body.Parameters()) != 1 || !item.Equal(body.Parameters()[0]) {
					return nil, fmt.Errorf("invalid collection body signature")
				}
			}
			args[1] = body.Result()
		}
		return c.Lookup(op, args...)
	}
	if want == 0 {
		impl, err := lookup("")
		if err != nil {
			return Intrinsic{}, false, err
		}
		if !impl.Type().Equal(output.Result()) {
			return Intrinsic{}, false, fmt.Errorf("executor result mismatch")
		}
	}
	fn := FunctionValue{Signature: signature, Apply: func(_ *Run, _ Value, values []Value) (Value, error) {
		field := ""
		if want == 1 {
			field = values[0].(string)
		}
		impl, err := lookup(field)
		if err != nil {
			return nil, err
		}
		if !impl.Type().Equal(output.Result()) {
			return nil, fmt.Errorf("executor result mismatch")
		}
		apply := func(run *Run, _ Value, args []Value) (Value, error) {
			if form == "and" || form == "or" {
				body := args[1].(FunctionValue)
				return impl.EvalRun(run, args[0], func() (any, error) { return body.Apply(run, body, nil) })
			}
			if form == "[]" || form == ".()" {
				body := args[1].(FunctionValue)
				return impl.EvalRun(run, args[0], func(value any) (any, error) { return body.Apply(run, body, []Value{value}) })
			}
			return impl.EvalRun(run, args...)
		}
		return FunctionValue{Signature: output, Apply: func(run *Run, _ Value, values []Value) (Value, error) { return apply(run, nil, values[1:]) }}, nil
	}}
	return Intrinsic{Name: name, Factory: true, Function: fn}, true, nil
}
