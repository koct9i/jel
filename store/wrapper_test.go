package store_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/generated"
	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

func TestWrapperOnDemand(t *testing.T) {
	ctx := t.Context()
	schema := types.ArrayOf(types.IntType)
	failure := errors.New("read failed")
	calls := 0
	a := must(generated.NewArray(schema, 2, func(_ context.Context, i int) (int64, error) {
		calls++
		if i == 1 {
			return 0, failure
		}
		return 7, nil
	}))
	w := store.Wrap(a)
	if w.Type() != schema || schema.Validate(w) != nil {
		t.Fatal("wrapper lost schema")
	}
	for _, key := range []any{nil, int(0), "x"} {
		if _, err := w.Lookup(ctx, key); err == nil {
			t.Fatalf("accepted key %v", key)
		}
	}
	if _, ok := must(w.Lookup(ctx, int64(2))).Get(); ok || calls != 0 {
		t.Fatalf("unexpected result or generator calls %d", calls)
	}
	for e, err := range w.Entries(ctx) {
		if err != nil || e.Key != int64(0) || e.Value != int64(7) {
			t.Fatal(e, err)
		}
		break
	}
	if calls != 1 {
		t.Fatalf("read %d values for first entry", calls)
	}
	if v, ok := must(w.Lookup(ctx, int64(0))).Get(); !ok || v != int64(7) {
		t.Fatal(v, ok)
	}
	if _, err := w.Lookup(ctx, int64(1)); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := w.Lookup(canceled, int64(0)); !errors.Is(err, context.Canceled) || calls != 3 {
		t.Fatal(err, calls)
	}
	if _, err := memory.Materialize(ctx, w); !errors.Is(err, failure) {
		t.Fatal(err)
	}
}

func TestWrapperNull(t *testing.T) {
	schema := types.MapOf(types.NullType, types.NullType)
	m := must(memory.NewMap(schema, []store.Entry[any, any]{{Key: nil, Value: nil}}))
	w := store.Wrap(m)
	if v, ok := must(w.Lookup(t.Context(), nil)).Get(); !ok || v != nil {
		t.Fatal(v, ok)
	}
	if _, err := w.Lookup(t.Context(), ""); err == nil {
		t.Fatal("accepted invalid key for null")
	}
}

func TestWrapperTraversalOnly(t *testing.T) {
	schema := types.MapOf(types.StringType, types.IntType)
	m := must(memory.NewMap(schema, []store.Entry[string, int64]{{Key: "a", Value: 2}}))
	src := struct {
		store.Collection[string, int64]
	}{m}
	w := store.Wrap(src)
	if err := schema.Validate(w); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Lookup(t.Context(), "a"); err == nil {
		t.Fatal("lookup succeeded on a traversal-only source")
	}
	want := []store.Entry[any, any]{{Key: "a", Value: int64(2)}}
	if got := entries(t, w); !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
}

func TestMaterializeArray(t *testing.T) {
	ctx := t.Context()
	schema := types.ArrayOf(types.StringType)
	a := must(memory.NewArray(schema, []string{"a", "b"}))
	snapshot := must(memory.Materialize(ctx, a))
	if got := must(snapshot.(store.Array[string]).At(ctx, 1)); got != "b" {
		t.Fatal(got)
	}
	w := store.Wrap(a)
	dynamic := must(memory.Materialize(ctx, w))
	if dynamic.Type() != schema || !reflect.DeepEqual(entries(t, dynamic), entries(t, w)) {
		t.Fatal("snapshot changed the wrapped array")
	}
	for _, view := range []store.Wrapper{w, dynamic.(store.Wrapper)} {
		if v, ok := must(view.Lookup(ctx, int64(1))).Get(); !ok || v != "b" {
			t.Fatal(v, ok)
		}
	}
}
