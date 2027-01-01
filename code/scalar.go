package code

import (
	"cmp"
	"slices"

	"github.com/koct9i/jel/code/scalar"
	"github.com/koct9i/jel/types"
)

// The table is assembled once at initialization. Every comparison family
// supplies concrete signatures without applying the arithmetic conversions.
func builtinOperations() map[Op]Operation {
	ops := map[Op]Operation{
		OpAdd: {Overloads: ArithmeticE(scalar.AddInt, scalar.Finite(scalar.Add)), Lift: LiftExact},
		OpSub: {Overloads: ArithmeticE(scalar.SubInt, scalar.Finite(scalar.Sub)), Lift: LiftExact},
		OpMul: {Overloads: slices.Concat(
			ArithmeticE(scalar.MulInt, scalar.Finite(scalar.Mul)),
			ScaleE(types.DurationNative, types.IntNative, scalar.ScaleDuration),
		), Lift: LiftExact},
		OpDiv: {Overloads: append(ArithmeticE(scalar.DivInt, scalar.DivFloat),
			BinaryE(types.DurationNative, types.IntNative, types.DurationNative, scalar.DivideDuration),
		), Lift: LiftExact},
		OpMod: {Overloads: ArithmeticE(scalar.ModInt, scalar.ModFloat), Lift: LiftExact},
	}
	for _, op := range []Op{OpEq, OpNe, OpLt, OpLe, OpGt, OpGe} {
		equal := op == OpEq
		overloads := slices.Concat(
			ordered(op, types.IntNative), ordered(op, types.FloatNative),
			ordered(op, types.StrNative), mixedComparison(op),
		)
		if op == OpEq || op == OpNe {
			overloads = append(overloads,
				Binary(types.BoolNative, types.BoolNative, types.BoolNative, scalar.EqualBool(equal)),
				Overload{Left: types.NullType, Right: types.NullType, Result: types.BoolType, Eval: scalar.EqualNull(equal)},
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

func ordered[T cmp.Ordered](op Op, t types.Native[T]) []Overload {
	return []Overload{Binary(t, t, types.BoolNative, scalar.Comparison[T](op))}
}

func mixedComparison(op Op) []Overload {
	test := scalar.Comparison[float64](op)
	return []Overload{
		Binary(types.IntNative, types.FloatNative, types.BoolNative, func(i int64, f float64) bool { return test(scalar.CompareIntFloat(i, f), 0) }),
		Binary(types.FloatNative, types.IntNative, types.BoolNative, func(f float64, i int64) bool { return test(0, scalar.CompareIntFloat(i, f)) }),
	}
}
