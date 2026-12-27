package exec

import (
	"context"
	"fmt"

	"github.com/koct9i/jel/types"
)

// Op uses the operator spelling from the Jel AST.
type Op = string

const (
	OpAdd = "+"
	OpSub = "-"
	OpMul = "*"
	OpDiv = "/"
	OpMod = "%"
	OpEq  = "="
	OpNe  = "!="
	OpLt  = "<"
	OpLe  = "<="
	OpGt  = ">"
	OpGe  = ">="
)

type Value = any

// Run holds evaluation-local state. Kernels never retain it or its inputs.
type Run struct {
	Context context.Context
}

type BinaryFunc func(*Run, Value, Value) (Value, error)

// Overload implements exactly one pair of Jel operand types.
type Overload struct {
	Left, Right, Result types.Type
	Eval                BinaryFunc
	Laws                Laws
}

// Kernel records the selected semantics. Lifted kernels retain the bound
// element operation. Treat a bound kernel and its children as immutable.
type Kernel struct {
	Op Op
	Overload
	Form     string
	Metrics  Metrics
	Child    *Kernel
	lifted   bool
	standard bool
	// General applications retain their ordered inputs and constraint results.
	Callable types.Type
	Args     []types.Type
	Children []*Kernel
	Route    []Input
	Call     CallFunc
}

// Eval reads each operand once before invoking the selected implementation.
func (k *Kernel) Eval(run *Run, x, y Value) (Value, error) {
	if k.Call != nil {
		if k.Callable.Kind() != types.KindOperator {
			return nil, fmt.Errorf("use Invoke with a %s value", k.Callable)
		}
		return k.Invoke(run, OperatorValue{ID: k.Op}, x, y)
	}
	if err := run.Context.Err(); err != nil {
		return nil, err
	}
	a, err := Read(run.Context, x)
	if err != nil {
		return nil, err
	}
	b, err := Read(run.Context, y)
	if err != nil {
		return nil, err
	}
	v, err := k.Overload.Eval(run, a, b)
	if err != nil {
		return nil, err
	}
	return v, nil
}

// BinaryE adapts a fallible native function. Go checks that the function
// agrees with the declarations of both operands and the result.
func BinaryE[A, B, R any](a types.Native[A], b types.Native[B], r types.Native[R], fn func(A, B) (R, error)) Overload {
	return Overload{Left: a.Type(), Right: b.Type(), Result: r.Type(), Eval: func(_ *Run, x, y Value) (Value, error) {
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

// Combine concatenates declarations without sharing their backing slices.
func Combine(groups ...[]Overload) []Overload {
	var out []Overload
	for _, group := range groups {
		out = append(out, group...)
	}
	return out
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
