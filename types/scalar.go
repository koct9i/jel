package types

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// scalarType marks descriptors whose values can be read as a single scalar.
type scalarType[D Type] struct{ assignment[D] }

func (*scalarType[D]) isScalar() {}

// scalar associates an exact Jel descriptor D with its Go representation V.
type scalar[D Type, V any] struct{ scalarType[D] }

func (s *scalar[D, V]) validate(v any, path string) error {
	if _, ok := v.(V); !ok {
		return mismatch(path, s.self, v)
	}
	return nil
}

// Only scalar types with stable, exact key equality embed keyScalar.
type keyScalar[D Type, V any] struct{ scalar[D, V] }

func (*keyScalar[D, V]) Keyable() bool { return true }

// Numeric scalars widen to Number without converting between representations.
type numericScalar[D Type, V any] struct{ scalar[D, V] }

func (s *numericScalar[D, V]) assignTo(dst Type) bool {
	return dst.Kind() == KindNumber || s.self.Equal(dst)
}

type Int struct{ numericScalar[*Int, int64] }
type Bool struct{ keyScalar[*Bool, bool] }
type String struct{ keyScalar[*String, string] }
type Unit struct{ keyScalar[*Unit, struct{}] }
type Timestamp struct {
	keyScalar[*Timestamp, time.Time]
}
type Duration struct {
	keyScalar[*Duration, time.Duration]
}
type Float struct{ numericScalar[*Float, float64] }
type Decimal struct {
	numericScalar[*Decimal, json.Number]
}
type Null struct{ scalarType[*Null] }
type Any struct{ assignment[*Any] }
type Never struct{ assignment[*Never] }
type Number struct{ scalarType[*Number] }
type MetaType struct{ scalarType[*MetaType] }

// Shared primitives are exposed as Type so a variable initialized from one
// can subsequently hold a different Jel type. Treat them as read-only.
var (
	AnyType       Type = construct(&Any{}, KindAny)
	NeverType     Type = construct(&Never{}, KindNever)
	NullType      Type = construct(&Null{}, KindNull)
	UnitType      Type = construct(&Unit{}, KindUnit)
	BoolType      Type = construct(&Bool{}, KindBool)
	IntType       Type = construct(&Int{}, KindInt)
	FloatType     Type = construct(&Float{}, KindFloat)
	DecimalType   Type = construct(&Decimal{}, KindDecimal)
	NumberType    Type = construct(&Number{}, KindNumber)
	StringType    Type = construct(&String{}, KindString)
	TimestampType Type = construct(&Timestamp{}, KindTimestamp)
	DurationType  Type = construct(&Duration{}, KindDuration)
	TypeType      Type = construct(&MetaType{}, KindType)
)

func (*Any) assignFrom(Type) bool { return true }
func (*Never) assignTo(Type) bool { return true }

func (*Any) validate(any, string) error            { return nil }
func (t *Never) validate(v any, path string) error { return mismatch(path, t, v) }
func (*Int) Keyable() bool                         { return true }
func (*Null) Keyable() bool                        { return true }
func (t *Null) validate(v any, path string) error {
	if v != nil {
		return mismatch(path, t, v)
	}
	return nil
}

func (t *Decimal) validate(v any, path string) error {
	n, ok := v.(json.Number)
	if !ok || len(n) == 0 || !(n[0] == '-' || n[0] >= '0' && n[0] <= '9') ||
		strings.TrimSpace(string(n)) != string(n) || !json.Valid([]byte(n)) {
		return mismatch(path, t, v)
	}
	return nil
}

func (t *Number) validate(v any, path string) error {
	switch v.(type) {
	case int64, float64:
		return nil
	case json.Number:
		return DecimalType.validate(v, path)
	}
	return mismatch(path, t, v)
}

func (t *MetaType) validate(v any, path string) error {
	desc, ok := v.(Type)
	if !ok {
		return mismatch(path, t, v)
	}
	if err := desc.Check(); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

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
