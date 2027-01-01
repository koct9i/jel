package code

import (
	"cmp"
	"slices"

	"github.com/koct9i/jel/code/scalar"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// The table is assembled once at initialization. Every comparison family
// supplies concrete signatures without applying the arithmetic conversions.
func builtinOperations() map[lang.Op]Operation {
	ops := map[lang.Op]Operation{
		lang.OpAdd: {Overloads: ArithmeticE(scalar.AddInt, scalar.Finite(scalar.Add)), Lift: LiftExact},
		lang.OpSub: {Overloads: ArithmeticE(scalar.SubInt, scalar.Finite(scalar.Sub)), Lift: LiftExact},
		lang.OpMul: {Overloads: slices.Concat(
			ArithmeticE(scalar.MulInt, scalar.Finite(scalar.Mul)),
			ScaleE(types.DurationNative, types.IntNative, scalar.ScaleDuration),
		), Lift: LiftExact},
		lang.OpDiv: {Overloads: append(ArithmeticE(scalar.DivInt, scalar.DivFloat),
			BinaryE(types.DurationNative, types.IntNative, types.DurationNative, scalar.DivideDuration),
		), Lift: LiftExact},
		lang.OpMod: {Overloads: ArithmeticE(scalar.ModInt, scalar.ModFloat), Lift: LiftExact},
	}
	for _, op := range []lang.Op{lang.OpEq, lang.OpNe, lang.OpLt, lang.OpLe, lang.OpGt, lang.OpGe} {
		equal := op == lang.OpEq
		overloads := slices.Concat(
			ordered(op, types.IntNative), ordered(op, types.FloatNative),
			ordered(op, types.StrNative), mixedComparison(op),
		)
		if op == lang.OpEq || op == lang.OpNe {
			overloads = append(overloads,
				Binary(types.BoolNative, types.BoolNative, types.BoolNative, scalar.EqualBool(equal)),
				Binary(types.TypeNative, types.TypeNative, types.BoolNative, scalar.EqualType(equal)),
				Overload{Left: types.NullType, Right: types.NullType, Result: types.BoolType, Eval: scalar.EqualNull(equal)},
			)
		}
		ops[op] = Operation{Overloads: overloads, Lift: LiftExact}
		if op == lang.OpEq || op == lang.OpNe {
			operation := ops[op]
			operation.Rules = []Rule{absenceRule}
			ops[op] = operation
		}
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
			case lang.OpAdd, lang.OpMul, lang.OpEq, lang.OpNe:
				o.Laws.Commutative = Proven
			}
			if o.Left == types.IntType && o.Right == types.IntType {
				switch operator {
				case lang.OpAdd:
					o.Laws.Identity = int64(0)
				case lang.OpMul:
					o.Laws.Identity = int64(1)
				}
			}
		}
	}
	return ops
}

func absenceRule(_ *Checker, op lang.Op, left, right types.Type) (*Binding, error) {
	if left.Kind() != types.KindNone && right.Kind() != types.KindNone {
		return nil, nil
	}
	return Native(op, "absence", Overload{Left: left, Right: right, Result: types.BoolType,
		Eval: scalar.EqualAbsence(op == lang.OpEq)}), nil
}

func ordered[T cmp.Ordered](op lang.Op, t types.Native[T]) []Overload {
	return []Overload{Binary(t, t, types.BoolNative, scalar.Comparison[T](op))}
}

func mixedComparison(op lang.Op) []Overload {
	test := scalar.Comparison[float64](op)
	return []Overload{
		Binary(types.IntNative, types.FloatNative, types.BoolNative, func(i int64, f float64) bool { return test(scalar.CompareIntFloat(i, f), 0) }),
		Binary(types.FloatNative, types.IntNative, types.BoolNative, func(f float64, i int64) bool { return test(0, scalar.CompareIntFloat(i, f)) }),
	}
}
