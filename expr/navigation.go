package expr

import (
	"fmt"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/types"
)

func (n *Field) resolve(s scope) (Expr, error) {
	base, err := resolve(n.Base, s)
	return at(n.origin, &Field{Base: base, Name: n.Name}), err
}

func (n *Field) check(c *Compiler) (Type, error) {
	base, err := c.check(n.Base)
	if err != nil {
		return InvalidType, err
	}
	impl, err := exec.LookupField(base, n.Name)
	if err != nil {
		return InvalidType, fmt.Errorf("%s: %w", n.origin, err)
	}
	n.impl = impl
	return impl.Type(), nil
}

func (n *Field) eval(run *exec.Run, f *frame) (Value, error) {
	base, err := evaluate(run, n.Base, f)
	if err != nil {
		return nil, err
	}
	return n.apply(run, n.origin, base)
}

// Filters and projections check their bodies in the scope of one item.
func (o *operation) checkBody(c *Compiler, pos, op, name string, base, body Expr, item *symbol) (Type, error) {
	src, err := c.check(base)
	if err != nil {
		return InvalidType, err
	}
	t, ok := exec.ItemType(src)
	if !ok {
		return InvalidType, fmt.Errorf("%s: %s requires an Array or Map, got %s", pos, name, src)
	}
	item.typ = t
	result, err := c.check(body)
	if err != nil {
		return InvalidType, err
	}
	return o.bind(c, body.Origin(), op, src, result)
}

func (o *operation) evalBody(run *exec.Run, f *frame, pos string, base, body Expr, item *symbol) (Value, error) {
	src, err := evaluate(run, base, f)
	if err != nil {
		return nil, err
	}
	return o.apply(run, pos, src, func(v Value) (Value, error) {
		return evaluate(run, body, &frame{parent: f, sym: item, value: v})
	})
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

func (n *Filter) check(c *Compiler) (Type, error) {
	return n.checkBody(c, n.origin, "[]", "filter", n.Base, n.Predicate, n.item)
}

func (n *Filter) eval(run *exec.Run, f *frame) (Value, error) {
	return n.evalBody(run, f, n.origin, n.Base, n.Predicate, n.item)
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

func (n *Projection) check(c *Compiler) (Type, error) {
	return n.checkBody(c, n.origin, ".()", "projection", n.Base, n.Body, n.item)
}

func (n *Projection) eval(run *exec.Run, f *frame) (Value, error) {
	return n.evalBody(run, f, n.origin, n.Base, n.Body, n.item)
}
