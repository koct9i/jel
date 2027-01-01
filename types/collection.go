package types

import (
	"context"
	"fmt"
	"iter"
)

// Entry is the host representation of a keyed collection member.
type Entry[K, V any] struct {
	Key   K
	Value V
}

// CollectionView is the untyped host boundary used by the evaluator.
// A provider guarantees its schema as elements are read.
type CollectionView interface {
	Type() Type
	Entries(context.Context) iter.Seq2[Entry[any, any], error]
}

// AsCollection obtains a view without reading any entries.
func AsCollection(v any) (CollectionView, bool) {
	return asView[CollectionView](v)
}

func validateCollection(want Type, c CollectionView, path string) error {
	actual := c.Type()
	if actual.Kind() != want.Kind() || !actual.AssignableTo(want) {
		return fmt.Errorf("%s: expected %s, got %s", path, want, actual)
	}
	return nil
}

func (t *MapType) validate(v any, path string) error {
	c, ok := AsCollection(v)
	if !ok {
		return mismatch(path, t, v)
	}
	return validateCollection(t, c, path)
}

// OptView exposes presence independently of the payload's Go representation.
type OptView interface{ OptValue() (any, bool) }

func (t *OptType) validate(v any, path string) error {
	o, ok := v.(OptView)
	if !ok {
		return mismatch(path, t, v)
	}
	if item, present := o.OptValue(); present {
		return validateValue(t.Element(), item, path+"/some")
	}
	return nil
}

// Tuple is a fixed-length positional product, distinct from a List.
type Tuple []any

func (t *TupleType) validate(v any, path string) error {
	items, ok := v.(Tuple)
	if !ok || len(items) != len(t.args) {
		return mismatch(path, t, v)
	}
	for i, item := range items {
		if err := validateValue(t.args[i], item, fmt.Sprintf("%s/%d", path, i)); err != nil {
			return err
		}
	}
	return nil
}
