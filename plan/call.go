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

// Defer inference when a value can use context from its eventual use. Known
// type constructors supply their own context; checked values have one fixed
// schema even when their source contains unannotated parameters or empty lists.
func (c *compilation) needsContext(e expr.Expr) bool {
	if e.Type() != nil && e.Type().Valid() {
		return false
	}
	if _, _, ok := c.intrinsicSelector(e); ok && c.state(e).expanded == nil {
		return true
	}
	switch n := e.(type) {
	case *expr.Func:
		return c.funcNeedsInputs(n) || c.needsContext(n.Body)
	case *expr.Ref:
		sym := c.state(n).sym
		return sym.pending != nil || sym.typ == types.UnresolvedType
	case *expr.ListExpr, *expr.TupleExpr, *expr.RecordExpr, *expr.MapExpr:
		children := expr.Children(e)
		if len(children) == 0 {
			switch e.(type) {
			case *expr.ListExpr, *expr.MapExpr:
				return true
			}
			return false
		}
		for _, child := range children {
			if c.needsContext(child) {
				return true
			}
		}
	case *expr.Block:
		return c.needsContext(n.Result)
	case *expr.Call:
		if value, known := c.constantValue(n.Callee); known {
			if _, typed := value.(types.Type); typed {
				return false
			}
		}
		if c.needsContext(n.Callee) {
			return true
		}
		for _, arg := range n.Args {
			if c.needsContext(arg) {
				return true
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
	if fn, ok := e.(*expr.Func); ok {
		return c.checkFunc(fn, inputs, result...)
	}
	if !c.needsContext(e) {
		return c.check(e)
	}
	var t types.Type
	var err error
	switch n := e.(type) {
	case *expr.Ref:
		sym := c.state(n).sym
		if sym.pending == nil {
			return c.check(e)
		}
		t, err = c.withInputs(sym.pending, inputs, result...)
		if err == nil {
			sym.typ, sym.pending = t, nil
		}
	case *expr.Call:
		if len(result) > 0 {
			c.state(n).expected = result[0]
		}
		t, err = c.bindCall(n, inputs)
	case *expr.Block:
		if len(result) > 0 {
			c.state(n).expected = types.Signature(inputs, result[0])
		}
		t, err = c.checkBlock(n, inputs)
	default:
		return c.check(e)
	}
	if err != nil {
		return types.InvalidType, err
	}
	e.SetType(t)
	return t, nil
}

func (c *compilation) ascribe(e expr.Expr, want types.Type) (*lang.Implementation, error) {
	previous := c.state(e).expected
	view, err := c.ascribeExpected(e, want)
	if err != nil {
		c.state(e).expected = previous
	}
	return view, err
}

func (c *compilation) ascribeExpected(e expr.Expr, want types.Type) (*lang.Implementation, error) {
	if ref, ok := e.(*expr.Ref); ok {
		sym := c.state(ref).sym
		if sym.pending != nil {
			value := sym.pending
			view, err := c.ascribe(value, want)
			if err != nil {
				return nil, err
			}
			sym.typ, sym.pending = value.Type(), nil
			ref.SetType(sym.typ)
			return view, nil
		}
	}
	if construction(e) {
		if _, matched, err := childTypes(e, want); matched {
			if err != nil {
				return nil, fmt.Errorf("%s: literal is not assignable to %s: %w", e.Origin(), want, err)
			}
			c.state(e).expected = want
			_, err := c.check(e)
			return nil, err
		}
	}
	switch e.(type) {
	case *expr.Block:
		c.state(e).expected = want
		_, err := c.check(e)
		return nil, err
	case *expr.Func:
		if want.Kind() == types.KindFunc {
			c.state(e).expected = want
		}
	case *expr.Call, *expr.Projection:
		c.state(e).expected = want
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
		case types.KindOperator, types.KindPartial, types.KindMap, types.KindOpt:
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
	if !c.needsContext(n.Callee) {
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
	if opt, ok := target.(*types.OptType); ok && len(n.Args) == 1 {
		if _, blank := n.Args[0].(*expr.Blank); !blank {
			return c.bindOptDefault(n, opt)
		}
	}
	params := callParameters(target)
	if target == types.UnresolvedType {
		params = c.parameterHints(n.Callee)
	}
	if target == lang.OpOpt && len(n.Args) == 1 && c.needsContext(n.Args[0]) {
		if want := c.state(n).expected; want != nil && want.Kind() == types.KindOpt {
			params = []types.Type{want.Element()}
		}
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
		if i < len(params) && params[i].Valid() {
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
			var result []types.Type
			if target == lang.OpMapEach && i == 1 {
				if want := c.state(n).expected; want != nil && want.Kind() == types.KindList {
					result = []types.Type{want.Element()}
				}
			}
			args[i], err = c.withInputs(e, hint, result...)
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
		var result []types.Type
		if want := c.state(n).expected; want != nil {
			result = []types.Type{want}
		}
		target, err = c.withInputs(n.Callee, hint, result...)
		if err != nil {
			return types.InvalidType, err
		}
		if opt, ok := target.(*types.OptType); ok && len(n.Args) == 1 && !partial {
			return c.bindOptDefault(n, opt)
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
	if target.Kind() == types.KindOpt && len(n.Args) == 0 {
		none := &expr.None{}
		none.SetOrigin(n.Origin())
		n.Args = []expr.Expr{none}
	}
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

// bindOptDefault keeps the callee and fallback in the public expression core.
// The callee runs once; the fallback runs only on the absent branch.
func (c *compilation) bindOptDefault(n *expr.Call, opt *types.OptType) (types.Type, error) {
	payload, err := c.typeSyntax(opt.Element(), n.Origin())
	if err != nil {
		return types.InvalidType, err
	}
	fallback := typed(&expr.Ascription{Expr: n.Args[0], TypeExpr: payload}, opt.Element())
	fallback.SetOrigin(n.Args[0].Origin())
	fallback.SetOriginal(n.Args[0].Original())
	block, err := c.bindOnce(n.Callee, n.Origin(), func(ref *expr.Ref) (expr.Expr, error) {
		unwrap := &expr.Call{Callee: ref}
		unwrap.SetOrigin(n.Origin())
		guard := &expr.Guard{Predicate: "jel.guard.optPresent.v1", Checks: []*expr.Ref{ref}, Then: unwrap, Else: fallback}
		guard.SetOrigin(n.Origin())
		guard.SetOriginal(n.Original())
		return guard, nil
	})
	if err != nil {
		return types.InvalidType, err
	}
	if _, err = c.check(block); err != nil {
		return types.InvalidType, err
	}
	block.SetOriginal(n.Original())
	c.state(n).expanded = block
	n.SetType(block.Type())
	return n.Type(), nil
}
