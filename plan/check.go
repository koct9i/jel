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
		if sym != nil && sym.pending != nil {
			typ, err := c.check(sym.pending)
			if err != nil {
				return types.InvalidType, err
			}
			sym.typ, sym.pending = typ, nil
		}
		if sym == nil || !sym.typ.Valid() {
			return types.InvalidType, fmt.Errorf("%s: missing type for $%s", n.Origin(), n.Name)
		}
		return sym.typ, nil
	case *expr.ListExpr, *expr.TupleExpr, *expr.RecordExpr, *expr.MapExpr:
		return c.checkConstruction(e)
	case *expr.Func:
		return c.checkFunc(n, nil)
	case *expr.Block:
		return c.checkBlock(n, nil)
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
			args.Left = c.inferEmptyList(n.Left, args.Right)
			args.Right = c.inferEmptyList(n.Right, args.Left)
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
			c.state(list).expected = list.Type()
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
func (c *compilation) inferEmptyList(e expr.Expr, other types.Type) types.Type {
	if list, ok := e.(*expr.ListExpr); ok && len(list.Items) == 0 && list.Type().Element().Equal(types.AnyType) {
		element := other
		if other.Kind() == types.KindList {
			element = other.Element()
		}
		list.SetType(types.ListOf(element))
		c.state(list).expected = list.Type()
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
	var result types.Type
	if want := c.state(e).expected; op == lang.OpProject && want != nil && (want.Kind() == types.KindList || want.Kind() == types.KindMap) {
		result = want.Element()
		if want.Kind() == types.KindMap {
			result = want.Value()
		}
		c.state(e).view, err = c.ascribe(body, result)
	} else {
		result, err = c.check(body)
	}
	if err != nil {
		return types.InvalidType, err
	}
	return c.bind(e, body.Origin(), op, src, result)
}

func (c *compilation) checkFunc(n *expr.Func, inputs []types.Type, resultHint ...types.Type) (types.Type, error) {
	a := c.state(n)
	var want types.Type
	if expected, ok := a.expected.(*types.FuncType); ok {
		inputs, want = expected.Parameters(), expected.Result()
	} else if len(resultHint) > 0 {
		want = resultHint[0]
	}
	params := make([]types.Type, len(n.Params))
	for i, sym := range a.symbols {
		if sym.typ == types.UnresolvedType {
			if len(inputs) != len(params) || inputs[i] == types.BlankType {
				return types.InvalidType, fmt.Errorf("%s: cannot infer parameter %s", n.Origin(), sym.name)
			}
			sym.typ = inputs[i]
		}
		params[i] = sym.typ
	}
	var result types.Type
	var err error
	if want != nil {
		a.view, err = c.ascribe(n.Body, want)
		result = want
	} else {
		result, err = c.check(n.Body)
	}
	if err != nil {
		return types.InvalidType, err
	}
	sig := types.Signature(params, result)
	if err := sig.Check(); err != nil {
		return types.InvalidType, err
	}
	if want != nil && a.expected == nil {
		a.expected = sig
	}
	n.SetType(sig)
	return sig, nil
}

func (c *compilation) checkBlock(n *expr.Block, inputs []types.Type) (types.Type, error) {
	a := c.state(n)
	for i, b := range n.Bindings {
		sym := a.symbols[i]
		var err error
		if b.Type != nil {
			a.views[i], err = c.ascribe(b.Value, sym.typ)
		} else if c.needsContext(b.Value) {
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
	var t types.Type
	var err error
	if a.expected != nil {
		a.view, err = c.ascribe(n.Result, a.expected)
		t = a.expected
	} else {
		t, err = c.withInputs(n.Result, inputs)
	}
	if err != nil {
		return types.InvalidType, err
	}
	for _, sym := range a.symbols {
		if sym.pending != nil {
			sym.typ, err = c.check(sym.pending)
			if err != nil {
				return types.InvalidType, fmt.Errorf("%s: %s: %w", n.Origin(), sym.name, err)
			}
			sym.pending = nil
		}
		if sym.typ == types.UnresolvedType {
			return types.InvalidType, fmt.Errorf("%s: cannot infer signature of %s", n.Origin(), sym.name)
		}
	}
	return t, nil
}
