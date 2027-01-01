package types_test

import (
	"testing"

	"github.com/koct9i/jel/types"
)

func TestNoneAssignability(t *testing.T) {
	for _, target := range []types.Type{types.NoneType, types.AnyType, types.OptOf(types.IntType), types.OptOf(types.NullType)} {
		if !types.NoneType.AssignableTo(target) {
			t.Fatalf("none is not assignable to %s", target)
		}
	}
	for _, target := range []types.Type{types.NullType, types.IntType, types.ListOf(types.IntType)} {
		if types.NoneType.AssignableTo(target) {
			t.Fatalf("none is assignable to %s", target)
		}
	}
	if types.NullType.AssignableTo(types.OptOf(types.NullType)) {
		t.Fatal("bare null was implicitly wrapped")
	}
	if err := types.NoneType.Validate(types.NoneValue{}); err != nil {
		t.Fatal(err)
	}
	if types.NoneType.Validate(nil) == nil || types.NullType.Validate(types.NoneValue{}) == nil {
		t.Fatal("null and absence share a representation")
	}
	if types.UnionOf().Valid() {
		t.Fatal("an empty union became a usable type")
	}
}

func TestEmptyTupleSignatures(t *testing.T) {
	empty := types.TupleOf()
	if err := empty.Validate(types.Tuple{}); err != nil {
		t.Fatal(err)
	}
	zero := types.Signature(nil, types.NoneType)
	unary := types.Signature([]types.Type{empty}, types.NoneType)
	if len(zero.Parameters()) != 0 || len(unary.Parameters()) != 1 || zero.Equal(unary) {
		t.Fatal("empty tuple argument confused with no arguments", zero, unary)
	}
}
