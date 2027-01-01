package plan

import (
	"fmt"

	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func (c *compilation) funcNeedsInputs(n *expr.Func) bool {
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
	case *expr.Func:
		return c.funcNeedsInputs(n)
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
	case *expr.Func:
		t, err = c.checkFunc(n, inputs)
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

func (c *compilation) ascribe(e expr.Expr, want types.Type) (*lang.Implementation, error) {
	if n, ok := e.(*expr.ListExpr); ok && len(n.Items) == 0 && want.Kind() == types.KindList {
		n.SetType(want)
		return nil, want.Check()
	}
	if n, ok := e.(*expr.MapExpr); ok && want.Kind() == types.KindMap {
		_, err := c.checkMap(n, want)
		return nil, err
	}
	var inputs []types.Type
	sig, isFunc := want.(*types.FuncType)
	if isFunc {
		inputs = sig.Parameters()
	}
	var expected []types.Type
	if isFunc {
		expected = []types.Type{sig.Result()}
	}
	var actual types.Type
	var err error
	if _, named := c.namedTarget(e); named {
		call := e.(*expr.Call)
		actual, err = c.checkIntrinsicCall(call, want)
		if err != nil {
			// A widening ascription need not name an exact result overload.
			// Without an exact match, only an unambiguous call can be widened.
			actual, err = c.checkIntrinsicCall(call, nil)
		}
	} else if pipeline, ok := e.(*expr.Pipeline); ok {
		actual, err = c.checkPipeline(pipeline, want)
	} else {
		actual, err = c.withInputs(e, inputs, expected...)
	}
	if err != nil {
		return nil, err
	}
	if actual.AssignableTo(want) {
		return nil, nil
	}
	if isFunc {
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
	if value, known := c.constantValue(n.Callee); known {
		switch target := value.(type) {
		case types.Type:
			return c.bindTypeCall(n, target)
		case string:
			return c.checkIntrinsicCall(n, nil)
		}
	}
	if target.Equal(types.StrType) {
		return types.InvalidType, fmt.Errorf("intrinsic call requires a compile-time string value")
	}
	if target.Equal(types.TypeType) {
		return types.InvalidType, fmt.Errorf("type call requires a compile-time type value")
	}
	var params []types.Type
	if fn, ok := target.(*types.FuncType); ok {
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
		if i < len(params) {
			c.state(n).views[i], err = c.ascribe(e, params[i])
			args[i] = params[i]
		} else {
			var hint []types.Type
			if op, ok := target.(*types.OperatorType); ok {
				switch {
				case i == 1 && args[0].Kind() == types.KindList && op == lang.OpMapEach:
					hint = []types.Type{args[0].Element()}
				case i == 1 && args[0].Kind() == types.KindList && op == lang.OpReduce:
					hint = []types.Type{args[0].Element(), args[0].Element()}
				case i == 3 && op == lang.OpZipWith && args[0].Kind() == types.KindMap && args[1].Kind() == types.KindMap:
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
	c.state(n).implementation, err = c.checker.Resolve(target, args...)
	if err != nil {
		return types.InvalidType, err
	}
	c.state(n).implementation, err = c.refineIntrinsicLookup(n, target, c.state(n).implementation)
	if err != nil {
		return types.InvalidType, err
	}
	return c.state(n).implementation.Result(), nil
}

func (c *compilation) bindTypeCall(n *expr.Call, target types.Type) (types.Type, error) {
	if len(n.Args) != 1 {
		return types.InvalidType, fmt.Errorf("type call requires exactly one argument, got %d", len(n.Args))
	}
	if _, blank := n.Args[0].(*expr.Blank); blank {
		return types.InvalidType, fmt.Errorf("type call requires a value argument")
	}
	var expanded expr.Expr
	var err error
	if target.Equal(types.TypeType) {
		actual, checkErr := c.check(n.Args[0])
		if checkErr != nil {
			return types.InvalidType, checkErr
		}
		if _, known := c.constantValue(n.Args[0]); known {
			// Reflecting a pure literal needs no runtime work. Effectful
			// arguments remain eager inputs to the ordinary named intrinsic.
			expanded, err = c.typeSyntax(actual, n.Origin())
		} else {
			expanded, err = c.intrinsicCall("TypeOf", types.Signature([]types.Type{actual}, types.TypeType), n.Args)
		}
	} else {
		var typ expr.TypeExpr
		typ, err = c.typeSyntax(target, n.Callee.Origin())
		if err == nil {
			expanded, err = c.cast(n.Args[0], typ)
		}
	}
	if err != nil {
		return types.InvalidType, err
	}
	expanded.SetOriginal(n.Original())
	c.state(n).expanded = expanded
	n.SetType(expanded.Type())
	return n.Type(), nil
}
