package plan

import (
	"slices"

	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

type expressionTree struct{ *compilation }

func (t expressionTree) Describe(e expr.Expr) Node[expr.Expr] {
	node := Node[expr.Expr]{Children: expr.Children(e), Code: t.state(e).code, Metrics: lang.Metrics{Work: 1}}
	switch n := e.(type) {
	case *expr.ArrayExpr:
		node.Metrics.Allocations = 1
		node.Stats.Items = exact(float64(len(n.Items)))
	case *expr.RecordExpr:
		node.Metrics.Allocations = 1
	case *expr.Boolean:
		node.Stats.TrueRatio = exact(0)
		if n.Value {
			node.Stats.TrueRatio.Value = 1
		}
	case *expr.Ref:
		node.Reference = t.state(n).sym
	case *expr.Function:
		node.Flow, node.Metrics.Allocations = Closure, 1
	case *expr.Block:
		node.ResultChild = len(node.Children)
		for _, sym := range t.state(n).symbols {
			node.Bindings = append(node.Bindings, sym)
		}
	case *expr.Ascription:
		node.ResultChild = 1
	case *expr.Filter:
		node.Flow = Filter
	case *expr.Projection:
		node.Flow = Projection
	case *expr.Logical:
		node.Flow = And
		if n.Op == lang.OpOr {
			node.Flow = Or
		}
	case *expr.Guard:
		node.Code = nil
		node.Metrics = lang.Metrics{}
	case *expr.Binary:
		node.Application = &Application[expr.Expr]{Args: []expr.Expr{n.Left, n.Right}, Static: true, Fused: true}
	case *expr.Unary:
		node.Application = &Application[expr.Expr]{Args: []expr.Expr{n.Operand}, Static: true}
	case *expr.Field:
		node.Application = &Application[expr.Expr]{Args: []expr.Expr{n.Base}, Static: true}
	case *expr.Call:
		node.Metrics.Allocations = 1
		app := &Application[expr.Expr]{Args: n.Args, Prefix: []expr.Expr{n.Callee}, Fused: true}
		switch fn := n.Callee.(type) {
		case *expr.OperatorRef:
			app.Static = true
		case *expr.Ref:
			sym := t.state(fn).sym
			app.Static = sym.builtin && sym.typ.Kind() == types.KindOperator
		}
		node.Application = app
		for _, view := range t.state(n).views {
			if view != nil {
				node.Application = nil
				break
			}
		}
	case *expr.OperatorRef, *expr.Blank, expr.TypeExpr:
		node.Metrics = lang.Metrics{}
	}
	return node
}

func (t expressionTree) Rebuild(e expr.Expr, children []expr.Expr, code *lang.Code, metrics lang.Metrics) expr.Expr {
	out := t.rebuild(e, children)
	t.setCode(out, code)
	out.SetMetrics(metrics)
	if guard, ok := out.(*expr.Guard); ok {
		guard.SetCode(guard.Then.Code())
	}
	return out
}

func (t expressionTree) Replace(m Match[expr.Expr], code *lang.Code, children []expr.Expr) expr.Expr {
	root := m.Covered[0]
	var callee expr.Expr
	if _, ok := root.(*expr.Call); ok {
		callee, children = children[0], children[1:]
	} else {
		callee = &expr.OperatorRef{Op: code.Op}
		callee.SetOrigin(root.Origin())
		callee.SetType(code.Callable)
		callee.SetOriginal(root.Original())
	}
	out := &expr.Call{Callee: callee, Args: children}
	out.SetOrigin(root.Origin())
	out.SetType(root.Type())
	out.SetOriginal(root.Original())
	t.nodes[out] = &annotation{views: make([]*lang.Code, len(children))}
	t.setCode(out, code)
	return out
}

func (t expressionTree) Simplify(e expr.Expr, children []expr.Expr) expr.Expr {
	if n, ok := e.(*expr.Logical); ok {
		if b, ok := children[0].(*expr.Boolean); ok && b.Value == (n.Op == lang.OpOr) {
			out := &expr.Boolean{Value: b.Value}
			out.SetOrigin(n.Origin())
			out.SetOriginal(n.Original())
			out.SetType(n.Type())
			return out
		}
	}
	if !slices.Equal(expr.Children(e), children) {
		return t.rebuild(e, children)
	}
	return e
}

func (c *compilation) rewrite(root expr.Expr, scope scope) (expr.Expr, Cost, error) {
	bindings := make(map[any]Stats, len(scope.names)+1)
	if scope.current != nil {
		bindings[scope.current] = c.Planning.Inputs[""]
	}
	for name, sym := range scope.names {
		bindings[sym] = c.Planning.Inputs[name]
	}
	return (Planner[expr.Expr]{Tree: expressionTree{c}, CodeSource: c.codeSource,
		Rules: slices.Concat(c.builtinRewrites(), c.Rewrites), Snapshot: c.Planning, Bindings: bindings,
		Estimate: c.Estimate, Trace: c.Trace,
	}).Rewrite(root)
}

func (c *compilation) builtinRewrites() []Rule[expr.Expr] {
	right := func(op lang.Op) Pattern {
		return Pattern{Type: lang.Partial(lang.OperatorPattern(op), lang.Blank(), lang.Exact(types.IntType))}
	}
	floats := lang.Array(lang.Exact(types.FloatType))
	scale := Pattern{Op: lang.OpMapEach, Type: floats, Args: []Pattern{{Type: floats}, right(lang.OpMul)}}
	vector := lang.Metrics{Work: 3, Allocations: 1, Traversals: 1}
	fusion := func(form string, m Match[expr.Expr]) *lang.Fusion {
		return c.codeSource.Fusion(form, c.state(m.Covered[0]).code, c.state(m.Covered[1]).code)
	}
	return []Rule[expr.Expr]{{
		Name: "ScaleShift", Metrics: vector, ElementOps: 2,
		Pattern: Pattern{Op: lang.OpMapEach, Type: floats, Args: []Pattern{scale, right(lang.OpAdd)}},
		When: func(m Match[expr.Expr]) bool {
			return simplePartial(m.Inputs[1]) && simplePartial(m.Inputs[2]) && fusion("ScaleShift", m) != nil
		},
		Emit: func(m Match[expr.Expr], k *lang.Code, children []expr.Expr) expr.Expr {
			k.Parameters = []any{m.Covered[1].Origin()}
			out := (expressionTree{c}).Replace(m, k, children).(*expr.Call)
			return c.captureGuard(m, out)
		},
		Kernel: func(m Match[expr.Expr]) (lang.Kernel, error) {
			return fusion("ScaleShift", m).Kernel, nil
		},
	}, {
		Name: "array.compare", Metrics: vector, ElementOps: 2,
		Pattern: Pattern{Form: "array.left", Args: []Pattern{{Form: "array.left", Args: []Pattern{{}, {}}}, {}}},
		When: func(m Match[expr.Expr]) bool {
			switch m.Inputs[2].(type) {
			case *expr.Integer, *expr.Number, *expr.Boolean, *expr.String, *expr.Null:
				return fusion("array.compare", m) != nil
			}
			return false
		},
		Kernel: func(m Match[expr.Expr]) (lang.Kernel, error) {
			return fusion("array.compare", m).Kernel, nil
		},
		Emit: func(m Match[expr.Expr], k *lang.Code, children []expr.Expr) expr.Expr {
			k.Parameters = []any{m.Covered[1].Origin()}
			return (expressionTree{c}).Replace(m, k, children)
		},
	}}
}

// Only move a callback whose construction cannot execute arbitrary code.
func simplePartial(e expr.Expr) bool {
	switch n := e.(type) {
	case *expr.Ref:
		return true
	case *expr.Call:
		if _, ok := n.Callee.(*expr.OperatorRef); !ok || len(n.Args) != 2 {
			return false
		}
		switch n.Args[1].(type) {
		case *expr.Integer, *expr.Ref:
			return true
		}
	}
	return false
}

func (c *compilation) captureGuard(m Match[expr.Expr], fused *expr.Call) expr.Expr {
	var checks []*expr.Ref
	for _, input := range m.Inputs[1:] {
		if call, ok := input.(*expr.Call); ok {
			input = call.Args[1]
		}
		if ref, ok := input.(*expr.Ref); ok {
			checks = append(checks, ref)
		}
	}
	if len(checks) == 0 {
		return fused
	}
	scale := m.Covered[1].(*expr.Call)
	first := c.rebuild(scale, []expr.Expr{scale.Callee, fused.Args[0], fused.Args[1]})
	second := c.rebuild(m.Covered[0], []expr.Expr{fused.Callee, first, fused.Args[2]})
	out := typed(&expr.Guard{Checks: checks, Then: fused, Else: second}, fused.Type())
	out.SetOrigin(fused.Origin())
	out.SetOriginal(fused.Original())
	out.SetCode(fused.Code())
	return out
}
