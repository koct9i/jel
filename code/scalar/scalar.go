// Package scalar implements checked scalar arithmetic, comparisons and logical kernels.
package scalar

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func Comparison[T cmp.Ordered](op lang.Op) func(T, T) bool {
	switch op {
	case lang.OpEq:
		return func(a, b T) bool { return a == b }
	case lang.OpNe:
		return func(a, b T) bool { return a != b }
	case lang.OpLt:
		return func(a, b T) bool { return a < b }
	case lang.OpLe:
		return func(a, b T) bool { return a <= b }
	case lang.OpGt:
		return func(a, b T) bool { return a > b }
	case lang.OpGe:
		return func(a, b T) bool { return a >= b }
	default:
		panic("unknown comparison " + operatorLabel(op))
	}
}

func EqualBool(equal bool) func(bool, bool) bool {
	return func(a, b bool) bool { return (a == b) == equal }
}

func EqualType(equal bool) func(types.Type, types.Type) bool {
	return func(a, b types.Type) bool { return a.Equal(b) == equal }
}

// EqualAbsence compares an absence operand with an optional or ordinary value.
// A present null is distinct from absence.
func EqualAbsence(equal bool) func(*lang.Run, any, any) (any, error) {
	absent := func(v any) bool {
		if opt, ok := v.(interface{ OptValue() (any, bool) }); ok {
			_, present := opt.OptValue()
			return !present
		}
		return false
	}
	return func(_ *lang.Run, a, b any) (any, error) {
		return (absent(a) && absent(b)) == equal, nil
	}
}

// BindAbsence supplies concrete comparison kernels for the named Eq/Ne families.
func BindAbsence(name string, sig *types.FuncType) (lang.Intrinsic, error) {
	args := sig.Parameters()
	if (name != "Eq" && name != "Ne") || len(args) != 2 || !sig.Result().Equal(types.BoolType) ||
		(args[0].Kind() != types.KindNone && args[1].Kind() != types.KindNone) {
		return lang.Intrinsic{}, fmt.Errorf("invalid absence comparison %s %s", name, sig)
	}
	read := EqualAbsence(name == "Eq")
	return lang.Intrinsic{Name: name, Func: lang.FuncValue{Signature: sig, Apply: func(run *lang.Run, _ any, values []any) (any, error) {
		left, err := lang.Read(run.Context, values[0])
		if err != nil {
			return nil, err
		}
		right, err := lang.Read(run.Context, values[1])
		if err != nil {
			return nil, err
		}
		return read(run, left, right)
	}}}, nil
}

func EqualNull(equal bool) func(*lang.Run, any, any) (any, error) {
	return func(_ *lang.Run, a, b any) (any, error) {
		if a != nil || b != nil {
			return nil, fmt.Errorf("expected null operands, got %T and %T", a, b)
		}
		return equal, nil
	}
}

func ScaleDuration(d time.Duration, n int64) (time.Duration, error) {
	v, err := MulInt(int64(d), n)
	if err != nil {
		return 0, errors.New("scaling overflows duration")
	}
	return time.Duration(v), nil
}

func DivideDuration(d time.Duration, n int64) (time.Duration, error) {
	v, err := DivInt(int64(d), n)
	if err == errOverflow {
		return 0, errors.New("division overflows duration")
	}
	return time.Duration(v), err
}

var errOverflow = errors.New("arithmetic overflows int")

type number interface{ int64 | float64 }

func Add[T number](a, b T) T { return a + b }

func Sub[T number](a, b T) T { return a - b }

func Mul[T number](a, b T) T { return a * b }

func AddInt(a, b int64) (int64, error) {
	v := Add(a, b)
	if b > 0 && v < a || b < 0 && v > a {
		return 0, errOverflow
	}
	return v, nil
}

func SubInt(a, b int64) (int64, error) {
	v := Sub(a, b)
	if b > 0 && v > a || b < 0 && v < a {
		return 0, errOverflow
	}
	return v, nil
}

func MulInt(a, b int64) (int64, error) {
	v := Mul(a, b)
	// MinInt64 / -1 wraps in Go, so the inverse check alone misses this case.
	if a == -1 && b == math.MinInt64 || a != 0 && v/a != b {
		return 0, errOverflow
	}
	return v, nil
}

func DivInt(a, b int64) (int64, error) {
	if b == 0 {
		return 0, errors.New("division by zero")
	}
	if a == math.MinInt64 && b == -1 {
		return 0, errOverflow
	}
	return a / b, nil
}

func ModInt(a, b int64) (int64, error) {
	if b == 0 {
		return 0, errors.New("remainder by zero")
	}
	return a % b, nil
}

type unarySignature struct {
	op   lang.Op
	kind types.Kind
}

var unaryOps = map[unarySignature]func(any) (any, error){
	{lang.OpSub, types.KindInt}: func(x any) (any, error) {
		v, ok := x.(int64)
		if !ok {
			return nil, fmt.Errorf("expected int, got %T", x)
		}
		if v == math.MinInt64 {
			return nil, errors.New("integer negation overflows int")
		}
		return -v, nil
	},
	{lang.OpSub, types.KindFloat}: func(x any) (any, error) {
		v, ok := x.(float64)
		if !ok {
			return nil, fmt.Errorf("expected float, got %T", x)
		}
		return CheckedFloat(-v)
	},
	{lang.OpNot, types.KindBool}: func(x any) (any, error) {
		b, ok := x.(bool)
		if !ok {
			return nil, fmt.Errorf("expected bool, got %T", x)
		}
		return !b, nil
	},
}

func CheckedFloat(v float64) (float64, error) {
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, errors.New("non-finite float result")
	}
	return v, nil
}

func Finite(fn func(float64, float64) float64) func(float64, float64) (float64, error) {
	return func(a, b float64) (float64, error) { return CheckedFloat(fn(a, b)) }
}

func DivFloat(a, b float64) (float64, error) {
	if b == 0 {
		return 0, errors.New("division by zero")
	}
	return CheckedFloat(a / b)
}

func ModFloat(a, b float64) (float64, error) {
	if b == 0 {
		return 0, errors.New("remainder by zero")
	}
	return CheckedFloat(math.Mod(a, b))
}

// CompareIntFloat returns a value with the sign of i-f, or NaN for unordered
// operands. Rounding i can hide a difference only when the rounded values tie.
func CompareIntFloat(i int64, f float64) float64 {
	if d := float64(i) - f; d != 0 {
		return d
	}
	// MaxInt64 rounds up to 2^63, outside the range of int64.
	if f >= 1<<63 {
		return -1
	}
	return float64(cmp.Compare(i, int64(f)))
}

// Unary selects a scalar unary kernel without reading an operand.
func Unary(op lang.Op, kind types.Kind) (func(any) (any, error), bool) {
	fn, ok := unaryOps[unarySignature{op, kind}]
	return fn, ok
}

func operatorLabel(op lang.Op) string {
	if op.Source() != "" {
		return op.Source()
	}
	return op.Name()
}
