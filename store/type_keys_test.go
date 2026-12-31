package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/generated"
	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

func TestTypeKeys(t *testing.T) {
	schema := types.MapOf(types.TypeType, types.StringType)
	host := types.Nominal("Host", types.StringType)
	otherHost := types.Nominal("Host", types.StringType)
	values := []store.Entry[types.Type, string]{
		{Key: types.ArrayOf(types.FloatType), Value: "array"},
		{Key: types.FunctionOf(types.IntType, types.StringType), Value: "function"},
		{Key: types.UnionOf(types.IntType, types.StringType), Value: "union"},
		{Key: types.RecordOf(map[string]types.Type{"x": types.IntType}), Value: "record"},
		{Key: host, Value: "host"},
		{Key: otherHost, Value: "other host"},
	}
	m := must(memory.NewMap(schema, values))
	for _, tc := range []store.Entry[types.Type, string]{
		{Key: types.ArrayOf(types.FloatType), Value: "array"},
		{Key: types.FunctionOf(types.IntType, types.StringType), Value: "function"},
		{Key: types.UnionOf(types.StringType, types.IntType), Value: "union"},
		{Key: types.RecordOf(map[string]types.Type{"x": types.IntType}), Value: "record"},
		{Key: host, Value: "host"},
		{Key: otherHost, Value: "other host"},
	} {
		got, present := must(m.Lookup(t.Context(), tc.Key)).Get()
		if !present || got != tc.Value {
			t.Errorf("lookup %s = %q, %v", tc.Key, got, present)
		}
	}
	for _, absent := range []types.Type{types.ArrayOf(types.IntType), types.Nominal("Host", types.StringType)} {
		if _, present := must(m.Lookup(t.Context(), absent)).Get(); present {
			t.Errorf("unexpected key %s", absent)
		}
	}
	if _, err := m.Lookup(t.Context(), types.InvalidType); err == nil {
		t.Fatal("accepted an invalid type key")
	}
	for _, same := range []types.Type{
		types.UnionOf(types.IntType, types.StringType),
		types.UnionOf(types.StringType, types.IntType),
	} {
		if _, err := memory.NewMap(schema, []store.Entry[types.Type, string]{
			{Key: values[2].Key}, {Key: same},
		}); err == nil {
			t.Fatal("accepted equal type keys")
		}
	}
}

func TestTypeKeysInCompositeKeys(t *testing.T) {
	keyType := types.RecordOf(map[string]types.Type{"name": types.StringType, "signature": types.TypeType})
	schema := types.MapOf(keyType, types.IntType)
	key := types.Record{"name": "add.checked.v1", "signature": types.Signature([]types.Type{types.IntType, types.IntType}, types.IntType)}
	reads := 0
	m := must(generated.NewMap(schema, []types.Record{key}, func(_ context.Context, got types.Record) (int64, error) {
		reads++
		return 42, nil
	}))
	lookup := types.Record{"signature": types.FunctionOf(types.TupleOf(types.IntType, types.IntType), types.IntType), "name": "add.checked.v1"}
	got, present := must(store.Wrap(m).Lookup(t.Context(), lookup)).Get()
	if !present || got != int64(42) || reads != 1 {
		t.Fatal(got, present, reads)
	}
	lookup["name"] = "other"
	if _, present := must(m.Lookup(t.Context(), lookup)).Get(); present || reads != 1 {
		t.Fatal("missing lookup evaluated a value")
	}
	tupleSchema := types.MapOf(types.TupleOf(types.StringType, types.TypeType), types.IntType)
	tupleMap := must(memory.NewMap(tupleSchema, []store.Entry[types.Tuple, int64]{
		{Key: types.Tuple{"array", types.ArrayOf(types.IntType)}, Value: 7},
	}))
	if got, ok := must(tupleMap.Lookup(t.Context(), types.Tuple{"array", types.ArrayOf(types.IntType)})).Get(); !ok || got != 7 {
		t.Fatal(got, ok)
	}
}

func TestExactAlignmentWithTypeKeys(t *testing.T) {
	schema := types.MapOf(types.TypeType, types.IntType)
	left := must(memory.NewMap(schema, []store.Entry[types.Type, int64]{
		{Key: types.UnionOf(types.IntType, types.StringType), Value: 2},
	}))
	reads := 0
	right := must(generated.NewMap(schema, []types.Type{types.UnionOf(types.StringType, types.IntType)}, func(context.Context, types.Type) (int64, error) {
		reads++
		return 3, nil
	}))
	add := func(a, b any) (any, error) { return a.(int64) + b.(int64), nil }
	out := must(memory.ZipExact(t.Context(), store.Wrap(left), store.Wrap(right), schema, add))
	if got, ok := must(out.Lookup(t.Context(), types.UnionOf(types.IntType, types.StringType))).Get(); !ok || got != int64(5) || reads != 1 {
		t.Fatal(got, ok, reads)
	}
	wrong := must(memory.NewMap(schema, []store.Entry[types.Type, int64]{{Key: types.IntType, Value: 1}}))
	if _, err := memory.ZipExact(t.Context(), store.Wrap(wrong), store.Wrap(right), schema, add); !errors.Is(err, memory.ErrSupportMismatch) || reads != 1 {
		t.Fatal("alignment read a mismatched support", reads, err)
	}
}
