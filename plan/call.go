package plan

import (
	"fmt"

	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func (c *compilation) functionNeedsInputs(n *expr.Function) bool {
	for _, sym := range c.state(n).symbols {
		if sym.typ == types.UnresolvedType {
			return true
		}
	}
	return false
}

// An unannotated closure can receive its input types from a call, a
// selected signature or a higher-order callback constraint. Partial
// application passes those hints through its blanks.
func (c *compilation) needsInputs(e expr.Expr) bool {
	if _, _, ok := c.intrinsicSelector(e); ok && c.state(e).expanded == nil {
		return true
	}
	switch n := e.(type) {
	case *expr.Function:
		return c.functionNeedsInputs(n)
	case *expr.Ref:
		return c.state(n).sym.pending != nil
	case *expr.Call:
		for _, arg := range n.Args {
			if _, ok := arg.(*expr.Blank); ok {
				return c.needsInputs(n.Callee)
			}
		}
	}
	return false
}

func (c *compilation) withInputs(e expr.Expr, inputs []types.Type, result ...types.Type) (types.Type, error) {
	if call, _, ok := c.intrinsicSelector(e); ok && c.state(e).expanded == nil {
		var want types.Type
		if len(result) > 0 {
			want = result[0]
		}
		return c.selectIntrinsic(call, inputs, want, true)
	}
	if !c.needsInputs(e) {
		return c.check(e)
	}
	var t types.Type
	var err error
	switch n := e.(type) {
	case *expr.Function:
		t, err = c.checkFunction(n, inputs)
	case *expr.Ref:
		t, err = c.withInputs(c.state(n).sym.pending, inputs, result...)
		c.state(n).sym.typ = t
		c.state(n).sym.pending = nil
	case *expr.Call:
		t, err = c.bindCall(n, inputs)
	}
	if err != nil {
		return types.InvalidType, err
	}
	e.SetType(t)
	return t, nil
}

func (c *compilation) ascribe(e expr.Expr, want types.Type) (*lang.Code, error) {
	var inputs []types.Type
	sig, function := want.(*types.FunctionType)
	if function {
		inputs = sig.Parameters()
	}
	var expected []types.Type
	if function {
		expected = []types.Type{sig.Result()}
	}
	actual, err := c.withInputs(e, inputs, expected...)
	if err != nil {
		return nil, err
	}
	if actual.AssignableTo(want) {
		return nil, nil
	}
	if function {
		switch actual.Kind() {
		case types.KindOperator, types.KindPartial, types.KindMap:
			return c.checker.ResolveAs(sig.Result(), actual, inputs...)
		}
	}
	return nil, fmt.Errorf("%s is not assignable to %s", actual, want)
}

func (c *compilation) bindCall(n *expr.Call, inputs []types.Type) (types.Type, error) {
	if expanded := c.state(n).expanded; expanded != nil {
		return expanded.Type(), nil
	}
	if _, _, ok := c.intrinsicSelector(n); ok {
		return c.selectIntrinsic(n, inputs, nil, inputs != nil)
	}
	target := types.Type(types.UnresolvedType)
	var err error
	if !c.needsInputs(n.Callee) {
		target, err = c.check(n.Callee)
		if err != nil {
			return types.InvalidType, err
		}
	}
	var params []types.Type
	if fn, ok := target.(*types.FunctionType); ok {
		params = fn.Parameters()
	}
	args := make([]types.Type, len(n.Args))
	partial := false
	for i, e := range n.Args {
		if _, ok := e.(*expr.Blank); ok {
			args[i] = types.BlankType
			e.SetType(types.BlankType)
			partial = true
			continue
		}
		if i < len(params) && params[i].Kind() == types.KindFunction {
			c.state(n).views[i], err = c.ascribe(e, params[i])
			args[i] = params[i]
		} else {
			var hint []types.Type
			if op, ok := target.(*types.OperatorType); ok {
				switch {
				case i == 1 && args[0].Kind() == types.KindArray && op.ID() == lang.OpMapEach:
					hint = []types.Type{args[0].Element()}
				case i == 1 && args[0].Kind() == types.KindArray && op.ID() == lang.OpReduce:
					hint = []types.Type{args[0].Element(), args[0].Element()}
				case i == 3 && op.ID() == lang.OpZipWith && args[0].Kind() == types.KindMap && args[1].Kind() == types.KindMap:
					hint = []types.Type{args[0].Value(), args[1].Value()}
				}
			}
			args[i], err = c.withInputs(e, hint)
		}
		if err != nil {
			return types.InvalidType, err
		}
	}
	if target == types.UnresolvedType {
		hint := append([]types.Type(nil), args...)
		for i, t := range hint {
			if t == types.BlankType && len(inputs) > 0 {
				hint[i], inputs = inputs[0], inputs[1:]
			}
		}
		target, err = c.withInputs(n.Callee, hint)
		if err != nil {
			return types.InvalidType, err
		}
	}
	if partial {
		p, err := c.checker.Partial(target, args...)
		if err != nil {
			return types.InvalidType, err
		}
		return p, nil
	}
	c.state(n).code, err = c.checker.Resolve(target, args...)
	if err != nil {
		return types.InvalidType, err
	}
	c.state(n).code, err = c.refineIntrinsicLookup(n, target, c.state(n).code)
	if err != nil {
		return types.InvalidType, err
	}
	n.SetCode(c.state(n).code)
	return c.state(n).code.Result, nil
}
