package ast

import (
	"fmt"
	"strings"
)

type typeKind uint8

const (
	kAny typeKind = iota
	kNever
	kInt
	kString
	kBool
	kNull
	kArray
	kRecord
)

// Type is an immutable semantic descriptor for the execution subset. It is
// distinct from TypeExpr, which stores unresolved type syntax.
type Type struct {
	kind   typeKind
	name   string
	fields map[string]*Type
	elem   *Type
}

// Primitive descriptors are shared. Treat these variables as read-only.
var (
	AnyType    = &Type{kind: kAny, name: "Any"}
	NeverType  = &Type{kind: kNever, name: "Never"}
	IntType    = &Type{kind: kInt, name: "Int"}
	StringType = &Type{kind: kString, name: "String"}
	BoolType   = &Type{kind: kBool, name: "Bool"}
	NullType   = &Type{kind: kNull, name: "Null"}
)

func ArrayOf(element *Type) *Type {
	return &Type{kind: kArray, name: "Array<" + element.String() + ">", elem: element}
}

// RecordOf copies fields to create a closed structural Record descriptor.
func RecordOf(fields map[string]*Type) *Type {
	copy := make(map[string]*Type, len(fields))
	parts := make([]string, 0, len(fields))
	for _, k := range sortedKeys(fields) {
		copy[k] = fields[k]
		parts = append(parts, k+": "+fields[k].String())
	}
	return &Type{kind: kRecord, name: "{" + strings.Join(parts, ", ") + "}", fields: copy}
}

func (t *Type) String() string {
	if t == nil {
		return "<nil>"
	}
	return t.name
}

func (t *Type) Name() string { return t.String() }

// Element returns the element type of an Array, or nil for other kinds.
func (t *Type) Element() *Type { return t.elem }

// Fields returns a copy of the field schema, or nil for non-Records.
func (t *Type) Fields() map[string]*Type {
	if t.fields == nil {
		return nil
	}
	out := make(map[string]*Type, len(t.fields))
	for k, v := range t.fields {
		out[k] = v
	}
	return out
}

// Equal compares structural types independently of allocation and field order.
func (t *Type) Equal(other *Type) bool {
	if t == nil || other == nil {
		return t == other
	}
	if t.kind != other.kind {
		return false
	}
	switch t.kind {
	case kArray:
		return t.elem.Equal(other.elem)
	case kRecord:
		if len(t.fields) != len(other.fields) {
			return false
		}
		for k, v := range t.fields {
			if x, found := other.fields[k]; !found || !v.Equal(x) {
				return false
			}
		}
	}
	return true
}

func validateType(t *Type, depth int) error {
	if t == nil {
		return fmt.Errorf("missing type descriptor")
	}
	if t.name == "" {
		return fmt.Errorf("uninitialized type descriptor")
	}
	if depth > maxDepth {
		return fmt.Errorf("type nesting exceeds %d", maxDepth)
	}
	switch t.kind {
	case kArray:
		return validateType(t.elem, depth+1)
	case kRecord:
		for _, k := range sortedKeys(t.fields) {
			if err := validateType(t.fields[k], depth+1); err != nil {
				return fmt.Errorf("field %q: %w", k, err)
			}
		}
	}
	return nil
}

// Validate checks the host representation against a descriptor. Int values use
// int64. Record and Array, as well as map[string]any and []any, are accepted.
func (t *Type) Validate(value Value) error {
	if err := validateType(t, 0); err != nil {
		return err
	}
	return validateValue(t, value, "$", 0)
}

func recordValue(v Value) (Record, bool) {
	switch v := v.(type) {
	case Record:
		return v, true
	case map[string]any:
		return Record(v), true
	}
	return nil, false
}

func arrayValue(v Value) (Array, bool) {
	switch v := v.(type) {
	case Array:
		return v, true
	case []any:
		return Array(v), true
	}
	return nil, false
}

func validateValue(t *Type, v Value, path string, depth int) error {
	if depth > maxDepth {
		return fmt.Errorf("%s: value nesting exceeds %d", path, maxDepth)
	}
	ok := false
	switch t.kind {
	case kAny:
		return nil
	case kInt:
		_, ok = v.(int64)
	case kString:
		_, ok = v.(string)
	case kBool:
		_, ok = v.(bool)
	case kNull:
		ok = v == nil
	case kArray:
		items, found := arrayValue(v)
		if found {
			for i, item := range items {
				if err := validateValue(t.elem, item, fmt.Sprintf("%s/%d", path, i), depth+1); err != nil {
					return err
				}
			}
			return nil
		}
	case kRecord:
		r, found := recordValue(v)
		if found {
			for _, k := range sortedKeys(t.fields) {
				x, found := r[k]
				if !found {
					return fmt.Errorf("%s: missing field %q", path, k)
				}
				if err := validateValue(t.fields[k], x, pointer(path, k), depth+1); err != nil {
					return err
				}
			}
			for _, k := range sortedKeys(r) {
				if _, found := t.fields[k]; !found {
					return fmt.Errorf("%s: unknown field %q in closed Record", path, k)
				}
			}
			return nil
		}
	}
	if !ok {
		return fmt.Errorf("%s: expected %s, got %T", path, t, v)
	}
	return nil
}
