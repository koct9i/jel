package ast

import (
	"context"
	"fmt"

	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

// collectionItem selects one layer of navigation. A Map preserves its key
// schema while a projection replaces only the value schema.
func collectionItem(t Type) (Type, bool) {
	switch t.Kind() {
	case types.KindArray:
		return t.Element(), true
	case types.KindMap:
		return t.Value(), true
	}
	return t, false
}

func projectedType(base, item Type) Type {
	if base.Kind() == types.KindMap {
		return types.MapOf(base.Key(), item)
	}
	return ArrayOf(item)
}

func (n *Field) resolve(s scope) (Expr, error) {
	base, err := resolve(n.Base, s)
	return at(n.origin, &Field{Base: base, Name: n.Name}), err
}

func (n *Field) check() (Type, error) {
	base, err := check(n.Base)
	if err != nil {
		return InvalidType, err
	}
	item, many := collectionItem(base)
	n.many = many
	result := item.Field(n.Name)
	if !result.Valid() {
		return InvalidType, fmt.Errorf("%s: %s has no field %q", n.origin, item, n.Name)
	}
	if n.many {
		return projectedType(base, result), nil
	}
	return result, nil
}

func (n *Field) eval(ctx context.Context, f *frame) (Value, error) {
	base, err := evaluate(ctx, n.Base, f)
	if err != nil {
		return nil, err
	}
	get := func(v Value) (Value, error) {
		r, ok := types.AsRecord(v)
		if !ok {
			return nil, fmt.Errorf("%s: expected Record, got %T", n.origin, v)
		}
		x, found := r[n.Name]
		if !found {
			return nil, fmt.Errorf("%s: missing field %q", n.origin, n.Name)
		}
		return readValue(ctx, x, n.origin)
	}
	if !n.many {
		return get(base)
	}
	return transform(ctx, base, n.Type(), n.origin, func(v Value) (Value, bool, error) {
		x, err := get(v)
		return x, true, err
	})
}

// transform consumes the source once. Plain Go slices retain the original
// host result representation. Typed collections retain their schema.
func transform(ctx context.Context, base Value, result Type, pos string, fn func(Value) (Value, bool, error)) (Value, error) {
	if items, ok := types.AsArray(base); ok {
		out := make(Array, 0, len(items))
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
		return nil, fmt.Errorf("%s: expected collection, got %T", pos, base)
	}
	var items []any
	var entries []store.Entry[any, any]
	for entry, err := range src.Entries(ctx) {
		if err != nil {
			return nil, fmt.Errorf("%s: %w", pos, err)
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

func (n *Filter) resolve(s scope) (Expr, error) {
	base, err := resolve(n.Base, s)
	if err != nil {
		return nil, err
	}
	item := &symbol{name: "$", typ: types.UnresolvedType}
	s.current = item
	pred, err := resolve(n.Predicate, s)
	return at(n.origin, &Filter{Base: base, Predicate: pred, item: item}), err
}

func (n *Filter) check() (Type, error) {
	base, err := check(n.Base)
	if err != nil {
		return InvalidType, err
	}
	item, ok := collectionItem(base)
	if !ok {
		return InvalidType, fmt.Errorf("%s: filter requires an Array or Map, got %s", n.origin, base)
	}
	n.item.typ = item
	pred, err := check(n.Predicate)
	if err != nil {
		return InvalidType, err
	}
	if !pred.Equal(BoolType) {
		return InvalidType, fmt.Errorf("%s: predicate must be Bool, got %s", n.Predicate.Origin(), pred)
	}
	return base, nil
}

func (n *Filter) eval(ctx context.Context, f *frame) (Value, error) {
	base, err := evaluate(ctx, n.Base, f)
	if err != nil {
		return nil, err
	}
	return transform(ctx, base, n.Type(), n.origin, func(item Value) (Value, bool, error) {
		result, err := evaluate(ctx, n.Predicate, &frame{parent: f, sym: n.item, value: item})
		if err != nil {
			return nil, false, err
		}
		keep, ok := result.(bool)
		if !ok {
			return nil, false, fmt.Errorf("%s: predicate returned %T", n.origin, result)
		}
		return item, keep, nil
	})
}

func (n *Projection) resolve(s scope) (Expr, error) {
	base, err := resolve(n.Base, s)
	if err != nil {
		return nil, err
	}
	item := &symbol{name: "$", typ: types.UnresolvedType}
	s.current = item
	body, err := resolve(n.Body, s)
	return at(n.origin, &Projection{Base: base, Body: body, item: item}), err
}

func (n *Projection) check() (Type, error) {
	base, err := check(n.Base)
	if err != nil {
		return InvalidType, err
	}
	item, ok := collectionItem(base)
	if !ok {
		return InvalidType, fmt.Errorf("%s: projection requires an Array or Map, got %s", n.origin, base)
	}
	n.item.typ = item
	body, err := check(n.Body)
	if err != nil {
		return InvalidType, err
	}
	return projectedType(base, body), nil
}

func (n *Projection) eval(ctx context.Context, f *frame) (Value, error) {
	base, err := evaluate(ctx, n.Base, f)
	if err != nil {
		return nil, err
	}
	return transform(ctx, base, n.Type(), n.origin, func(item Value) (Value, bool, error) {
		v, err := evaluate(ctx, n.Body, &frame{parent: f, sym: n.item, value: item})
		return v, true, err
	})
}
