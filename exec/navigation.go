package exec

import (
	"context"
	"fmt"

	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

// ItemType returns the schema of the current value in a filter or projection.
func ItemType(t types.Type) (types.Type, bool) {
	switch t.Kind() {
	case types.KindArray:
		return t.Element(), true
	case types.KindMap:
		return t.Value(), true
	}
	return types.InvalidType, false
}

func projectedType(base, item types.Type) types.Type {
	if base.Kind() == types.KindMap {
		return types.MapOf(base.Key(), item)
	}
	return types.ArrayOf(item)
}

// LookupField binds a Record field, optionally projected over a collection.
func LookupField(base types.Type, name string) (*Executor, error) {
	if err := base.Check(); err != nil {
		return nil, err
	}
	item, many := ItemType(base)
	if !many {
		item = base
	}
	field := item.Field(name)
	if !field.Valid() {
		return nil, fmt.Errorf("%s has no field %q", item, name)
	}
	get := func(ctx context.Context, v any) (any, error) {
		r, ok := types.AsRecord(v)
		if !ok {
			return nil, fmt.Errorf("expected Record, got %T", v)
		}
		x, found := r[name]
		if !found {
			return nil, fmt.Errorf("missing field %q", name)
		}
		return Read(ctx, x)
	}
	if !many {
		return unary(field, get), nil
	}
	result := projectedType(base, field)
	return unary(result, func(ctx context.Context, src any) (any, error) {
		return transform(ctx, src, result, func(v any) (any, bool, error) {
			x, err := get(ctx, v)
			return x, true, err
		})
	}), nil
}

// The second type describes the callback result in the item context.
func lookupTransform(op string, base, body types.Type) (*Executor, error) {
	if _, ok := ItemType(base); !ok {
		return nil, fmt.Errorf("%s requires an Array or Map, got %s", op, base)
	}
	if op == "[]" {
		if !body.Equal(types.BoolType) {
			return nil, fmt.Errorf("predicate must be Bool, got %s", body)
		}
		return contextual(base, func(item, value any) (any, bool, error) {
			keep, ok := value.(bool)
			if !ok {
				return nil, false, fmt.Errorf("predicate returned %T", value)
			}
			return item, keep, nil
		}), nil
	}
	return contextual(projectedType(base, body), func(_, value any) (any, bool, error) {
		return value, true, nil
	}), nil
}

func contextual(result types.Type, selectItem func(any, any) (any, bool, error)) *Executor {
	return binary(result, func(ctx context.Context, src, body any) (any, error) {
		eval, ok := body.(func(any) (any, error))
		if !ok || eval == nil {
			return nil, fmt.Errorf("expected item callback, got %T", body)
		}
		return transform(ctx, src, result, func(item any) (any, bool, error) {
			value, err := eval(item)
			if err != nil {
				return nil, false, err
			}
			return selectItem(item, value)
		})
	})
}

// transform consumes the source once. Plain Go slices retain the original
// host result representation. Typed collections retain their schema.
func transform(ctx context.Context, base any, result types.Type, fn func(any) (any, bool, error)) (any, error) {
	if items, ok := types.AsArray(base); ok {
		out := make(types.Array, 0, len(items))
		for _, item := range items {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			v, keep, err := fn(item)
			if err != nil {
				return nil, err
			}
			if keep {
				out = append(out, v)
			}
		}
		return out, nil
	}
	src, ok := types.AsCollection(base)
	if !ok {
		return nil, fmt.Errorf("expected collection, got %T", base)
	}
	var items []any
	var entries []store.Entry[any, any]
	for entry, err := range src.Entries(ctx) {
		if err != nil {
			return nil, err
		}
		v, keep, err := fn(entry.Value)
		if err != nil {
			return nil, err
		}
		if keep {
			if result.Kind() == types.KindMap {
				entries = append(entries, store.Entry[any, any]{Key: entry.Key, Value: v})
			} else {
				items = append(items, v)
			}
		}
	}
	if result.Kind() == types.KindMap {
		return memory.NewMap(result, entries)
	}
	return memory.NewArray(result, items)
}
