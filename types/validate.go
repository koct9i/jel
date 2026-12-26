package types

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Array and Record are the named host containers accepted alongside []any
// and map[string]any.
type Array []any
type Record map[string]any

func AsRecord(v any) (Record, bool) {
	switch v := v.(type) {
	case Record:
		return v, true
	case map[string]any:
		return Record(v), true
	}
	return nil, false
}

func AsArray(v any) (Array, bool) {
	switch v := v.(type) {
	case Array:
		return v, true
	case []any:
		return Array(v), true
	}
	return nil, false
}

// Built-in stores can supply an untyped view of their typed reads.
func asView[T any](v any) (T, bool) {
	if view, ok := v.(T); ok {
		return view, true
	}
	if src, ok := v.(interface{ Untyped() T }); ok {
		return src.Untyped(), true
	}
	var zero T
	return zero, false
}

func mismatch(path string, t Type, v any) error {
	return fmt.Errorf("%s: expected %s, got %T", path, t, v)
}

func (t *ArrayType) validate(v any, path string) error {
	if c, ok := AsCollection(v); ok {
		return validateCollection(t, c, path)
	}
	items, found := AsArray(v)
	if !found {
		return mismatch(path, t, v)
	}
	for i, item := range items {
		if err := validateValue(t.Element(), item, fmt.Sprintf("%s/%d", path, i)); err != nil {
			return err
		}
	}
	return nil
}

func (t *RecordType) validate(v any, path string) error {
	r, found := AsRecord(v)
	if !found {
		return mismatch(path, t, v)
	}
	for _, k := range slices.Sorted(maps.Keys(t.fields)) {
		x, found := r[k]
		if !found {
			return fmt.Errorf("%s: missing field %q", path, k)
		}
		label := strings.ReplaceAll(strings.ReplaceAll(k, "~", "~0"), "/", "~1")
		if err := validateValue(t.fields[k], x, path+"/"+label); err != nil {
			return err
		}
	}
	for _, k := range slices.Sorted(maps.Keys(r)) {
		if _, found := t.fields[k]; !found {
			return fmt.Errorf("%s: unknown field %q in closed Record", path, k)
		}
	}
	return nil
}

func (t *NominalType) validate(v any, path string) error {
	return t.representation.validate(v, path)
}

func (t *UnionType) validate(v any, path string) error {
	for _, m := range t.args {
		if m.validate(v, path) == nil {
			return nil
		}
	}
	return mismatch(path, t, v)
}

func (t *IntersectionType) validate(v any, path string) error {
	for _, m := range t.args {
		if err := m.validate(v, path); err != nil {
			return err
		}
	}
	return nil
}
