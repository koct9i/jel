// Package collection implements finite collection access shared by the
// in-memory and generated backends.
package collection

import (
	"context"
	"fmt"
	"iter"

	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/types"
)

type finite struct {
	schema types.Type
	size   int
}

func (f finite) Type() types.Type { return f.schema }
func (f finite) Len(ctx context.Context) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return f.size, nil
}

func (f finite) MarshalJSON() ([]byte, error) {
	return nil, fmt.Errorf("explicit encoding required for %s", f.schema)
}

// Traverse stops at the first error, including cancellation on an empty input.
func traverse[T any](ctx context.Context, n int, read func(int) (T, error)) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		var zero T
		if err := ctx.Err(); err != nil {
			yield(zero, err)
			return
		}
		for i := range n {
			v, err := read(i)
			if err != nil {
				yield(zero, err)
				return
			}
			if !yield(v, nil) {
				return
			}
		}
	}
}

type array[V any] struct {
	finite
	read func(context.Context, int) (V, error)
}

func NewArray[V any](schema types.Type, n int, read func(context.Context, int) (V, error)) (store.Array[V], error) {
	if schema.Kind() != types.KindArray {
		return nil, fmt.Errorf("expected Array schema, got %s", schema)
	}
	if err := schema.Check(); err != nil {
		return nil, err
	}
	if n < 0 {
		return nil, fmt.Errorf("negative Array length %d", n)
	}
	return &array[V]{finite{schema, n}, read}, nil
}

func (a *array[V]) Untyped() types.CollectionView { return store.Wrap(a) }

func (a *array[V]) At(ctx context.Context, i int) (V, error) {
	var zero V
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if i < 0 || i >= a.size {
		return zero, fmt.Errorf("index %d outside Array of length %d", i, a.size)
	}
	v, err := a.read(ctx, i)
	if err != nil {
		return zero, fmt.Errorf("Array index %d: %w", i, err)
	}
	return v, ctx.Err()
}

func (a *array[V]) Lookup(ctx context.Context, i int64) (store.Option[V], error) {
	if err := ctx.Err(); err != nil {
		return store.None[V](), err
	}
	if i < 0 || i >= int64(a.size) {
		return store.None[V](), nil
	}
	v, err := a.At(ctx, int(i))
	if err != nil {
		return store.None[V](), err
	}
	return store.Some(v), nil
}

func (a *array[V]) Entries(ctx context.Context) iter.Seq2[store.Entry[int64, V], error] {
	return traverse(ctx, a.size, func(i int) (store.Entry[int64, V], error) {
		v, err := a.At(ctx, i)
		return store.Entry[int64, V]{Key: int64(i), Value: v}, err
	})
}

type keyed[K, V any] struct {
	finite
	keys  []K
	index map[string]int
	read  func(context.Context, int, K) (V, error)
}

func NewMap[K, V any](schema types.Type, keys []K, read func(context.Context, int, K) (V, error)) (store.SizedMap[K, V], error) {
	if schema.Kind() != types.KindMap {
		return nil, fmt.Errorf("expected Map schema, got %s", schema)
	}
	if err := schema.Check(); err != nil {
		return nil, err
	}
	m := &keyed[K, V]{
		finite: finite{schema, len(keys)},
		keys:   make([]K, len(keys)),
		index:  make(map[string]int, len(keys)),
		read:   read,
	}
	for i, k := range keys {
		id, err := keyID(schema.Key(), k)
		if err != nil {
			return nil, fmt.Errorf("Map key %d: %w", i, err)
		}
		if prev, exists := m.index[id]; exists {
			return nil, fmt.Errorf("duplicate Map key at entries %d and %d", prev, i)
		}
		m.index[id] = i
		m.keys[i] = cloneKey(k)
	}
	return m, nil
}

func (m *keyed[K, V]) Untyped() types.CollectionView { return store.Wrap(m) }

func (m *keyed[K, V]) Keys(ctx context.Context) iter.Seq2[K, error] {
	return traverse(ctx, m.size, func(i int) (K, error) {
		return cloneKey(m.keys[i]), ctx.Err()
	})
}

func (m *keyed[K, V]) value(ctx context.Context, i int) (V, error) {
	var zero V
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	v, err := m.read(ctx, i, cloneKey(m.keys[i]))
	if err != nil {
		return zero, fmt.Errorf("Map entry %d: %w", i, err)
	}
	return v, ctx.Err()
}

func (m *keyed[K, V]) Entries(ctx context.Context) iter.Seq2[store.Entry[K, V], error] {
	return traverse(ctx, m.size, func(i int) (store.Entry[K, V], error) {
		v, err := m.value(ctx, i)
		return store.Entry[K, V]{Key: cloneKey(m.keys[i]), Value: v}, err
	})
}

func (m *keyed[K, V]) Lookup(ctx context.Context, key K) (store.Option[V], error) {
	if err := ctx.Err(); err != nil {
		return store.None[V](), err
	}
	id, err := keyID(m.schema.Key(), key)
	if err != nil {
		return store.None[V](), err
	}
	i, ok := m.index[id]
	if !ok {
		return store.None[V](), nil
	}
	v, err := m.value(ctx, i)
	if err != nil {
		return store.None[V](), err
	}
	return store.Some(v), nil
}
