package types_test

import (
	"testing"

	"github.com/koct9i/jel/types"
)

func TestTypeKeyEquality(t *testing.T) {
	nominal := types.Nominal("Host", types.StringType)
	operator := types.OperatorOf("Add")
	all := []types.Type{
		types.AnyType, types.NeverType, types.NullType, types.UnitType,
		types.BoolType, types.IntType, types.FloatType, types.DecimalType,
		types.NumberType, types.StringType, types.TimestampType, types.DurationType, types.TypeType,
		types.ArrayOf(types.FloatType), types.ArrayOf(types.FloatType),
		types.ArrayOf(types.IntType), types.BagOf(types.FloatType), types.OptionOf(types.FloatType),
		types.MapOf(types.TypeType, types.IntType),
		types.RecordOf(nil),
		types.RecordOf(map[string]types.Type{"a": types.IntType, "b": types.StringType}),
		types.RecordOf(map[string]types.Type{"b": types.StringType, "a": types.IntType}),
		types.RecordOf(map[string]types.Type{"a": types.StringType, "b": types.IntType}),
		types.RecordOf(map[string]types.Type{"ab": types.IntType}),
		types.RecordOf(map[string]types.Type{"a": types.IntType}),
		types.TupleOf(types.IntType, types.StringType),
		types.TupleOf(types.StringType, types.IntType),
		types.FunctionOf(types.IntType, types.StringType),
		types.FunctionOf(types.IntType, types.StringType),
		types.FunctionOf(types.StringType, types.IntType),
		types.Signature(nil, types.IntType),
		types.Signature([]types.Type{types.UnitType}, types.IntType),
		types.Signature([]types.Type{types.TupleOf(types.IntType, types.IntType)}, types.IntType),
		types.Signature([]types.Type{types.IntType, types.IntType}, types.IntType),
		operator, operator, types.OperatorOf("Add"),
		types.NewOperator(types.OperatorDefinition{Name: "OtherAdd", Source: "plus", Arity: 3, Precedence: 9, Evaluation: types.Contextual}),
		types.PartialOf(operator, types.BlankType, types.IntType),
		types.PartialOf(operator, types.IntType, types.BlankType),
		types.ArrayOf(operator), types.ArrayOf(types.OperatorOf("Add")),
		types.UnionOf(types.IntType, types.StringType),
		types.UnionOf(types.StringType, types.IntType),
		types.IntersectionOf(types.IntType, types.StringType),
		types.IntersectionOf(types.StringType, types.IntType),
		types.ArrayOf(types.UnionOf(types.StringType, types.IntType)),
		types.ArrayOf(types.UnionOf(types.IntType, types.StringType)),
		nominal, nominal, types.Nominal("Host", types.StringType),
		types.ArrayOf(nominal), types.ArrayOf(nominal),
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
		t.Fatal("Type values are not keyable")
	}
	for _, invalid := range []types.Type{
		types.InvalidType, types.UnresolvedType, types.BlankType, new(types.Int),
		types.ArrayOf(types.InvalidType), types.MapOf(types.FloatType, types.IntType),
	} {
		if _, err := types.KeyID(invalid); err == nil {
			t.Errorf("accepted invalid descriptor %T", invalid)
		}
	}
}
