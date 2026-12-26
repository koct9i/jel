package types

import (
	"context"
	"fmt"
)

// IsScalar reports whether t describes a primitive value or a nominal type
// with a scalar representation.
func IsScalar(t Type) bool {
	for t.Kind() == KindNominal {
		t = t.Representation()
	}
	_, ok := t.(interface{ isScalar() })
	return ok
}

// ScalarView exposes a single value on demand. The provider guarantees that
// each successful Get returns a Go representation of the declared type.
type ScalarView interface {
	Type() Type
	Get(context.Context) (any, error)
}

// AsScalar obtains a view without reading the value.
func AsScalar(v any) (ScalarView, bool) { return asView[ScalarView](v) }

// validateValue checks storage-backed scalars by schema at any nesting depth.
func validateValue(want Type, v any, path string) error {
	if s, ok := AsScalar(v); ok {
		actual := s.Type()
		if !IsScalar(actual) || !actual.AssignableTo(want) {
			return fmt.Errorf("%s: expected %s, got scalar with schema %s", path, want, actual)
		}
		return nil
	}
	return want.validate(v, path)
}
