package types

import (
	"encoding/json"
	"time"
)

// Native ties a Jel descriptor to its Go representation for typed operations.
// Use the handles below or derive a distinct nominal declaration from one.
type Native[T any] struct{ typ Type }

func (n Native[T]) Type() Type { return n.typ }

// Nominal preserves the Go representation and creates a fresh Jel identity.
func (n Native[T]) Nominal(name string) Native[T] {
	return Native[T]{Nominal(name, n.typ)}
}

var (
	IntNative       = Native[int64]{IntType}
	FloatNative     = Native[float64]{FloatType}
	BoolNative      = Native[bool]{BoolType}
	StringNative    = Native[string]{StringType}
	DurationNative  = Native[time.Duration]{DurationType}
	TimestampNative = Native[time.Time]{TimestampType}
	DecimalNative   = Native[json.Number]{DecimalType}
	UnitNative      = Native[struct{}]{UnitType}
)
