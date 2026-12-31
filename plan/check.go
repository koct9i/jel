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
	case *expr.Integer:
		return types.IntType, nil
	case *expr.Number:
		return types.FloatType, nil
	case *expr.String:
		return types.StringType, nil
	case *expr.Boolean:
		return types.BoolType, nil
	case *expr.Null:
		return types.NullType, nil
	case *expr.Unit:
		return types.UnitType, nil
	case *expr.Guard:
		for _, ref := range n.Checks {
			if _, err := c.check(ref); err != nil {
				return types.InvalidType, err
			}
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
	case *expr.ArrayExpr:
		element := types.NeverType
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
		return types.ArrayOf(element), nil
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
	case *expr.Function:
		return c.checkFunction(n, nil)
	case *expr.Block:
		return c.checkBlock(n)
	case *expr.Call:
		t, err := c.bindCall(n, nil)
		if err != nil {
			return types.InvalidType, fmt.Errorf("%s: %w", n.Origin(), err)
		}
		return t, nil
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
		code, err := c.checker.Resolve(n.Op, args.Left, args.Right)
		if err != nil {
			return types.InvalidType, fmt.Errorf("%s: %w", n.Origin(), err)
		}
		c.setCode(n, code)
		return code.Result, nil
	case *expr.Logical:
		args, err := n.Pair.Map(c.check)
		if err != nil {
			return types.InvalidType, err
		}
		return c.bind(n, n.Origin(), n.Op, args.Left, args.Right)
	case *expr.Unary:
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
		impl, err := c.checker.LookupField(t, n.Name)
		if err != nil {
			return types.InvalidType, fmt.Errorf("%s: %w", n.Origin(), err)
		}
		result := c.bindExecutor(n, impl, lang.OpField, "field", t)
		c.state(n).code.Parameters = []any{n.Name}
		return result, nil
	case *expr.Filter:
		return c.checkBody(n, lang.OpFilter, "filter", n.Base, n.Predicate)
	case *expr.Projection:
		return c.checkBody(n, lang.OpProject, "projection", n.Base, n.Body)
	}
	return types.InvalidType, fmt.Errorf("%s: checking is not implemented for %T", e.Origin(), e)
}

// Deferred operands remain under the expression's evaluation convention.
func (c *compilation) bindExecutor(e expr.Expr, impl lang.Executor, op lang.Op, form string, args ...types.Type) types.Type {
	metrics := lang.Metrics{Work: 1}
	if _, many := lang.ItemType(args[0]); many {
		metrics.Allocations, metrics.Traversals = 1, 1
	}
	c.setCode(e, &lang.Code{Op: op, Form: form, Callable: types.UnitType, Args: args,
		Kernel:   lang.Kernel{Name: "jel.code." + form + ".v1", Factory: true},
		Overload: lang.Overload{Result: impl.Type()}, Metrics: metrics,
		Call: func(run *lang.Run, _ any, args []any) (any, error) { return impl.EvalRun(run, args...) },
	})
	return impl.Type()
}

func (c *compilation) bind(e expr.Expr, pos string, op lang.Op, args ...types.Type) (types.Type, error) {
	impl, err := c.checker.Lookup(op, args...)
	if err != nil {
		return types.InvalidType, fmt.Errorf("%s: %w", pos, err)
	}
	return c.bindExecutor(e, impl, op, op.Source(), args...), nil
}

func (c *compilation) checkBody(e expr.Expr, op lang.Op, name string, base, body expr.Expr) (types.Type, error) {
	src, err := c.check(base)
	if err != nil {
		return types.InvalidType, err
	}
	t, ok := lang.ItemType(src)
	if !ok {
		return types.InvalidType, fmt.Errorf("%s: %s requires an Array or Map, got %s", e.Origin(), name, src)
	}
	c.state(e).item.typ = t
	result, err := c.check(body)
	if err != nil {
		return types.InvalidType, err
	}
	return c.bind(e, body.Origin(), op, src, result)
}

func (c *compilation) checkFunction(n *expr.Function, inputs []types.Type) (types.Type, error) {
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
