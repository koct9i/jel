package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/generated"
	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func entries[K, V any](t *testing.T, c store.Collection[K, V]) []store.Entry[K, V] {
	t.Helper()
	var out []store.Entry[K, V]
	for e, err := range c.Entries(t.Context()) {
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

func TestArrayBackends(t *testing.T) {
	ctx := t.Context()
	schema := types.ArrayOf(types.IntType)
	items := []int64{0, 1, 4}
	a := must(memory.NewArray(schema, items))
	items[1] = 42
	g := must(generated.NewArray(schema, 3, func(_ context.Context, i int) (int64, error) {
		return int64(i * i), nil
	}))
	want := []store.Entry[int64, int64]{{Key: 0, Value: 0}, {Key: 1, Value: 1}, {Key: 2, Value: 4}}
	for _, src := range []store.Array[int64]{a, g} {
		if src.Type() != schema || must(src.Len(ctx)) != 3 {
			t.Fatal("lost schema or length")
		}
		if err := types.ArrayOf(types.NumberType).Validate(src); err != nil {
			t.Fatal(err)
		}
		if types.ArrayOf(types.StringType).Validate(src) == nil {
			t.Fatal("accepted incompatible schema")
		}
		for range 2 {
			if got := entries(t, src); !reflect.DeepEqual(got, want) {
				t.Fatalf("got %v", got)
			}
		}
		for _, e := range want {
			if got := must(src.At(ctx, int(e.Key))); got != e.Value {
				t.Fatalf("At(%v) = %v", e.Key, got)
			}
			if v, ok := must(src.Lookup(ctx, e.Key)).Get(); !ok || v != e.Value {
				t.Fatalf("Lookup(%v) = %v, %v", e.Key, v, ok)
			}
		}
		for _, i := range []int{-1, 3} {
			if _, err := src.At(ctx, i); err == nil {
				t.Errorf("At accepted %d", i)
			}
			if _, ok := must(src.Lookup(ctx, int64(i))).Get(); ok {
				t.Errorf("Lookup found %d", i)
			}
		}
	}
}

func TestLazyArray(t *testing.T) {
	calls := 0
	a := must(generated.NewArray(types.ArrayOf(types.IntType), 1_000_000, func(_ context.Context, i int) (int64, error) {
		calls++
		return int64(i), nil
	}))
	if a.Type().Validate(a) != nil || must(a.Len(t.Context())) != 1_000_000 || calls != 0 {
		t.Fatal("schema or length inspected elements")
	}
	if v := must(a.At(t.Context(), 900_000)); v != int64(900_000) || calls != 1 {
		t.Fatalf("unexpected random access %v after %d calls", v, calls)
	}
	for e, err := range a.Entries(t.Context()) {
		if err != nil || e.Value != int64(0) {
			t.Fatal(e, err)
		}
		break
	}
	if calls != 2 {
		t.Fatalf("read beyond requested item, calls = %d", calls)
	}
}

func TestMapBackends(t *testing.T) {
	ctx := t.Context()
	schema := types.MapOf(types.StringType, types.OptionOf(types.NullType))
	items := []store.Entry[string, store.Option[any]]{
		{Key: "absent", Value: store.None[any]()},
		{Key: "null", Value: store.Some[any](nil)},
	}
	m := must(memory.NewMap(schema, items))
	items[0].Value = store.Some[any](nil)
	calls := 0
	keys := []string{"absent", "null"}
	g := must(generated.NewMap(schema, keys, func(_ context.Context, key string) (store.Option[any], error) {
		calls++
		if key == "absent" {
			return store.None[any](), nil
		}
		return store.Some[any](nil), nil
	}))
	keys[0] = "changed"
	for _, src := range []store.SizedMap[string, store.Option[any]]{m, g} {
		if src.Type() != schema || schema.Validate(src) != nil || must(src.Len(ctx)) != 2 {
			t.Fatal("lost map schema or length")
		}
		set := map[string]bool{}
		for key, err := range src.Keys(ctx) {
			if err != nil {
				t.Fatal(err)
			}
			set[key] = true
		}
		if !set["absent"] || !set["null"] {
			t.Fatal(set)
		}
		if _, err := store.Wrap(src).Lookup(ctx, int64(0)); err == nil {
			t.Fatal("accepted wrong key type")
		}
		if _, ok := must(src.Lookup(ctx, "missing")).Get(); ok || calls != 0 {
			t.Fatal("missing entry or key traversal evaluated a generator")
		}
		for _, key := range []string{"absent", "null"} {
			v, ok := must(src.Lookup(ctx, key)).Get()
			if !ok {
				t.Fatalf("missing key %s", key)
			}
			payload, present := v.Get()
			if payload != nil || present != (key == "null") {
				t.Fatalf("lost nested option for %s", key)
			}
		}
	}
	if calls != 2 {
		t.Fatalf("generator called %d times", calls)
	}
	snapshot := must(memory.Materialize(ctx, g))
	if len(entries(t, snapshot)) != 2 || calls != 4 || snapshot.Type() != schema {
		t.Fatal("materialization did not snapshot exactly one value per key")
	}
}

func TestCompositeKeys(t *testing.T) {
	ctx := t.Context()
	keyType := types.RecordOf(map[string]types.Type{"labels": types.TupleOf(types.StringType, types.StringType), "time": types.TimestampType})
	schema := types.MapOf(keyType, types.IntType)
	now := time.Now()
	k := types.Record{"labels": types.Tuple{"a", "bc"}, "time": now}
	same := map[string]any{"time": now.UTC(), "labels": types.Tuple{"a", "bc"}}
	other := types.Record{"labels": types.Tuple{"ab", "c"}, "time": now}
	gen := func(_ context.Context, key types.Record) (int64, error) {
		labels := key["labels"].(types.Tuple)
		v := int64(len(labels[0].(string)))
		labels[0] = "changed"
		return v, nil
	}
	if _, err := memory.NewMap(schema, []store.Entry[any, int64]{{Key: k}, {Key: same}}); err == nil {
		t.Fatal("duplicate record key accepted")
	}
	m := must(generated.NewMap(schema, []types.Record{k, other}, gen))
	k["labels"].(types.Tuple)[0] = "changed"
	for key, err := range m.Keys(ctx) {
		if err != nil {
			t.Fatal(err)
		}
		delete(key, "labels")
	}
	for range 2 {
		if v, ok := must(m.Lookup(ctx, same)).Get(); !ok || v != int64(1) {
			t.Fatal(v, ok)
		}
		if v, ok := must(m.Lookup(ctx, other)).Get(); !ok || v != int64(2) {
			t.Fatal(v, ok)
		}
	}
}

func TestValidationAndErrors(t *testing.T) {
	a := types.ArrayOf(types.IntType)
	m := types.MapOf(types.StringType, types.IntType)
	if _, err := memory.NewArray(a, []int{1}); err == nil {
		t.Fatal("accepted Go int")
	}
	if _, err := memory.NewMap(m, []store.Entry[string, string]{{Key: "x", Value: "bad"}}); err == nil {
		t.Fatal("accepted wrong value")
	}
	if _, err := memory.NewMap(m, []store.Entry[string, int64]{{Key: "x"}, {Key: "x"}}); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatal(err)
	}
	if _, err := memory.NewMap[float64, int64](types.MapOf(types.FloatType, types.IntType), nil); err == nil {
		t.Fatal("accepted unkeyable type")
	}
	if _, err := generated.NewArray(a, -1, func(context.Context, int) (int64, error) { return 0, nil }); err == nil {
		t.Fatal("accepted negative length")
	}
	bad := must(generated.NewMap(m, []string{"x"}, func(context.Context, string) (string, error) { return "bad", nil }))
	if _, err := bad.Lookup(t.Context(), "x"); err == nil {
		t.Fatal("wrong generated value accepted")
	}
	failure := errors.New("source failed")
	calls := 0
	src := must(generated.NewArray(a, 10, func(_ context.Context, i int) (int64, error) {
		calls++
		if i == 1 {
			return 0, failure
		}
		return int64(i), nil
	}))
	if result, err := memory.Materialize(t.Context(), src); !errors.Is(err, failure) || result != nil || calls != 2 {
		t.Fatalf("partial result %v, error %v after %d calls", result, err, calls)
	}
}

func TestCancellationAndEmptyCollections(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	a := must(generated.NewArray(types.ArrayOf(types.StringType), 0, func(context.Context, int) (string, error) { panic("unexpected read") }))
	m := must(memory.NewMap[string, int64](types.MapOf(types.StringType, types.IntType), nil))
	for _, c := range []store.Collection[any, any]{store.Wrap(a), store.Wrap(m)} {
		if len(entries(t, c)) != 0 || !c.Type().Valid() {
			t.Fatal("bad empty collection")
		}
		if _, err := json.Marshal(c); err == nil {
			t.Fatal("silently serialized a runtime collection")
		}
		count := 0
		for _, err := range c.Entries(ctx) {
			count++
			if !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		}
		if count != 1 {
			t.Fatal("expected one cancellation error")
		}
	}
}

func TestConcurrentLookup(t *testing.T) {
	m := must(generated.NewMap(types.MapOf(types.IntType, types.IntType), []int64{1}, func(_ context.Context, k int64) (int64, error) { return k, nil }))
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			v, err := m.Lookup(t.Context(), int64(1))
			if value, ok := v.Get(); err != nil || !ok || value != int64(1) {
				t.Error(value, ok, err)
			}
		})
	}
	wg.Wait()
}
