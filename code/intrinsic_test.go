package code_test

import (
	"strings"
	"testing"

	"github.com/koct9i/jel/code"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

func TestNativeIntrinsicMap(t *testing.T) {
	registry := code.Registry{}
	table := registry.Intrinsics()
	if !table.Type().Equal(lang.IntrinsicMapType) {
		t.Fatal(table.Type())
	}
	want := 0
	for _, operation := range code.Builtins() {
		want += len(operation.Overloads)
	}
	count := 0
	for entry, err := range table.Entries(t.Context()) {
		if err != nil {
			t.Fatal(err)
		}
		count++
		key, _ := types.AsRecord(entry.Key)
		fn := entry.Value.(code.FuncValue)
		if !fn.Type().Equal(key["signature"].(types.Type)) || fn.IntrinsicName() != key["name"] {
			t.Fatal("intrinsic key does not describe its implementation", key)
		}
		key["name"] = "mutated"
	}
	if count != want || count == 0 {
		t.Fatal(count, want)
	}
	lookup := table.(store.Lookup[any, any])
	for _, key := range []any{
		types.Record{"name": code.OpAdd.Name(), "signature": types.Signature([]types.Type{types.IntType, types.IntType}, types.IntType)},
		map[string]any{"signature": types.FuncOf(types.TupleOf(types.IntType, types.IntType), types.IntType), "name": "Add"},
	} {
		option, err := lookup.Lookup(t.Context(), key)
		if err != nil {
			t.Fatal(err)
		}
		value, present := option.Get()
		if !present {
			t.Fatal("missing int addition intrinsic")
		}
		fn := value.(code.FuncValue)
		got, err := fn.Apply(&code.Run{Context: t.Context()}, fn, []any{int64(2), int64(3)})
		if err != nil || got != int64(5) {
			t.Fatal(got, err)
		}
	}
}

func TestExtendIntrinsicMap(t *testing.T) {
	fn := code.FuncValue{Signature: types.Signature([]types.Type{types.IntType}, types.IntType),
		Apply: func(_ *code.Run, _ any, args []any) (any, error) { return args[0], nil }}
	entry := code.Intrinsic{Name: "test.identity.v1", Func: fn}
	base := code.Registry{}
	extended, err := base.WithIntrinsics(entry)
	if err != nil {
		t.Fatal(err)
	}
	key := entry.Key()
	for _, tc := range []struct {
		registry code.Registry
		present  bool
	}{{base, false}, {extended, true}} {
		option, err := tc.registry.Intrinsics().(store.Lookup[any, any]).Lookup(t.Context(), key)
		if err != nil {
			t.Fatal(err)
		}
		if _, present := option.Get(); present != tc.present {
			t.Fatal("modified the wrong registry", present)
		}
	}
	duplicate := entry
	duplicate.Func.Signature = types.FuncOf(types.IntType, types.IntType)
	if _, err := extended.WithIntrinsics(duplicate); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatal("accepted duplicate intrinsic", err)
	}
	for _, invalid := range []code.Intrinsic{
		{}, {Name: "missing"}, {Func: fn},
		{Name: "missing implementation", Func: code.FuncValue{Signature: fn.Signature}},
		{Name: "invalid signature", Func: code.FuncValue{Signature: new(types.FuncType), Apply: fn.Apply}},
		{Name: "invalid constructor", Func: fn, Factory: true},
	} {
		if _, err := base.WithIntrinsics(invalid); err == nil {
			t.Fatalf("accepted invalid intrinsic %q", invalid.Name)
		}
	}
}

func TestRequireMapEntry(t *testing.T) {
	schema := types.MapOf(types.StrType, types.IntType)
	table, err := memory.NewMap(schema, []store.Entry[string, int64]{{Key: "present", Value: 7}})
	if err != nil {
		t.Fatal(err)
	}
	boundCode, err := (code.Registry{}).Checker().Resolve(lang.OpRequire, schema, types.StrType)
	if err != nil {
		t.Fatal(err)
	}
	if !boundCode.Result.Equal(types.IntType) {
		t.Fatal(boundCode.Result)
	}
	for _, key := range []string{"present", "absent"} {
		got, err := boundCode.Invoke(&code.Run{Context: t.Context()}, code.OperatorValue{Op: lang.OpRequire}, table, key)
		if key == "present" {
			if err != nil || got != int64(7) {
				t.Fatal(got, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), "missing map key") {
			t.Fatal(got, err)
		}
	}
}

func TestFusionConstructorsValidateFuncSignatures(t *testing.T) {
	integer, floating := types.IntType, types.FloatType
	scalar := func(op lang.Op, operand, result types.Type) *types.FuncType {
		return types.Signature([]types.Type{op, operand, integer}, result)
	}
	compare := types.Signature([]types.Type{lang.OpGt, types.ListOf(integer), integer, integer}, types.ListOf(types.BoolType))
	scale := types.Signature([]types.Type{lang.OpMapEach, types.ListOf(floating), types.PartialOf(lang.OpMul, types.BlankType, integer), types.PartialOf(lang.OpAdd, types.BlankType, integer)}, types.ListOf(floating))
	for _, tc := range []struct {
		name                  string
		first, second, result *types.FuncType
	}{
		{"jel.code.list.compare.v1", scalar(lang.OpMul, integer, integer), scalar(lang.OpGt, integer, types.BoolType), compare},
		{"jel.code.ScaleShift.v1", scalar(lang.OpMul, floating, floating), scalar(lang.OpAdd, floating, floating), scale},
	} {
		signature := func(first, second, result *types.FuncType) *types.FuncType {
			return types.Signature([]types.Type{first, second, types.StrType}, result)
		}
		if _, found, err := (code.Registry{}).BindIntrinsic(tc.name, signature(tc.first, tc.second, tc.result)); err != nil || !found {
			t.Fatal(tc.name, err)
		}
		for _, invalid := range []*types.FuncType{
			signature(tc.first, tc.second, types.Signature(tc.result.Parameters(), types.IntType)),
			signature(scalar(lang.OpMul, types.StrType, types.StrType), tc.second, tc.result),
		} {
			if _, _, err := (code.Registry{}).BindIntrinsic(tc.name, invalid); err == nil {
				t.Fatal("accepted incompatible child functions", tc.name, invalid)
			}
		}
	}
}
