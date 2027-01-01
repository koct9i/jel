package types_test

import (
	"testing"

	"github.com/koct9i/jel/types"
)

func TestTypeKeyEquality(t *testing.T) {
	nominal := types.Nominal("Host", types.StrType)
	operator := types.OperatorOf("Add")
	all := []types.Type{
		types.AnyType, types.NeverType, types.NullType, types.UnitType,
		types.BoolType, types.IntType, types.FloatType, types.DecimalType,
		types.NumberType, types.StrType, types.TimestampType, types.DurationType, types.TypeType,
		types.ListOf(types.FloatType), types.ListOf(types.FloatType),
		types.ListOf(types.IntType), types.BagOf(types.FloatType), types.OptionOf(types.FloatType),
		types.MapOf(types.TypeType, types.IntType),
		types.RecordOf(nil),
		types.RecordOf(map[string]types.Type{"a": types.IntType, "b": types.StrType}),
		types.RecordOf(map[string]types.Type{"b": types.StrType, "a": types.IntType}),
		types.RecordOf(map[string]types.Type{"a": types.StrType, "b": types.IntType}),
		types.RecordOf(map[string]types.Type{"ab": types.IntType}),
		types.RecordOf(map[string]types.Type{"a": types.IntType}),
		types.TupleOf(types.IntType, types.StrType),
		types.TupleOf(types.StrType, types.IntType),
		types.FuncOf(types.IntType, types.StrType),
		types.FuncOf(types.IntType, types.StrType),
		types.FuncOf(types.StrType, types.IntType),
		types.Signature(nil, types.IntType),
		types.Signature([]types.Type{types.UnitType}, types.IntType),
		types.Signature([]types.Type{types.TupleOf(types.IntType, types.IntType)}, types.IntType),
		types.Signature([]types.Type{types.IntType, types.IntType}, types.IntType),
		operator, operator, types.OperatorOf("Add"),
		types.NewOperator(types.OperatorDefinition{Name: "OtherAdd", Source: "plus", Arity: 3, Precedence: 9, Evaluation: types.Contextual}),
		types.PartialOf(operator, types.BlankType, types.IntType),
		types.PartialOf(operator, types.IntType, types.BlankType),
		types.ListOf(operator), types.ListOf(types.OperatorOf("Add")),
		types.UnionOf(types.IntType, types.StrType),
		types.UnionOf(types.StrType, types.IntType),
		types.IntersectionOf(types.IntType, types.StrType),
		types.IntersectionOf(types.StrType, types.IntType),
		types.ListOf(types.UnionOf(types.StrType, types.IntType)),
		types.ListOf(types.UnionOf(types.IntType, types.StrType)),
		nominal, nominal, types.Nominal("Host", types.StrType),
		types.ListOf(nominal), types.ListOf(nominal),
	}
	keys := make([]string, len(all))
	for i, typ := range all {
		key, err := types.KeyID(typ)
		if err != nil {
			t.Fatalf("key for %s: %v", typ, err)
		}
		keys[i] = key
	}
	for i, a := range all {
		for j, b := range all {
			if (keys[i] == keys[j]) != a.Equal(b) {
				t.Errorf("key equality for %s and %s disagrees with type equality", a, b)
			}
		}
	}
}

func TestTypeKeyValidation(t *testing.T) {
	if !types.TypeType.Keyable() {
		t.Fatal("type values are not keyable")
	}
	for _, invalid := range []types.Type{
		types.InvalidType, types.UnresolvedType, types.BlankType, new(types.Int),
		types.ListOf(types.InvalidType), types.MapOf(types.FloatType, types.IntType),
	} {
		if _, err := types.KeyID(invalid); err == nil {
			t.Errorf("accepted invalid descriptor %T", invalid)
		}
	}
}
