package exec

import (
	"context"
	"fmt"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

type (
	Op            = lang.Op
	Value         = lang.Value
	Run           = lang.Run
	BinaryFunc    = lang.BinaryFunc
	CallFunc      = lang.CallFunc
	Overload      = lang.Overload
	Code          = lang.Code
	OperatorValue = lang.OperatorValue
	FunctionValue = lang.FunctionValue
	PartialValue  = lang.PartialValue
	Input         = lang.Input
	Laws          = lang.Laws
	Truth         = lang.Truth
	Metrics       = lang.Metrics
	Pattern       = lang.Pattern
	Bindings      = lang.Bindings
	Provider      = lang.Provider
	CallProvider  = lang.CallProvider
)

const (
	OpAdd       = lang.OpAdd
	OpSub       = lang.OpSub
	OpMul       = lang.OpMul
	OpDiv       = lang.OpDiv
	OpMod       = lang.OpMod
	OpEq        = lang.OpEq
	OpNe        = lang.OpNe
	OpLt        = lang.OpLt
	OpLe        = lang.OpLe
	OpGt        = lang.OpGt
	OpGe        = lang.OpGe
	OpMapEach   = lang.OpMapEach
	OpReduce    = lang.OpReduce
	OpLookup    = lang.OpLookup
	OpZipWith   = lang.OpZipWith
	OpTypeOf    = lang.OpTypeOf
	OpDescribe  = lang.OpDescribe
	OpSignature = lang.OpSignature
	Unknown     = lang.Unknown
	Proven      = lang.Proven
	Disproven   = lang.Disproven
)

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

func Exact(t types.Type) Pattern                       { return lang.Exact(t) }
func OperatorPattern(id Op) Pattern                    { return lang.OperatorPattern(id) }
func Var(name string) Pattern                          { return lang.Var(name) }
func Any() Pattern                                     { return lang.Any() }
func Blank() Pattern                                   { return lang.Blank() }
func Args(args ...Pattern) []Pattern                   { return lang.Args(args...) }
func Array(t Pattern) Pattern                          { return lang.Array(t) }
func Map(k, v Pattern) Pattern                         { return lang.Map(k, v) }
func Function(a, r Pattern) Pattern                    { return lang.Function(a, r) }
func Tuple(items ...Pattern) Pattern                   { return lang.Tuple(items...) }
func Option(t Pattern) Pattern                         { return lang.Option(t) }
func Partial(target Pattern, slots ...Pattern) Pattern { return lang.Partial(target, slots...) }
func Read(ctx context.Context, v Value) (Value, error) { return lang.Read(ctx, v) }
func ItemType(t types.Type) (types.Type, bool)         { return lang.ItemType(t) }
func Builtin(name string) (OperatorValue, bool)        { return lang.Builtin(name) }
func builtinArity(id Op) (int, bool)                   { return lang.BuiltinArity(id) }
