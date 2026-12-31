package plan

import (
	"fmt"

	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
)

// prepare binds only executable function values. Child kernel descriptions
// inside a constant constructor are covered by that constructor's result.
func (c *compilation) prepare(root expr.Expr) error {
	preparedFunctions := make(map[expr.Expr]lang.FunctionValue)
	var prepareFunction func(expr.Expr, lang.FunctionValue) (lang.FunctionValue, error)
	prepareFunction = func(e expr.Expr, fn lang.FunctionValue) (lang.FunctionValue, error) {
		if prepared, ok := preparedFunctions[e]; ok {
			return prepared, nil
		}
		// Locations wrap invocation errors and do not change kernel selection.
		// Share preparation of the actual expression across located call sites.
		if call, ok := e.(*expr.IntrinsicCall); ok && call.Name == "jel.at.v1" && len(call.Args) == 2 {
			value, err := c.static(call.Args[1])
			if err != nil {
				return lang.FunctionValue{}, err
			}
			if local, ok := value.value.(lang.FunctionValue); value.known && ok {
				prepared, err := prepareFunction(call.Args[1], local)
				if err != nil {
					return lang.FunctionValue{}, err
				}
				return prepared.At(call.Args[0].(*expr.String).Text), nil
			}
		}
		if c.Provider == nil {
			return fn, nil
		}
		prepared, accepted, err := c.Provider.Prepare(expr.Clone(e), fn)
		if err != nil {
			return lang.FunctionValue{}, err
		}
		if !accepted {
			preparedFunctions[e] = fn
			return fn, nil
		}
		if prepared.Apply == nil || prepared.Signature == nil || !prepared.Type().Equal(fn.Type()) {
			return lang.FunctionValue{}, fmt.Errorf("provider accepted an expression with an invalid function")
		}
		preparedFunctions[e] = prepared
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
			if fn, ok := value.value.(lang.FunctionValue); ok {
				if !value.factory {
					fn, err = prepareFunction(e, fn)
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
		if call, ok := e.(*expr.IntrinsicCall); ok {
			a := c.state(call)
			fn := a.intrinsic.Function
			if !a.intrinsic.Factory {
				fn, err = prepareFunction(e, fn)
				if err != nil {
					return err
				}
			}
			a.function = &fn
		}
		return nil
	}
	return visit(root)
}

func (c *compilation) program(root expr.Expr, scope scope, source []byte, cost Cost) *Program {
	bindings := make(map[expr.Expr]binding)
	_ = expr.Walk(root, func(e expr.Expr) error {
		a := c.state(e)
		if a.sym != nil || a.symbols != nil || a.constant || a.function != nil {
			bindings[e] = binding{symbol: a.sym, parameters: a.symbols, value: a.value, constant: a.constant, function: a.function}
		}
		return nil
	})
	return &Program{root: root, scope: scope, source: source, cost: cost, bindings: bindings}
}
