// Package store defines storage-independent interfaces for Jel values.
// Go type parameters describe the representation. Type supplies the Jel schema.
package store

import (
	"context"
	"errors"
	"iter"

	"github.com/koct9i/jel/types"
)

type Value interface {
	Type() types.Type
}

// Scalar provides one typed value per read. A successful Get returns the
// Go representation of the declared Jel type.
type Scalar[V any] interface {
	Value
	Get(context.Context) (V, error)
}

// Entry carries an int64 position for Lists or a declared key for Maps.
type Entry[K, V any] = types.Entry[K, V]

// Enumerable starts a fresh traversal on each call. Producers stop after
// the first error or when the consumer returns false from yield.
type Enumerable[K, V any] interface {
	Entries(context.Context) iter.Seq2[Entry[K, V], error]
}

type Sized interface {
	Len(context.Context) (int, error)
}

type Lookup[K, V any] interface {
	Lookup(context.Context, K) (Opt[V], error)
}

type Collection[K, V any] interface {
	Value
	Enumerable[K, V]
}

type List[V any] interface {
	Collection[int64, V]
	Sized
	Lookup[int64, V]
	At(context.Context, int) (V, error)
}

// Map has finite support. Keys must not fetch associated values.
type Map[K, V any] interface {
	Collection[K, V]
	Lookup[K, V]
	Keys(context.Context) iter.Seq2[K, error]
}

// SizedMap also knows its cardinality without fetching values.
type SizedMap[K, V any] interface {
	Map[K, V]
	Sized
}

// Opt distinguishes missing entries from present values, including null
// and another Opt. The zero value is None.
type Opt[V any] struct {
	value   V
	present bool
}

func Some[V any](v V) Opt[V]    { return Opt[V]{value: v, present: true} }
func None[V any]() Opt[V]       { return Opt[V]{} }
func (o Opt[V]) Get() (V, bool) { return o.value, o.present }

// OptValue exposes the payload to Jel schema validation.
func (o Opt[V]) OptValue() (any, bool) { return o.value, o.present }

func (Opt[V]) MarshalJSON() ([]byte, error) {
	return nil, errors.New("explicit encoding required for opt")
}
