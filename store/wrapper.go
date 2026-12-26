package store

import (
	"context"
	"fmt"
	"iter"

	"github.com/koct9i/jel/types"
)

// Wrapper provides a common view of collections with different Go types.
// Lookup returns an error if the source only supports traversal.
type Wrapper interface {
	Collection[any, any]
	Lookup[any, any]
}

type wrapper[K, V any] struct {
	src Collection[K, V]
}

// Wrap adapts entries on demand without copying storage or reading any values.
func Wrap[K, V any](src Collection[K, V]) Wrapper {
	w := wrapper[K, V]{src}
	if m, ok := src.(Map[K, V]); ok {
		return mapWrapper[K, V]{w, m.Keys}
	}
	return w
}

// Keep key traversal available for support checks without reading payloads.
type mapWrapper[K, V any] struct {
	wrapper[K, V]
	keys func(context.Context) iter.Seq2[K, error]
}

func (w mapWrapper[K, V]) Keys(ctx context.Context) iter.Seq2[any, error] {
	return func(yield func(any, error) bool) {
		for k, err := range w.keys(ctx) {
			if !yield(k, err) || err != nil {
				return
			}
		}
	}
}

func (w wrapper[K, V]) Type() types.Type { return w.src.Type() }

func (w wrapper[K, V]) Entries(ctx context.Context) iter.Seq2[Entry[any, any], error] {
	return func(yield func(Entry[any, any], error) bool) {
		for e, err := range w.src.Entries(ctx) {
			if err != nil {
				yield(Entry[any, any]{}, err)
				return
			}
			if !yield(Entry[any, any]{Key: e.Key, Value: e.Value}, nil) {
				return
			}
		}
	}
}

// Lookup checks the dynamic key before invoking the typed backend.
func (w wrapper[K, V]) Lookup(ctx context.Context, key any) (Option[any], error) {
	if err := ctx.Err(); err != nil {
		return None[any](), err
	}
	src, ok := w.src.(Lookup[K, V])
	if !ok {
		return None[any](), fmt.Errorf("%s does not support lookup", w.Type())
	}
	k, ok := key.(K)
	// A nil interface fails a type assertion even when K is any.
	if !ok && (key != nil || any(k) != nil) {
		return None[any](), fmt.Errorf("unexpected key %T for %s", key, w.Type())
	}
	result, err := src.Lookup(ctx, k)
	if err != nil {
		return None[any](), err
	}
	v, found := result.Get()
	if !found {
		return None[any](), nil
	}
	return Some[any](v), nil
}

func (w wrapper[K, V]) MarshalJSON() ([]byte, error) {
	return nil, fmt.Errorf("explicit encoding required for %s", w.Type())
}

// WrapScalar exposes typed reads to dynamic consumers without fetching a value.
func WrapScalar[V any](src Scalar[V]) Scalar[any] { return scalarWrapper[V]{src} }

type scalarWrapper[V any] struct {
	src Scalar[V]
}

func (w scalarWrapper[V]) Type() types.Type { return w.src.Type() }

func (w scalarWrapper[V]) Get(ctx context.Context) (any, error) {
	v, err := w.src.Get(ctx)
	if err != nil {
		return nil, err
	}
	return v, nil
}

func (w scalarWrapper[V]) MarshalJSON() ([]byte, error) {
	return nil, fmt.Errorf("explicit encoding required for %s", w.Type())
}
