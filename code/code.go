// Package code owns intrinsic registration, signature binding and executable
// expression emission. Its subpackages implement the kernels consumed by exec.
package code

import (
	"fmt"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// BinaryE adapts a fallible native function. Go checks that the function
// agrees with the declarations of both operands and the result.
func BinaryE[A, B, R any](a types.Native[A], b types.Native[B], r types.Native[R], fn func(A, B) (R, error)) Overload {
	return Overload{Left: a.Type(), Right: b.Type(), Result: r.Type(), Eval: func(_ *lang.Run, x, y lang.Value) (lang.Value, error) {
		left, okL := x.(A)
		right, okR := y.(B)
		if !okL || !okR {
			return nil, fmt.Errorf("unexpected operand representations %T and %T", x, y)
		}
		v, err := fn(left, right)
		if err != nil {
			return nil, err
		}
		return v, nil
	}}
}

// Binary adapts an infallible native function.
func Binary[A, B, R any](a types.Native[A], b types.Native[B], r types.Native[R], fn func(A, B) R) Overload {
	return BinaryE(a, b, r, func(x A, y B) (R, error) { return fn(x, y), nil })
}

// Arithmetic expands the four ordered Int and Float pairs. Only mixed
// arithmetic promotes the Int operand to Float.
func Arithmetic(i func(int64, int64) int64, f func(float64, float64) float64) []Overload {
	return ArithmeticE(
		func(x, y int64) (int64, error) { return i(x, y), nil },
		func(x, y float64) (float64, error) { return f(x, y), nil },
	)
}

// ArithmeticE is the checked form of Arithmetic.
func ArithmeticE(i func(int64, int64) (int64, error), f func(float64, float64) (float64, error)) []Overload {
	integer, floating := types.IntNative, types.FloatNative
	return []Overload{
		BinaryE(integer, integer, integer, i),
		BinaryE(floating, floating, floating, f),
		BinaryE(integer, floating, floating, func(x int64, y float64) (float64, error) { return f(float64(x), y) }),
		BinaryE(floating, integer, floating, func(x float64, y int64) (float64, error) { return f(x, float64(y)) }),
	}
}

// ScaleE declares both operand orders for symmetric scaling.
func ScaleE[T, S any](t types.Native[T], s types.Native[S], fn func(T, S) (T, error)) []Overload {
	return []Overload{
		BinaryE(t, s, t, fn),
		BinaryE(s, t, t, func(y S, x T) (T, error) { return fn(x, y) }),
	}
}

func Scale[T, S any](t types.Native[T], s types.Native[S], fn func(T, S) T) []Overload {
	return ScaleE(t, s, func(x T, y S) (T, error) { return fn(x, y), nil })
}

// Diagnostics prefer a source spelling when the operator has one.
func operatorLabel(op lang.Op) string {
	if op.Source() != "" {
		return op.Source()
	}
	return op.Name()
}
