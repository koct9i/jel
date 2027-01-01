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

func unary(operand, result types.Type, fn func(context.Context, any) (any, error)) lang.FuncValue {
	return callimpl.New(types.Signature([]types.Type{operand}, result), callimpl.Unary(fn))
}
func binary(left, right, result types.Type, fn func(context.Context, any, any) (any, error)) lang.FuncValue {
	return callimpl.New(types.Signature([]types.Type{left, right}, result), callimpl.Binary(fn))
}

// Lookup selects an immutable kernel using the builtin registry.
func Lookup(op lang.Op, args ...types.Type) (lang.FuncValue, error) {
	return Registry{}.Lookup(op, args...)
}

// Lookup binds eager, contextual, unary or short-circuit language operations.
func (r Registry) Lookup(op lang.Op, args ...types.Type) (lang.FuncValue, error) {
	if r.ops == nil {
		r = defaults
	}
	for _, t := range args {
		if err := t.Check(); err != nil {
			return lang.FuncValue{}, err
		}
	}
	if len(args) == 1 && (op == lang.OpSub || op == lang.OpNot) {
		return lookupUnary(op, args[0])
	}
	if len(args) == 2 {
		switch op {
		case lang.OpAnd, lang.OpOr:
			return lookupLogical(op, args[0], args[1])
		case lang.OpFilter, lang.OpProject:
			return lookupTransform(op, args[0], args[1])
		}
	}
	k, err := r.Resolve(op, args...)
	if err != nil {
		return lang.FuncValue{}, err
	}
	return k.View(lang.OperatorValue{Op: k.Op}, types.Signature(args, k.Result)), nil
}

func lookupUnary(op lang.Op, operand types.Type) (lang.FuncValue, error) {
	item, list := collection.ListOperand(operand)
	apply, ok := scalar.Unary(op, item.Kind())
	if !ok {
		return lang.FuncValue{}, fmt.Errorf("unsupported %s %s", operatorLabel(op), operand)
	}
	if list {
		result := types.ListOf(item)
		return unary(operand, result, func(ctx context.Context, src any) (any, error) { return collection.MapList(ctx, src, result, apply) }), nil
	}
	return unary(operand, item, func(_ context.Context, x any) (any, error) { return apply(x) }), nil
}
