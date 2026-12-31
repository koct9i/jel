package exec

import (
	"fmt"
	"slices"

	"github.com/koct9i/jel/types"
)

// Cast checks a representation-preserving type change. Assignability in either
// direction permits widening and narrowing; disjoint domains are rejected.
func castPossible(source, target types.Type) bool {
	if source.AssignableTo(target) || target.AssignableTo(source) {
		return true
	}
	if source.Kind() == types.KindUnion {
		return slices.ContainsFunc(source.Args(), func(item types.Type) bool { return castPossible(item, target) })
	}
	if target.Kind() == types.KindUnion {
		return slices.ContainsFunc(target.Args(), func(item types.Type) bool { return castPossible(source, item) })
	}
	if source.Kind() != target.Kind() {
		return false
	}
	switch source.Kind() {
	case types.KindArray, types.KindBag, types.KindOption:
		return castPossible(source.Element(), target.Element())
	case types.KindTuple:
		return slices.EqualFunc(source.Args(), target.Args(), castPossible)
	case types.KindRecord:
		left, right := source.Fields(), target.Fields()
		if len(left) != len(right) {
			return false
		}
		for name, from := range left {
			to, ok := right[name]
			if !ok || !castPossible(from, to) {
				return false
			}
		}
		return true
	case types.KindMap:
		return source.Key().Equal(target.Key()) && castPossible(source.Value(), target.Value())
	}
	return false
}
func bindCast(signature *types.FunctionType) (Intrinsic, bool, error) {
	params, target := signature.Parameters(), signature.Result()
	if len(params) != 1 {
		return Intrinsic{}, false, fmt.Errorf("Cast requires one argument")
	}
	if !castPossible(params[0], target) {
		return Intrinsic{}, false, fmt.Errorf("cannot cast %s to %s", params[0], target)
	}
	return Intrinsic{Name: "Cast", Function: FunctionValue{Signature: signature, Apply: func(run *Run, _ Value, args []Value) (Value, error) {
		value, err := Read(run.Context, args[0])
		if err != nil {
			return nil, err
		}
		if err := target.Validate(value); err != nil {
			return nil, fmt.Errorf("cast to %s: %w", target, err)
		}
		return value, nil
	}}}, true, nil
}

func bindTupleAt(signature *types.FunctionType) (Intrinsic, bool, error) {
	params, result := signature.Parameters(), signature.Result()
	if len(params) != 2 || params[0].Kind() != types.KindTuple || !params[1].Equal(types.IntType) {
		return Intrinsic{}, false, fmt.Errorf("TupleAt requires a Tuple and an Int")
	}
	items := params[0].Args()
	if !slices.ContainsFunc(items, result.Equal) {
		return Intrinsic{}, false, fmt.Errorf("%s has no element of type %s", params[0], result)
	}
	return Intrinsic{Name: "TupleAt", Function: FunctionValue{Signature: signature, Apply: func(run *Run, _ Value, args []Value) (Value, error) {
		tuple, ok := args[0].(types.Tuple)
		if !ok {
			return nil, fmt.Errorf("expected Tuple, got %T", args[0])
		}
		index, ok := args[1].(int64)
		if !ok || index < 0 || index >= int64(len(items)) || index >= int64(len(tuple)) {
			return nil, fmt.Errorf("Tuple index out of range")
		}
		if !items[index].Equal(result) {
			return nil, fmt.Errorf("Tuple element %d has type %s, expected %s", index, items[index], result)
		}
		return Read(run.Context, tuple[index])
	}}}, true, nil
}
