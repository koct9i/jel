package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/generated"
	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

func checkScalar[V comparable](t *testing.T, schema types.Type, want V) {
	t.Helper()
	ctx := t.Context()
	stored := must(memory.NewScalar(schema, want))
	calls := 0
	lazy := must(generated.NewScalar(schema, func(got context.Context) (V, error) {
		if got != ctx {
			t.Fatal("lost context")
		}
		calls++
		return want, nil
	}))
	for _, s := range []store.Scalar[V]{stored, lazy} {
		view := store.WrapScalar(s)
		if s.Type() != schema || view.Type() != schema {
			t.Fatal("lost scalar schema")
		}
		for _, v := range []any{s, view} {
			if err := schema.Validate(v); err != nil {
				t.Fatal(err)
			}
			if _, err := json.Marshal(v); err == nil {
				t.Fatal("implicitly encoded scalar")
			}
		}
		if calls != 0 {
			t.Fatal("inspected scalar during construction or validation")
		}
		if got := must(s.Get(ctx)); got != want {
			t.Fatalf("got %v, want %v", got, want)
		}
		if got := must(view.Get(ctx)); got != any(want) {
			t.Fatalf("wrapped value %v, want %v", got, want)
		}
	}
	if calls != 2 {
		t.Fatalf("generator called %d times", calls)
	}
}

func TestScalarBackends(t *testing.T) {
	checkScalar(t, types.BoolType, false)
	checkScalar(t, types.IntType, int64(0))
	checkScalar(t, types.FloatType, 1.5)
	checkScalar(t, types.DecimalType, json.Number("0.25"))
	checkScalar(t, types.NumberType, int64(7))
	checkScalar(t, types.StringType, "s")
	checkScalar(t, types.TimestampType, time.Unix(12, 34))
	checkScalar(t, types.DurationType, time.Second)
	checkScalar(t, types.UnitType, struct{}{})
	checkScalar[any](t, types.NullType, nil)
	checkScalar(t, types.TypeType, types.ArrayOf(types.IntType))
	checkScalar(t, types.Nominal("Host", types.StringType), "host")
}

func TestScalarValidation(t *testing.T) {
	for _, schema := range []types.Type{types.InvalidType, types.UnresolvedType, types.NeverType, types.AnyType,
		types.ArrayOf(types.IntType), types.Nominal("Row", types.RecordOf(nil))} {
		if _, err := generated.NewScalar(schema, func(context.Context) (int64, error) {
			panic("unexpected read")
		}); err == nil {
			t.Fatalf("accepted %s as scalar", schema)
		}
	}
	if _, err := generated.NewScalar[int64](types.IntType, nil); err == nil {
		t.Fatal("accepted nil generator")
	}
	if _, err := memory.NewScalar(types.IntType, 1); err == nil {
		t.Fatal("accepted Go int")
	}
	s := must(memory.NewScalar(types.IntType, int64(1)))
	if _, err := memory.NewScalar(types.IntType, s); err == nil {
		t.Fatal("accepted a provider as a scalar payload")
	}
	if types.NumberType.Validate(s) != nil || types.StringType.Validate(s) == nil {
		t.Fatal("incorrect scalar assignability")
	}
	host := types.Nominal("Host", types.StringType)
	other := must(memory.NewScalar(types.Nominal("Host", types.StringType), "name"))
	if host.Validate(other) == nil {
		t.Fatal("lost nominal identity")
	}
	bad := must(generated.NewScalar(types.DecimalType, func(context.Context) (json.Number, error) {
		return "abc", nil
	}))
	if got, err := bad.Get(t.Context()); err == nil || got != "" {
		t.Fatal(got, err)
	}
}

func TestScalarReadErrors(t *testing.T) {
	failure := errors.New("read failed")
	src := must(generated.NewScalar(types.IntType, func(context.Context) (int64, error) {
		return 7, failure
	}))
	if got, err := store.WrapScalar(src).Get(t.Context()); !errors.Is(err, failure) || got != nil {
		t.Fatal(got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	lazy := must(generated.NewScalar(types.IntType, func(context.Context) (int64, error) {
		calls++
		cancel()
		return 7, nil
	}))
	stored := must(memory.NewScalar(types.IntType, int64(7)))
	for _, s := range []store.Scalar[int64]{lazy, lazy, stored} {
		if v, err := s.Get(ctx); !errors.Is(err, context.Canceled) || v != 0 {
			t.Fatal(v, err)
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestNestedScalarValidation(t *testing.T) {
	s := must(generated.NewScalar(types.IntType, func(context.Context) (int64, error) {
		t.Fatal("read value during validation")
		return 0, nil
	}))
	schema := types.TupleOf(types.ArrayOf(types.NumberType), types.OptionOf(types.IntType))
	v := types.Tuple{types.Array{s}, store.Some(s)}
	if err := schema.Validate(v); err != nil {
		t.Fatal(err)
	}
	if err := types.ArrayOf(types.StringType).Validate(types.Array{s}); err == nil {
		t.Fatal("accepted incompatible scalar schema")
	}
	entries := []store.Entry[store.Scalar[int64], string]{{Key: s, Value: "x"}}
	if _, err := memory.NewMap(types.MapOf(types.IntType, types.StringType), entries); err == nil {
		t.Fatal("accepted a scalar provider as a map key")
	}
}
