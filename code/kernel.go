package code

import (
	"context"
	"fmt"

	callimpl "github.com/koct9i/jel/code/call"
	"github.com/koct9i/jel/code/collection"
	"github.com/koct9i/jel/code/scalar"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// Kernel is an immutable registry binding, ready for an execution engine.
// Func exposes its implementation; Code returns optional native inspection data.
type Kernel struct {
	native *Code
	fn     FuncValue
}

func (k *Kernel) Type() types.Type { return k.fn.Signature.Result() }
func (k *Kernel) Func() FuncValue  { return k.fn }
func (k *Kernel) Code() *Code      { return k.native.Clone() }

func unary(operand, result types.Type, fn func(context.Context, any) (any, error)) *Kernel {
	return &Kernel{fn: callimpl.New(types.Signature([]types.Type{operand}, result), callimpl.Unary(fn))}
}
func binary(left, right, result types.Type, fn func(context.Context, any, any) (any, error)) *Kernel {
	return &Kernel{fn: callimpl.New(types.Signature([]types.Type{left, right}, result), callimpl.Binary(fn))}
}

// Lookup selects an immutable kernel using the builtin registry.
func Lookup(op Op, args ...types.Type) (*Kernel, error) { return Registry{}.Lookup(op, args...) }

// Lookup binds eager, contextual, unary or short-circuit language operations.
func (r Registry) Lookup(op Op, args ...types.Type) (*Kernel, error) {
	if r.ops == nil {
		r = defaults
	}
	for _, t := range args {
		if err := t.Check(); err != nil {
			return nil, err
		}
	}
	switch len(args) {
	case 1:
		return lookupUnary(op, args[0])
	case 2:
		switch op {
		case lang.OpAnd, lang.OpOr:
			return lookupLogical(op, args[0], args[1])
		case lang.OpFilter, lang.OpProject:
			return lookupTransform(op, args[0], args[1])
		default:
			k, err := r.Resolve(op, args...)
			if err != nil {
				return nil, err
			}
			fn := callimpl.New(types.Signature(args, k.Result), func(run *Run, values []any) (any, error) { return k.Invoke(run, OperatorValue{Op: k.Op}, values...) })
			return &Kernel{native: k, fn: fn}, nil
		}
	default:
		return nil, fmt.Errorf("unsupported %s with %d operands", operatorLabel(op), len(args))
	}
}

func lookupUnary(op Op, operand types.Type) (*Kernel, error) {
	item, list := collection.ListOperand(operand)
	if list && item.Equal(types.NeverType) {
		switch op {
		case OpSub:
			item = types.IntType
		case lang.OpNot:
			item = types.BoolType
		}
	}
	apply, ok := scalar.Unary(op, item.Kind())
	if !ok {
		return nil, fmt.Errorf("unsupported %s %s", operatorLabel(op), operand)
	}
	if list {
		result := types.ListOf(item)
		return unary(operand, result, func(ctx context.Context, src any) (any, error) { return collection.MapList(ctx, src, result, apply) }), nil
	}
	return unary(operand, item, func(_ context.Context, x any) (any, error) { return apply(x) }), nil
}
