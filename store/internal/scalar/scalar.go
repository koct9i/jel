// Package scalar shares schema checks and scalar access across stores.
package scalar

import (
	"context"
	"fmt"

	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/types"
)

type scalar[V any] struct {
	schema   types.Type
	value    V
	generate func(context.Context) (V, error)
}

func check(schema types.Type) error {
	if err := schema.Check(); err != nil {
		return err
	}
	if !types.IsScalar(schema) {
		return fmt.Errorf("expected scalar schema, got %s", schema)
	}
	return nil
}

func validate(schema types.Type, v any) error {
	if _, ok := types.AsScalar(v); ok {
		return fmt.Errorf("expected a %s payload, got a scalar provider", schema)
	}
	return schema.Validate(v)
}

func New[V any](schema types.Type, value V) (store.Scalar[V], error) {
	if err := check(schema); err != nil {
		return nil, err
	}
	if err := validate(schema, value); err != nil {
		return nil, err
	}
	return &scalar[V]{schema: schema, value: value}, nil
}

func Generate[V any](schema types.Type, generate func(context.Context) (V, error)) (store.Scalar[V], error) {
	if err := check(schema); err != nil {
		return nil, err
	}
	if generate == nil {
		return nil, fmt.Errorf("missing scalar generator")
	}
	return &scalar[V]{schema: schema, generate: generate}, nil
}

func (s *scalar[V]) Type() types.Type          { return s.schema }
func (s *scalar[V]) Untyped() types.ScalarView { return store.WrapScalar(s) }

func (s *scalar[V]) Get(ctx context.Context) (V, error) {
	var zero V
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if s.generate == nil {
		return s.value, nil
	}
	v, err := s.generate(ctx)
	if err != nil {
		return zero, err
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if err := validate(s.schema, v); err != nil {
		return zero, err
	}
	return v, nil
}

func (s *scalar[V]) MarshalJSON() ([]byte, error) {
	return nil, fmt.Errorf("explicit encoding required for %s", s.schema)
}
