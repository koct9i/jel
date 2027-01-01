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

func (*scalarType[D]) Scalar() bool { return true }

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
type Str struct{ keyScalar[*Str, string] }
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
type None struct{ scalarType[*None] }
type Number struct{ scalarType[*Number] }
type MetaType struct{ scalarType[*MetaType] }

// Shared primitives are exposed as Type so a variable initialized from one
// can subsequently hold a different Jel type. Treat them as read-only.
var (
	AnyType       Type = construct(&Any{}, KindAny)
	NoneType      Type = construct(&None{}, KindNone)
	NullType      Type = construct(&Null{}, KindNull)
	BoolType      Type = construct(&Bool{}, KindBool)
	IntType       Type = construct(&Int{}, KindInt)
	FloatType     Type = construct(&Float{}, KindFloat)
	DecimalType   Type = construct(&Decimal{}, KindDecimal)
	NumberType    Type = construct(&Number{}, KindNumber)
	StrType       Type = construct(&Str{}, KindStr)
	TimestampType Type = construct(&Timestamp{}, KindTimestamp)
	DurationType  Type = construct(&Duration{}, KindDuration)
	TypeType      Type = construct(&MetaType{}, KindType)
)

func (*Any) assignFrom(Type) bool    { return true }
func (*None) assignTo(dst Type) bool { return dst.Kind() == KindNone || dst.Kind() == KindOpt }

func (*Any) validate(any, string) error { return nil }
func (*Int) Keyable() bool              { return true }
func (*Null) Keyable() bool             { return true }
func (*MetaType) Keyable() bool         { return true }
func (t *Null) validate(v any, path string) error {
	if v != nil {
		return mismatch(path, t, v)
	}
	return nil
}

// NoneValue represents absence, independently of the payload of an Opt.
type NoneValue struct{}

func (NoneValue) OptValue() (any, bool) { return nil, false }
func (NoneValue) MarshalJSON() ([]byte, error) {
	return nil, fmt.Errorf("explicit encoding required for none")
}

func (t *None) validate(v any, path string) error {
	if opt, ok := v.(interface{ OptValue() (any, bool) }); ok {
		if _, present := opt.OptValue(); !present {
			return nil
		}
	}
	return mismatch(path, t, v)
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
		if !actual.Scalar() || !actual.AssignableTo(want) {
			return fmt.Errorf("%s: expected %s, got scalar with schema %s", path, want, actual)
		}
		return nil
	}
	return want.validate(v, path)
}
