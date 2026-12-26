package ast

import (
	"fmt"

	"github.com/koct9i/jel/types"
)

func (n *Field) resolve(s scope) (Expr, error) {
	base, err := resolve(n.Base, s)
	return at(n.origin, &Field{Base: base, Name: n.Name}), err
}

func (n *Field) check() (Type, error) {
	base, err := check(n.Base)
	if err != nil {
		return InvalidType, err
	}
	n.many = base.Kind() == types.KindArray
	if n.many {
		base = base.Element()
	}
	result := base.Field(n.Name)
	if !result.Valid() {
		return InvalidType, fmt.Errorf("%s: %s has no field %q", n.origin, base, n.Name)
	}
	if n.many {
		return ArrayOf(result), nil
	}
	return result, nil
}

func (n *Field) eval(f *frame) (Value, error) {
	base, err := evaluate(n.Base, f)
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
		return x, nil
	}
	if !n.many {
		return get(base)
	}
	return projectArray(base, n.origin, get)
}

func projectArray(base Value, pos string, fn func(Value) (Value, error)) (Value, error) {
	items, ok := types.AsArray(base)
	if !ok {
		return nil, fmt.Errorf("%s: expected Array, got %T", pos, base)
	}
	out := make(Array, len(items))
	for i, item := range items {
		x, err := fn(item)
		if err != nil {
			return nil, err
		}
		out[i] = x
	}
	return out, nil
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
	if base.Kind() != types.KindArray {
		return InvalidType, fmt.Errorf("%s: filter requires an Array, got %s", n.origin, base)
	}
	n.item.typ = base.Element()
	pred, err := check(n.Predicate)
	if err != nil {
		return InvalidType, err
	}
	if !pred.Equal(BoolType) {
		return InvalidType, fmt.Errorf("%s: predicate must be Bool, got %s", n.Predicate.Origin(), pred)
	}
	return base, nil
}

func (n *Filter) eval(f *frame) (Value, error) {
	base, err := evaluate(n.Base, f)
	if err != nil {
		return nil, err
	}
	items, ok := types.AsArray(base)
	if !ok {
		return nil, fmt.Errorf("%s: expected Array, got %T", n.origin, base)
	}
	out := make(Array, 0, len(items))
	for _, item := range items {
		result, err := evaluate(n.Predicate, &frame{parent: f, sym: n.item, value: item})
		if err != nil {
			return nil, err
		}
		keep, ok := result.(bool)
		if !ok {
			return nil, fmt.Errorf("%s: predicate returned %T", n.origin, result)
		}
		if keep {
			out = append(out, item)
		}
	}
	return out, nil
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
	if base.Kind() != types.KindArray {
		return InvalidType, fmt.Errorf("%s: projection requires an Array, got %s", n.origin, base)
	}
	n.item.typ = base.Element()
	body, err := check(n.Body)
	if err != nil {
		return InvalidType, err
	}
	return ArrayOf(body), nil
}

func (n *Projection) eval(f *frame) (Value, error) {
	base, err := evaluate(n.Base, f)
	if err != nil {
		return nil, err
	}
	return projectArray(base, n.origin, func(item Value) (Value, error) {
		return evaluate(n.Body, &frame{parent: f, sym: n.item, value: item})
	})
}
