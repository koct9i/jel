// Package memory stores Jel scalars and finite collections in Go memory.
// Constructors copy container storage and all keys. Callers must keep
// payloads immutable.
package memory

import (
	"context"
	"fmt"
	"slices"

	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/internal/collection"
	"github.com/koct9i/jel/store/internal/scalar"
	"github.com/koct9i/jel/types"
)

// NewScalar validates value once and stores it for subsequent reads.
func NewScalar[V any](schema types.Type, value V) (store.Scalar[V], error) {
	return scalar.New(schema, value)
}

// NewArray checks every element against the supplied Array schema.
func NewArray[V any](schema types.Type, items []V) (store.Array[V], error) {
	items = slices.Clone(items)
	a, err := collection.NewArray(schema, len(items), func(_ context.Context, i int) (V, error) {
		return items[i], nil
	})
	if err != nil {
		return nil, err
	}
	for i, item := range items {
		if err := schema.Element().Validate(item); err != nil {
			return nil, fmt.Errorf("array index %d: %w", i, err)
		}
	}
	return a, nil
}

// NewMap checks keys and values against a Map schema and rejects duplicate keys.
func NewMap[K, V any](schema types.Type, entries []store.Entry[K, V]) (store.SizedMap[K, V], error) {
	keys := make([]K, len(entries))
	items := make([]V, len(entries))
	for i, e := range entries {
		keys[i], items[i] = e.Key, e.Value
	}
	m, err := collection.NewMap(schema, keys, func(_ context.Context, i int, _ K) (V, error) {
		return items[i], nil
	})
	if err != nil {
		return nil, err
	}
	for i, item := range items {
		if err := schema.Value().Validate(item); err != nil {
			return nil, fmt.Errorf("map entry %d: %w", i, err)
		}
	}
	return m, nil
}

// Materialize reads one collection layer into memory. On failure the partial
// result is discarded. Nested collection values retain their own storage.
func Materialize[K, V any](ctx context.Context, src store.Collection[K, V]) (store.Collection[K, V], error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	schema := src.Type()
	switch schema.Kind() {
	case types.KindArray:
		var items []V
		for entry, err := range src.Entries(ctx) {
			if err != nil {
				return nil, err
			}
			if any(entry.Key) != int64(len(items)) {
				return nil, fmt.Errorf("expected array index %d, got %v", len(items), entry.Key)
			}
			items = append(items, entry.Value)
		}
		a, err := NewArray(schema, items)
		if err != nil {
			return nil, err
		}
		if typed, ok := a.(store.Collection[K, V]); ok {
			return typed, nil
		}
		// Wrapped arrays expose their positions through the dynamic key type.
		if view, ok := store.Wrap(a).(store.Collection[K, V]); ok {
			return view, nil
		}
		return nil, fmt.Errorf("expected int64 array keys")
	case types.KindMap:
		var entries []store.Entry[K, V]
		for entry, err := range src.Entries(ctx) {
			if err != nil {
				return nil, err
			}
			entries = append(entries, entry)
		}
		return NewMap(schema, entries)
	default:
		return nil, fmt.Errorf("cannot materialize %s", schema)
	}
}
