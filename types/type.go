// Package types defines Jel runtime type descriptors, type resolution and
// compatibility rules. It depends only on the Go standard library.
package types

import "fmt"

// Kind identifies a primitive type or a family of composite types.
type Kind string

const (
	KindUnresolved      Kind = "Unresolved"
	KindInvalid         Kind = "Invalid"
	KindAny             Kind = "Any"
	KindNever           Kind = "Never"
	KindNull            Kind = "Null"
	KindUnit            Kind = "Unit"
	KindBool            Kind = "Bool"
	KindInt             Kind = "Int"
	KindFloat           Kind = "Float"
	KindDecimal         Kind = "Decimal"
	KindNumber          Kind = "Number"
	KindString          Kind = "String"
	KindTimestamp       Kind = "Timestamp"
	KindDuration        Kind = "Duration"
	KindType            Kind = "Type"
	KindRecord          Kind = "Record"
	KindArray           Kind = "Array"
	KindBag             Kind = "Bag"
	KindTuple           Kind = "Tuple"
	KindMap             Kind = "Map"
	KindOption          Kind = "Option"
	KindFunction        Kind = "Function"
	KindPartialFunction Kind = "PartialFunction"
	KindUnion           Kind = "|"
	KindIntersection    Kind = "&"
	KindNominal         Kind = "Nominal"
)

// Type is an immutable Jel descriptor. Constructors return concrete descriptors
// and the resolver returns Type. Use Equal for semantic equality.
// Every Type argument must be non-nil, including the underlying pointer.
// Passing nil is a programming error and panics.
type Type interface {
	fmt.Stringer
	Kind() Kind
	Name() string
	// Valid reports whether the entire descriptor is a usable Jel type.
	// Check returns the diagnostic for an invalid descriptor.
	Valid() bool
	Check() error
	Validate(any) error
	Keyable() bool
	Equal(Type) bool
	AssignableTo(Type) bool

	// Single-type accessors return InvalidType for absent properties.
	Args() []Type
	Element() Type
	Key() Type
	Value() Type
	Representation() Type
	Field(string) Type
	Fields() map[string]Type

	assignTo(dst Type) bool
	assignFrom(src Type) bool
	check(depth int) error
	validate(value any, path string) error
}

// descriptor provides the shared operations for an exact descriptor D.
// Go embedding promotes methods but does not dispatch back to the embedding
// type. construct binds the receiver once so the shared operations can call
// the concrete type's check, validate and display methods.
type descriptor[D Type] struct {
	self D
	kind Kind
}

func construct[D interface {
	Type
	bind(D, Kind)
}](d D, kind Kind) D {
	d.bind(d, kind)
	return d
}

func (d *descriptor[D]) bind(self D, kind Kind) { d.self, d.kind = self, kind }
func (d *descriptor[D]) Kind() Kind             { return d.kind }
func (d *descriptor[D]) Name() string {
	if d.kind == "" {
		return "<invalid>"
	}
	return d.self.String()
}
func (d *descriptor[D]) String() string          { return string(d.kind) }
func (d *descriptor[D]) Args() []Type            { return nil }
func (d *descriptor[D]) Element() Type           { return InvalidType }
func (d *descriptor[D]) Key() Type               { return InvalidType }
func (d *descriptor[D]) Value() Type             { return InvalidType }
func (d *descriptor[D]) Representation() Type    { return InvalidType }
func (d *descriptor[D]) Field(string) Type       { return InvalidType }
func (d *descriptor[D]) Fields() map[string]Type { return nil }
func (d *descriptor[D]) Keyable() bool           { return false }
func (d *descriptor[D]) check(int) error         { return nil }
func (d *descriptor[D]) Check() error {
	if d.kind == "" {
		return fmt.Errorf("uninitialized type descriptor")
	}
	return d.self.check(0)
}
func (d *descriptor[D]) Valid() bool { return d.Check() == nil }

func (d *descriptor[D]) Equal(other Type) bool {
	if other.Kind() != d.kind || d.kind == "" {
		return false
	}
	_, ok := other.(D)
	return ok
}

func (d *descriptor[D]) Validate(value any) error {
	if err := d.Check(); err != nil {
		return err
	}
	return validateValue(d.self, value, "$")
}

func (d *descriptor[D]) validate(_ any, path string) error {
	return fmt.Errorf("%s: host validation is not implemented for %s", path, d.self)
}

// Runtime descriptors cannot be represented losslessly as ordinary JSON.
func (d descriptor[D]) MarshalJSON() ([]byte, error) {
	return nil, fmt.Errorf("cannot encode a runtime type descriptor as JSON data")
}

const maxDepth = 512

// Unresolved represents a pending type annotation or inference result.
type Unresolved struct{ assignment[*Unresolved] }

// Invalid represents a failed lookup or an absent type property.
type Invalid struct{ assignment[*Invalid] }

// These compiler states cannot be declared in a Jel schema.
var (
	UnresolvedType Type = construct(&Unresolved{}, KindUnresolved)
	InvalidType    Type = construct(&Invalid{}, KindInvalid)
)

func (*Unresolved) check(int) error { return fmt.Errorf("unresolved type") }
func (*Invalid) check(int) error    { return fmt.Errorf("invalid type") }

// Valid reports whether t is a usable Jel type.
func Valid(t Type) bool { return t.Valid() }

// Check returns the schema diagnostic for t.
func Check(t Type) error { return t.Check() }

// requireType checks the caller contract without validating the schema.
// Accessing the embedded descriptor panics for both nil interfaces and
// typed nil pointers, while allowing explicit placeholders.
func requireType(t Type) Type {
	t.Kind()
	return t
}

func check(t Type, depth int) error {
	if t.Kind() == "" {
		return fmt.Errorf("uninitialized type descriptor")
	}
	if depth >= maxDepth {
		return fmt.Errorf("type nesting exceeds %d", maxDepth)
	}
	return t.check(depth)
}

func checkArgs(kind Kind, depth int, args ...Type) error {
	for i, arg := range args {
		if err := check(arg, depth+1); err != nil {
			return fmt.Errorf("%s argument %d: %w", kind, i+1, err)
		}
	}
	return nil
}
