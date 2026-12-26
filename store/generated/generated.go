// Package generated computes scalars and collection members on demand.
// Generators must give repeatable results for a fixed input and support
// concurrent reads. The store never caches results or starts background work.
package generated

import (
	"context"
	"fmt"

	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/internal/collection"
	"github.com/koct9i/jel/store/internal/scalar"
	"github.com/koct9i/jel/types"
)

// NewScalar calls generate and validates the result on each Get.
func NewScalar[V any](schema types.Type, generate func(context.Context) (V, error)) (store.Scalar[V], error) {
	return scalar.Generate(schema, generate)
}

// NewArray creates a positional Array with n elements and constant storage.
// Each successful access invokes generate once and validates its result.
func NewArray[V any](schema types.Type, n int, generate func(context.Context, int) (V, error)) (store.Array[V], error) {
	if generate == nil {
		return nil, fmt.Errorf("missing Array generator")
	}
	return collection.NewArray(schema, n, func(ctx context.Context, i int) (V, error) {
		item, err := generate(ctx, i)
		if err != nil {
			return item, err
		}
		return item, schema.Element().Validate(item)
	})
}

// NewMap snapshots a finite key set. Only reads of present entries invoke
// generate, which receives the stored key and must return a value of V.
func NewMap[K, V any](schema types.Type, keys []K, generate func(context.Context, K) (V, error)) (store.SizedMap[K, V], error) {
	if generate == nil {
		return nil, fmt.Errorf("missing Map generator")
	}
	return collection.NewMap(schema, keys, func(ctx context.Context, _ int, key K) (V, error) {
		item, err := generate(ctx, key)
		if err != nil {
			return item, err
		}
		return item, schema.Value().Validate(item)
	})
}
