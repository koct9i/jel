package ast

import (
	"context"
	"fmt"
	"math"
)

type binaryFunc func(Value, Value) (Value, error)

func adapt[A, B, R any](fn func(A, B) R) binaryFunc {
	return func(x, y Value) (Value, error) {
		a, okA := x.(A)
		b, okB := y.(B)
		if !okA || !okB {
			return nil, fmt.Errorf("unexpected operand representations %T and %T", x, y)
		}
		return fn(a, b), nil
	}
}

func (n *Binary) resolve(s scope) (Expr, error) {
	pair, err := n.Pair.Map(func(e Expr) (Expr, error) { return resolve(e, s) })
	return at(n.origin, &Binary{Op: n.Op, Pair: pair}), err
}

func (n *Binary) check() (Type, error) {
	args, err := n.Pair.Map(check)
	if err != nil {
		return InvalidType, err
	}
	switch {
	case n.Op == ">=" && args.Left.Equal(IntType) && args.Right.Equal(IntType):
		n.impl = adapt(func(a, b int64) bool { return a >= b })
	case n.Op == ">=" && args.Left.Equal(StringType) && args.Right.Equal(StringType):
		n.impl = adapt(func(a, b string) bool { return a >= b })
	default:
		return InvalidType, fmt.Errorf("%s: unsupported %s %s %s", n.origin, args.Left, n.Op, args.Right)
	}
	return BoolType, nil
}

func (n *Binary) eval(ctx context.Context, f *frame) (Value, error) {
	args, err := n.Pair.Map(func(e Expr) (Value, error) { return evaluate(ctx, e, f) })
	if err != nil {
		return nil, err
	}
	value, err := n.impl(args.Left, args.Right)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", n.origin, err)
	}
	return value, nil
}

func (n *Logical) resolve(s scope) (Expr, error) {
	pair, err := n.Pair.Map(func(e Expr) (Expr, error) { return resolve(e, s) })
	return at(n.origin, &Logical{Op: n.Op, Pair: pair}), err
}

func (n *Logical) check() (Type, error) {
	args, err := n.Pair.Map(check)
	if err != nil {
		return InvalidType, err
	}
	if !args.Left.Equal(BoolType) || !args.Right.Equal(BoolType) {
		return InvalidType, fmt.Errorf("%s: %s requires Bool operands, got %s and %s", n.origin, n.Op, args.Left, args.Right)
	}
	return BoolType, nil
}

func (n *Logical) eval(ctx context.Context, f *frame) (Value, error) {
	left, err := evaluate(ctx, n.Left, f)
	if err != nil {
		return nil, err
	}
	b, ok := left.(bool)
	if !ok {
		return nil, fmt.Errorf("%s: expected Bool, got %T", n.origin, left)
	}
	if (n.Op == "@and" && !b) || (n.Op == "@or" && b) {
		return b, nil
	}
	return evaluate(ctx, n.Right, f)
}

func (n *Unary) resolve(s scope) (Expr, error) {
	x, err := resolve(n.Operand, s)
	return at(n.origin, &Unary{Op: n.Op, Operand: x}), err
}

func (n *Unary) check() (Type, error) {
	t, err := check(n.Operand)
	if err != nil {
		return InvalidType, err
	}
	if n.Op == "@not" && t.Equal(BoolType) || n.Op == "-" && t.Equal(IntType) {
		return t, nil
	}
	return InvalidType, fmt.Errorf("%s: unsupported %s %s", n.origin, n.Op, t)
}

func (n *Unary) eval(ctx context.Context, f *frame) (Value, error) {
	x, err := evaluate(ctx, n.Operand, f)
	if err != nil {
		return nil, err
	}
	if n.Op == "@not" {
		if b, ok := x.(bool); ok {
			return !b, nil
		}
	} else if v, ok := x.(int64); ok {
		if v == math.MinInt64 {
			return nil, fmt.Errorf("%s: integer negation overflows Int", n.origin)
		}
		return -v, nil
	}
	return nil, fmt.Errorf("%s: unexpected representation %T for %s", n.origin, x, n.Op)
}
