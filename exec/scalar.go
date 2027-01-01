package exec

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// The table is assembled once at initialization. Every comparison family
// supplies concrete signatures without applying the arithmetic conversions.
func builtinOperations() map[Op]Operation {
	ops := map[Op]Operation{
		OpAdd: {Overloads: ArithmeticE(addInt, finite(add)), Lift: LiftExact},
		OpSub: {Overloads: ArithmeticE(subInt, finite(sub)), Lift: LiftExact},
		OpMul: {Overloads: slices.Concat(
			ArithmeticE(mulInt, finite(mul)),
			ScaleE(types.DurationNative, types.IntNative, scaleDuration),
		), Lift: LiftExact},
		OpDiv: {Overloads: append(ArithmeticE(divInt, divFloat),
			BinaryE(types.DurationNative, types.IntNative, types.DurationNative, divideDuration),
		), Lift: LiftExact},
		OpMod: {Overloads: ArithmeticE(modInt, modFloat), Lift: LiftExact},
	}
	for _, op := range []Op{OpEq, OpNe, OpLt, OpLe, OpGt, OpGe} {
		equal := op == OpEq
		overloads := slices.Concat(
			ordered(op, types.IntNative), ordered(op, types.FloatNative),
			ordered(op, types.StringNative), mixedComparison(op),
		)
		if op == OpEq || op == OpNe {
			overloads = append(overloads,
				Binary(types.BoolNative, types.BoolNative, types.BoolNative, func(a, b bool) bool { return (a == b) == equal }),
				Overload{Left: types.NullType, Right: types.NullType, Result: types.BoolType, Eval: func(_ *Run, a, b any) (any, error) {
					if a != nil || b != nil {
						return nil, fmt.Errorf("expected null operands, got %T and %T", a, b)
					}
					return equal, nil
				}},
			)
		}
		ops[op] = Operation{Overloads: overloads, Lift: LiftExact}
	}
	for operator, op := range ops {
		for i := range op.Overloads {
			o := &op.Overloads[i]
			o.Laws.Pure = Proven
			if o.Result == types.BoolType {
				o.Laws.MayFail = Disproven
			} else {
				o.Laws.MayFail = Proven
			}
			switch operator {
			case OpAdd, OpMul, OpEq, OpNe:
				o.Laws.Commutative = Proven
			}
			if o.Left == types.IntType && o.Right == types.IntType {
				switch operator {
				case OpAdd:
					o.Laws.Identity = int64(0)
				case OpMul:
					o.Laws.Identity = int64(1)
				}
			}
		}
	}
	return ops
}

func comparison[T cmp.Ordered](op Op) func(T, T) bool {
	switch op {
	case OpEq:
		return func(a, b T) bool { return a == b }
	case OpNe:
		return func(a, b T) bool { return a != b }
	case OpLt:
		return func(a, b T) bool { return a < b }
	case OpLe:
		return func(a, b T) bool { return a <= b }
	case OpGt:
		return func(a, b T) bool { return a > b }
	case OpGe:
		return func(a, b T) bool { return a >= b }
	default:
		panic("unknown comparison " + operatorLabel(op))
	}
}

func ordered[T cmp.Ordered](op Op, t types.Native[T]) []Overload {
	return []Overload{Binary(t, t, types.BoolNative, comparison[T](op))}
}

func scaleDuration(d time.Duration, n int64) (time.Duration, error) {
	v, err := mulInt(int64(d), n)
	if err != nil {
		return 0, errors.New("scaling overflows duration")
	}
	return time.Duration(v), nil
}

func divideDuration(d time.Duration, n int64) (time.Duration, error) {
	v, err := divInt(int64(d), n)
	if err == errOverflow {
		return 0, errors.New("division overflows duration")
	}
	return time.Duration(v), err
}

var errOverflow = errors.New("arithmetic overflows int")

type number interface{ int64 | float64 }

func add[T number](a, b T) T { return a + b }
func sub[T number](a, b T) T { return a - b }
func mul[T number](a, b T) T { return a * b }

func addInt(a, b int64) (int64, error) {
	v := add(a, b)
	if b > 0 && v < a || b < 0 && v > a {
		return 0, errOverflow
	}
	return v, nil
}

func subInt(a, b int64) (int64, error) {
	v := sub(a, b)
	if b > 0 && v > a || b < 0 && v < a {
		return 0, errOverflow
	}
	return v, nil
}

func mulInt(a, b int64) (int64, error) {
	v := mul(a, b)
	// MinInt64 / -1 wraps in Go, so the inverse check alone misses this case.
	if a == -1 && b == math.MinInt64 || a != 0 && v/a != b {
		return 0, errOverflow
	}
	return v, nil
}

func divInt(a, b int64) (int64, error) {
	if b == 0 {
		return 0, errors.New("division by zero")
	}
	if a == math.MinInt64 && b == -1 {
		return 0, errOverflow
	}
	return a / b, nil
}

func modInt(a, b int64) (int64, error) {
	if b == 0 {
		return 0, errors.New("remainder by zero")
	}
	return a % b, nil
}

type unarySignature struct {
	op   Op
	kind types.Kind
}

var unaryOps = map[unarySignature]func(any) (any, error){
	{OpSub, types.KindInt}: func(x any) (any, error) {
		v, ok := x.(int64)
		if !ok {
			return nil, fmt.Errorf("expected int, got %T", x)
		}
		if v == math.MinInt64 {
			return nil, errors.New("integer negation overflows int")
		}
		return -v, nil
	},
	{OpSub, types.KindFloat}: func(x any) (any, error) {
		v, ok := x.(float64)
		if !ok {
			return nil, fmt.Errorf("expected float, got %T", x)
		}
		return checkedFloat(-v)
	},
	{lang.OpNot, types.KindBool}: func(x any) (any, error) {
		b, ok := x.(bool)
		if !ok {
			return nil, fmt.Errorf("expected bool, got %T", x)
		}
		return !b, nil
	},
}

func checkedFloat(v float64) (float64, error) {
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, errors.New("non-finite float result")
	}
	return v, nil
}

func finite(fn func(float64, float64) float64) func(float64, float64) (float64, error) {
	return func(a, b float64) (float64, error) { return checkedFloat(fn(a, b)) }
}

func divFloat(a, b float64) (float64, error) {
	if b == 0 {
		return 0, errors.New("division by zero")
	}
	return checkedFloat(a / b)
}

func modFloat(a, b float64) (float64, error) {
	if b == 0 {
		return 0, errors.New("remainder by zero")
	}
	return checkedFloat(math.Mod(a, b))
}

func mixedComparison(op Op) []Overload {
	test := comparison[float64](op)
	return []Overload{
		Binary(types.IntNative, types.FloatNative, types.BoolNative, func(i int64, f float64) bool { return test(compareIntFloat(i, f), 0) }),
		Binary(types.FloatNative, types.IntNative, types.BoolNative, func(f float64, i int64) bool { return test(0, compareIntFloat(i, f)) }),
	}
}

// compareIntFloat returns a value with the sign of i-f, or NaN for unordered
// operands. Rounding i can hide a difference only when the rounded values tie.
func compareIntFloat(i int64, f float64) float64 {
	if d := float64(i) - f; d != 0 {
		return d
	}
	// MaxInt64 rounds up to 2^63, outside the range of int64.
	if f >= 1<<63 {
		return -1
	}
	return float64(cmp.Compare(i, int64(f)))
}
