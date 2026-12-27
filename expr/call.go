package expr

import (
	"fmt"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/types"
)

func (n *OperatorRef) resolve(scope) (Expr, error)   { return at(n.origin, &OperatorRef{Op: n.Op}), nil }
func (n *OperatorRef) check(*Compiler) (Type, error) { return types.OperatorOf(n.Op), nil }
func (n *OperatorRef) eval(*exec.Run, *frame) (Value, error) {
	return exec.OperatorValue{ID: n.Op}, nil
}

func (n *Call) resolve(s scope) (Expr, error) {
	callee, err := resolve(n.Callee, s)
	if err != nil {
		return nil, err
	}
	args := make([]Expr, len(n.Args))
	for i, e := range n.Args {
		if blank, ok := e.(*Blank); ok {
			args[i] = at(blank.origin, &Blank{})
			args[i].info().original = blank
			continue
		}
		args[i], err = resolve(e, s)
		if err != nil {
			return nil, err
		}
	}
	return at(n.origin, &Call{Callee: callee, Args: args, views: make([]*exec.Kernel, len(args))}), nil
}

// An unannotated closure can receive its input types from a call, a
// selected signature or a higher-order callback constraint. Partial
// application passes those hints through its blanks.
func needsInputs(e Expr) bool {
	switch n := e.(type) {
	case *Function:
		return n.needsInputs()
	case *Ref:
		return n.sym.pending != nil
	case *Call:
		for _, arg := range n.Args {
			if _, ok := arg.(*Blank); ok {
				return needsInputs(n.Callee)
			}
		}
	}
	return false
}

func (c *Compiler) withInputs(e Expr, inputs []Type) (Type, error) {
	if !needsInputs(e) {
		return c.check(e)
	}
	var t Type
	var err error
	switch n := e.(type) {
	case *Function:
		t, err = n.checkInputs(c, inputs)
	case *Ref:
		t, err = c.withInputs(n.sym.pending, inputs)
		n.sym.typ = t
		n.sym.pending = nil
	case *Call:
		t, err = n.bindCall(c, inputs)
	}
	if err != nil {
		return InvalidType, err
	}
	e.setType(t)
	return t, nil
}

func (c *Compiler) ascribe(e Expr, want Type) (*exec.Kernel, error) {
	var inputs []Type
	sig, function := want.(*types.FunctionType)
	if function {
		inputs = sig.Parameters()
	}
	actual, err := c.withInputs(e, inputs)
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

func evaluateView(run *exec.Run, e Expr, f *frame, k *exec.Kernel) (Value, error) {
	v, err := evaluate(run, e, f)
	if err != nil || k == nil {
		return v, err
	}
	return k.View(v, types.Signature(k.Args, k.Result)), nil
}

func (n *Call) check(c *Compiler) (Type, error) {
	t, err := n.bindCall(c, nil)
	if err != nil {
		return InvalidType, fmt.Errorf("%s: %w", n.origin, err)
	}
	return t, nil
}

func (n *Call) bindCall(c *Compiler, inputs []Type) (Type, error) {
	target := Type(types.UnresolvedType)
	var err error
	if !needsInputs(n.Callee) {
		target, err = c.check(n.Callee)
		if err != nil {
			return InvalidType, err
		}
	}
	var params []Type
	if fn, ok := target.(*types.FunctionType); ok {
		params = fn.Parameters()
	}
	args := make([]Type, len(n.Args))
	partial := false
	for i, e := range n.Args {
		if _, ok := e.(*Blank); ok {
			args[i] = types.BlankType
			e.setType(types.BlankType)
			partial = true
			continue
		}
		if i < len(params) && params[i].Kind() == types.KindFunction {
			n.views[i], err = c.ascribe(e, params[i])
			args[i] = params[i]
		} else {
			var hint []Type
			if op, ok := target.(*types.OperatorType); ok {
				switch {
				case i == 1 && args[0].Kind() == types.KindArray && op.ID() == exec.OpMapEach:
					hint = []Type{args[0].Element()}
				case i == 1 && args[0].Kind() == types.KindArray && op.ID() == exec.OpReduce:
					hint = []Type{args[0].Element(), args[0].Element()}
				case i == 3 && op.ID() == exec.OpZipWith && args[0].Kind() == types.KindMap && args[1].Kind() == types.KindMap:
					hint = []Type{args[0].Value(), args[1].Value()}
				}
			}
			args[i], err = c.withInputs(e, hint)
		}
		if err != nil {
			return InvalidType, err
		}
	}
	if target == types.UnresolvedType {
		hint := append([]Type(nil), args...)
		for i, t := range hint {
			if t == types.BlankType && len(inputs) > 0 {
				hint[i], inputs = inputs[0], inputs[1:]
			}
		}
		target, err = c.withInputs(n.Callee, hint)
		if err != nil {
			return InvalidType, err
		}
	}
	if partial {
		p, err := c.checker.Partial(target, args...)
		if err != nil {
			return InvalidType, err
		}
		return p, nil
	}
	n.kernel, err = c.checker.Resolve(target, args...)
	if err != nil {
		return InvalidType, err
	}
	n.kernel = c.checker.Baseline(n.kernel)
	return n.kernel.Result, nil
}

func (n *Call) eval(run *exec.Run, f *frame) (Value, error) {
	if n.guard != nil && !n.guard.safe(f) {
		return evaluate(run, n.guard.fallback, f)
	}
	callee, err := evaluate(run, n.Callee, f)
	if err != nil {
		return nil, err
	}
	args := make([]Value, 0, len(n.Args))
	for i, e := range n.Args {
		if _, blank := e.(*Blank); blank {
			continue
		}
		v, err := evaluateView(run, e, f, n.views[i])
		if err != nil {
			return nil, err
		}
		args = append(args, v)
	}
	if n.kernel == nil {
		return exec.PartialValue{Schema: n.Type().(*types.PartialType), Target: callee, Captures: args}, nil
	}
	v, err := n.kernel.Invoke(run, callee, args...)
	if located, ok := err.(locatedError); ok {
		return nil, located.err
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", n.origin, err)
	}
	return v, nil
}
