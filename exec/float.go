package exec

import (
	"cmp"
	"errors"
	"math"

	"github.com/koct9i/jel/types"
)

func checkedFloat(v float64) (float64, error) {
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, errors.New("non-finite Float result")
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
