package exec_test

import (
	"math"
	"testing"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func TestFloatArithmetic(t *testing.T) {
	for _, tc := range []struct {
		op                             exec.Op
		intFloat, floatInt, floatFloat float64
	}{
		{lang.OpAdd, 7.5, 7.5, 7.5},
		{lang.OpSub, 2.5, -2.5, 2.5},
		{lang.OpMul, 12.5, 12.5, 12.5},
		{lang.OpDiv, 2, 0.5, 2},
		{lang.OpMod, 0, 2.5, 0},
	} {
		for _, args := range []struct {
			left, right types.Type
			a, b        any
			want        float64
		}{
			{types.IntType, types.FloatType, int64(5), 2.5, tc.intFloat},
			{types.FloatType, types.IntType, 2.5, int64(5), tc.floatInt},
			{types.FloatType, types.FloatType, 5.0, 2.5, tc.floatFloat},
		} {
			op := lookup(t, tc.op, args.left, args.right)
			got, err := op.Eval(t.Context(), args.a, args.b)
			if err != nil || op.Type() != types.FloatType || got != args.want {
				t.Errorf("%v %s %v got %v (%s), %v, want %v (Float)", args.a, tc.op, args.b, got, op.Type(), err, args.want)
			}
		}
	}
}

func TestMixedComparison(t *testing.T) {
	for _, tc := range []struct {
		i     int64
		f     float64
		order int
	}{
		{0, math.Copysign(0, -1), 0},
		{-2, -2.25, 1},
		{-3, -2.25, -1},
		{1 << 53, 1 << 53, 0},
		{1<<53 + 1, 1 << 53, 1},
		{-1<<53 - 1, -1 << 53, -1},
		{math.MaxInt64, 1 << 63, -1},
		{math.MinInt64, -1 << 63, 0},
		{math.MinInt64 + 1, -1 << 63, 1},
		{math.MaxInt64, math.Inf(1), -1},
		{math.MinInt64, math.Inf(-1), 1},
	} {
		for _, op := range []struct {
			forward, reverse exec.Op
			want             bool
		}{
			{lang.OpEq, lang.OpEq, tc.order == 0}, {lang.OpNe, lang.OpNe, tc.order != 0},
			{lang.OpLt, lang.OpGt, tc.order < 0}, {lang.OpLe, lang.OpGe, tc.order <= 0},
			{lang.OpGt, lang.OpLt, tc.order > 0}, {lang.OpGe, lang.OpLe, tc.order >= 0},
		} {
			forward := lookup(t, op.forward, types.IntType, types.FloatType)
			reverse := lookup(t, op.reverse, types.FloatType, types.IntType)
			x, err1 := forward.Eval(t.Context(), tc.i, tc.f)
			y, err2 := reverse.Eval(t.Context(), tc.f, tc.i)
			if err1 != nil || err2 != nil || x != op.want || y != op.want || forward.Type() != types.BoolType || reverse.Type() != types.BoolType {
				t.Errorf("%d %s %g got %v %v, reversed got %v %v", tc.i, op.forward, tc.f, x, err1, y, err2)
			}
		}
	}
	for _, op := range []exec.Op{lang.OpEq, lang.OpNe, lang.OpLt, lang.OpLe, lang.OpGt, lang.OpGe} {
		rev := lookup(t, op, types.IntType, types.FloatType)
		if got, err := rev.Eval(t.Context(), int64(0), math.NaN()); err != nil || got != (op == lang.OpNe) {
			t.Errorf("0 %s NaN got %v, %v", op, got, err)
		}
		e := lookup(t, op, types.FloatType, types.IntType)
		if got, err := e.Eval(t.Context(), math.NaN(), int64(0)); err != nil || got != (op == lang.OpNe) {
			t.Errorf("NaN %s 0 got %v, %v", op, got, err)
		}
	}
}
