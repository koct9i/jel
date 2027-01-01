package plan

import (
	"fmt"

	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func (c *compilation) check(e expr.Expr) (types.Type, error) {
	t, err := c.checkNode(e)
	if err == nil {
		e.SetType(t)
	}
	return t, err
}

func (c *compilation) checkNode(e expr.Expr) (types.Type, error) {
	switch n := e.(type) {
	case *expr.Int:
		return types.IntType, nil
	case *expr.Number:
		return types.FloatType, nil
	case *expr.Str:
		return types.StrType, nil
	case *expr.Bool:
		return types.BoolType, nil
	case *expr.Null:
		return types.NullType, nil
	case *expr.None:
		return types.NoneType, nil
	case *expr.Guard:
		for _, ref := range n.Checks {
			if _, err := c.check(ref); err != nil {
				return types.InvalidType, err
			}
		}
		if err := c.guardPredicate(n); err != nil {
			return types.InvalidType, err
		}
		yes, err := c.check(n.Then)
		if err != nil {
			return types.InvalidType, err
		}
		no, err := c.check(n.Else)
		if err != nil {
			return types.InvalidType, err
		}
		if !yes.Equal(no) {
			return types.InvalidType, fmt.Errorf("guard branches have different types %s and %s", yes, no)
		}
		return yes, nil
	case *expr.OperatorRef:
		return n.Op, nil
	case expr.TypeExpr:
		return types.TypeType, nil
	case *expr.Ref:
		sym := c.state(n).sym
		if sym == nil || !sym.typ.Valid() {
			return types.InvalidType, fmt.Errorf("%s: missing type for $%s", n.Origin(), n.Name)
		}
		return sym.typ, nil
	case *expr.ListExpr:
		if len(n.Items) == 0 && n.Type() != nil && n.Type().Kind() == types.KindList {
			return n.Type(), nil
		}
		element := types.AnyType
		for i, item := range n.Items {
			t, err := c.check(item)
			if err != nil {
				return types.InvalidType, err
			}
			if i == 0 {
				element = t
			} else if !element.Equal(t) {
				element = types.AnyType
			}
		}
		return types.ListOf(element), nil
	case *expr.TupleExpr:
		items := make([]types.Type, len(n.Items))
		for i, item := range n.Items {
			t, err := c.check(item)
			if err != nil {
				return types.InvalidType, err
			}
			items[i] = t
		}
		return types.TupleOf(items...), nil
	case *expr.RecordExpr:
		fields := make(map[string]types.Type, len(n.Fields))
		for _, name := range sortedKeys(n.Fields) {
			t, err := c.check(n.Fields[name])
			if err != nil {
				return types.InvalidType, err
			}
			fields[name] = t
		}
		return types.RecordOf(fields), nil
	case *expr.MapExpr:
		return c.checkMap(n, nil)
	case *expr.Func:
		return c.checkFunc(n, nil)
	case *expr.Block:
		return c.checkBlock(n)
	case *expr.Call:
		t, err := c.bindCall(n, nil)
		if err != nil {
			return types.InvalidType, fmt.Errorf("%s: %w", n.Origin(), err)
		}
		return t, nil
	case *expr.Pipeline:
		return c.checkPipeline(n, nil)
	case *expr.Ascription:
		view, err := c.ascribe(n.Expr, n.TypeExpr.Resolved())
		if err != nil {
			return types.InvalidType, fmt.Errorf("%s: %w", n.Origin(), err)
		}
		c.state(n).view = view
		return n.TypeExpr.Resolved(), nil
	case *expr.Binary:
		args, err := n.Pair.Map(c.check)
		if err != nil {
			return types.InvalidType, err
		}
		if args.Left.Kind() != types.KindNone && args.Right.Kind() != types.KindNone {
			args.Left = inferEmptyList(n.Left, args.Right)
			args.Right = inferEmptyList(n.Right, args.Left)
		}
		implementation, err := c.checker.Resolve(n.Op, args.Left, args.Right)
		if err != nil {
			return types.InvalidType, fmt.Errorf("%s: %w", n.Origin(), err)
		}
		c.setImplementation(n, implementation)
		return implementation.Result(), nil
	case *expr.Logical:
		args, err := n.Pair.Map(c.check)
		if err != nil {
			return types.InvalidType, err
		}
		return c.bind(n, n.Origin(), n.Op, args.Left, args.Right)
	case *expr.Unary:
		if list, ok := n.Operand.(*expr.ListExpr); ok && len(list.Items) == 0 {
			element := types.Type(types.IntType)
			if n.Op == lang.OpNot {
				element = types.BoolType
			}
			list.SetType(types.ListOf(element))
		}
		t, err := c.check(n.Operand)
		if err != nil {
			return types.InvalidType, err
		}
		return c.bind(n, n.Origin(), n.Op, t)
	case *expr.Field:
		t, err := c.check(n.Base)
		if err != nil {
			return types.InvalidType, err
		}
		impl, err := c.checker.Field(t, n.Name)
		if err != nil {
			return types.InvalidType, fmt.Errorf("%s: %w", n.Origin(), err)
		}
		c.setImplementation(n, impl)
		return impl.Result(), nil
	case *expr.Filter:
		return c.checkBody(n, lang.OpFilter, "filter", n.Base, n.Predicate)
	case *expr.Projection:
		return c.checkBody(n, lang.OpProject, "projection", n.Base, n.Body)
	}
	return types.InvalidType, fmt.Errorf("%s: checking is not implemented for %T", e.Origin(), e)
}

// Empty syntax takes an element schema from its operation context. This is a
// literal inference rule, not assignment between unrelated collection types.
func inferEmptyList(e expr.Expr, other types.Type) types.Type {
	if list, ok := e.(*expr.ListExpr); ok && len(list.Items) == 0 && list.Type().Element().Equal(types.AnyType) {
		element := other
		if other.Kind() == types.KindList {
			element = other.Element()
		}
		list.SetType(types.ListOf(element))
	}
	return e.Type()
}

func (c *compilation) guardPredicate(n *expr.Guard) error {
	args := make([]types.Type, len(n.Checks))
	for i, ref := range n.Checks {
		args[i] = ref.Type()
	}
	_, err := c.resolveIntrinsic(n.Predicate, types.Signature(args, types.BoolType))
	return err
}

func (c *compilation) bind(e expr.Expr, pos string, op lang.Op, args ...types.Type) (types.Type, error) {
	implementation, err := c.checker.Syntax(op, args...)
	if err != nil {
		return types.InvalidType, fmt.Errorf("%s: %w", pos, err)
	}
	c.setImplementation(e, implementation)
	return implementation.Result(), nil
}

func (c *compilation) checkBody(e expr.Expr, op lang.Op, name string, base, body expr.Expr) (types.Type, error) {
	src, err := c.check(base)
	if err != nil {
		return types.InvalidType, err
	}
	t, ok := lang.ItemType(src)
	if !ok {
		return types.InvalidType, fmt.Errorf("%s: %s requires a list or map, got %s", e.Origin(), name, src)
	}
	c.state(e).item.typ = t
	result, err := c.check(body)
	if err != nil {
		return types.InvalidType, err
	}
	return c.bind(e, body.Origin(), op, src, result)
}

func (c *compilation) checkFunc(n *expr.Func, inputs []types.Type) (types.Type, error) {
	params := make([]types.Type, len(n.Params))
	for i, sym := range c.state(n).symbols {
		if sym.typ == types.UnresolvedType {
			if len(inputs) != len(params) || inputs[i] == types.BlankType {
				return types.InvalidType, fmt.Errorf("%s: cannot infer parameter %s", n.Origin(), sym.name)
			}
			sym.typ = inputs[i]
		}
		params[i] = sym.typ
	}
	result, err := c.check(n.Body)
	if err != nil {
		return types.InvalidType, err
	}
	sig := types.Signature(params, result)
	if err := sig.Check(); err != nil {
		return types.InvalidType, err
	}
	n.SetType(sig)
	return sig, nil
}

func (c *compilation) checkBlock(n *expr.Block) (types.Type, error) {
	a := c.state(n)
	for i, b := range n.Bindings {
		sym := a.symbols[i]
		var err error
		if b.Type != nil {
			a.views[i], err = c.ascribe(b.Value, sym.typ)
		} else if c.needsInputs(b.Value) {
			sym.pending = b.Value
		} else {
			sym.typ, err = c.check(b.Value)
		}
		if err != nil {
			return types.InvalidType, fmt.Errorf("%s: %s: %w", n.Origin(), sym.name, err)
		}
		sym.intrinsicMap = c.intrinsicMap(b.Value)
		if value, ok := c.constantValue(b.Value); ok {
			sym.value, sym.constant = value, true
		}
	}
	t, err := c.check(n.Result)
	if err != nil {
		return types.InvalidType, err
	}
	for _, sym := range a.symbols {
		if sym.typ == types.UnresolvedType {
			return types.InvalidType, fmt.Errorf("%s: cannot infer signature of %s", n.Origin(), sym.name)
		}
	}
	return t, nil
}

func (c *compilation) checkMap(n *expr.MapExpr, want types.Type) (types.Type, error) {
	if want == nil && len(n.Entries) == 0 {
		return types.InvalidType, fmt.Errorf("%s: an empty map needs a type annotation", n.Origin())
	}
	key, value := types.Type(types.UnresolvedType), types.Type(types.AnyType)
	a := c.state(n)
	a.views = make([]*lang.Implementation, 2*len(n.Entries))
	for i, entry := range n.Entries {
		if want != nil {
			for j, item := range []expr.Expr{entry.Left, entry.Right} {
				target := want.Key()
				if j == 1 {
					target = want.Value()
				}
				view, err := c.ascribe(item, target)
				if err != nil {
					return types.InvalidType, fmt.Errorf("%s: map entry %d: %w", n.Origin(), i+1, err)
				}
				a.views[2*i+j] = view
			}
			continue
		}
		kt, err := c.check(entry.Left)
		if err != nil {
			return types.InvalidType, err
		}
		vt, err := c.check(entry.Right)
		if err != nil {
			return types.InvalidType, err
		}
		if i == 0 {
			key, value = kt, vt
		} else {
			if !kt.Equal(key) {
				return types.InvalidType, fmt.Errorf("%s: map keys have different types %s and %s", n.Origin(), key, kt)
			}
			if !vt.Equal(value) {
				value = types.AnyType
			}
		}
	}
	if want == nil {
		want = types.MapOf(key, value)
	}
	if err := want.Check(); err != nil {
		return types.InvalidType, fmt.Errorf("%s: map schema: %w", n.Origin(), err)
	}
	n.SetType(want)
	return want, nil
}
