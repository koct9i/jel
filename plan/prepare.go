package plan

import (
	"fmt"

	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
)

// prepare binds only executable function values. Child kernel descriptions
// inside a constant constructor are covered by that constructor's result.
func (c *compilation) prepare(root expr.Expr) error {
	preparedFuncs := make(map[expr.Expr]lang.FuncValue)
	var prepareFunc func(expr.Expr, lang.FuncValue) (lang.FuncValue, error)
	prepareFunc = func(e expr.Expr, fn lang.FuncValue) (lang.FuncValue, error) {
		if prepared, ok := preparedFuncs[e]; ok {
			return prepared, nil
		}
		// Locations wrap invocation errors and do not change kernel selection.
		// Share preparation of the actual expression across located call sites.
		if call, ok := e.(*expr.Call); ok {
			if name, _, args, intrinsic := call.Intrinsic(); intrinsic && name == "jel.at.v1" && len(args) == 2 {
				value, err := c.static(args[1])
				if err != nil {
					return lang.FuncValue{}, err
				}
				if local, ok := value.value.(lang.FuncValue); value.known && ok {
					prepared, err := prepareFunc(args[1], local)
					if err != nil {
						return lang.FuncValue{}, err
					}
					return prepared.At(args[0].(*expr.Str).Text), nil
				}
			}
		}
		if c.Provider == nil {
			return fn, nil
		}
		prepared, accepted, err := c.Provider.Prepare(expr.Clone(e), fn)
		if err != nil {
			return lang.FuncValue{}, err
		}
		if !accepted {
			preparedFuncs[e] = fn
			return fn, nil
		}
		if prepared.Apply == nil || prepared.Signature == nil || !prepared.Type().Equal(fn.Type()) {
			return lang.FuncValue{}, fmt.Errorf("provider accepted an expression with an invalid function")
		}
		preparedFuncs[e] = prepared
		return prepared, nil
	}
	seen := make(map[expr.Expr]bool)
	var visit func(expr.Expr) error
	visit = func(e expr.Expr) error {
		if seen[e] {
			return nil
		}
		seen[e] = true
		value, err := c.static(e)
		if err != nil {
			return err
		}
		if value.known {
			if fn, ok := value.value.(lang.FuncValue); ok {
				if !value.factory {
					fn, err = prepareFunc(e, fn)
					if err != nil {
						return err
					}
				}
				a := c.state(e)
				a.value, a.constant, a.factory = fn, true, value.factory
				return nil
			}
			if _, ok := e.(*expr.Number); ok {
				a := c.state(e)
				a.value, a.constant = value.value, true
			}
		}
		for _, child := range expr.Children(e) {
			if err := visit(child); err != nil {
				return err
			}
		}
		if _, ok := e.(*expr.Call); ok && c.state(e).intrinsic != nil {
			a := c.state(e)
			fn := a.intrinsic.Func
			if !a.intrinsic.Factory {
				fn, err = prepareFunc(e, fn)
				if err != nil {
					return err
				}
			}
			a.fn = &fn
		}
		return nil
	}
	return visit(root)
}

func (c *compilation) program(root expr.Expr, scope scope, source []byte, cost Cost) *Program {
	bindings := make(map[expr.Expr]binding)
	_ = expr.Walk(root, func(e expr.Expr) error {
		a := c.state(e)
		if a.sym != nil || a.symbols != nil || a.constant || a.fn != nil {
			bindings[e] = binding{symbol: a.sym, parameters: a.symbols, value: a.value, constant: a.constant, fn: a.fn}
		}
		return nil
	})
	return &Program{root: root, scope: scope, source: source, cost: cost, bindings: bindings}
}
