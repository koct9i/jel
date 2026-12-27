package plan

import (
	"bytes"
	"context"
	"fmt"

	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

type frame struct {
	parent *frame
	sym    *symbol
	value  any
}

// Program owns the planned tree and its immutable binding annotations. Each
// evaluation creates fresh frames and can run concurrently with other calls.
type Program struct {
	root   expr.Expr
	scope  scope
	syntax []byte
	cost   Cost
	nodes  map[expr.Expr]*annotation
}

// Root returns an inspection copy. Original links retain caller-owned syntax.
func (p *Program) Root() expr.Expr       { return expr.Clone(p.root) }
func (p *Program) Type() types.Type      { return p.root.Type() }
func (p *Program) Metrics() lang.Metrics { return p.root.Metrics() }
func (p *Program) Cost() Cost            { return p.cost }

func (p *Program) MarshalJSON() ([]byte, error) {
	if p == nil || p.root == nil {
		return nil, fmt.Errorf("nil program")
	}
	return bytes.Clone(p.syntax), nil
}

func (p *Program) Eval(input any, vars types.Record) (any, error) {
	return p.EvalContext(context.Background(), input, vars)
}

// EvalContext validates declared schemas without fetching generated values,
// then supplies cancellation and fresh inputs to the selected implementations.
func (p *Program) EvalContext(ctx context.Context, input any, vars types.Record) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p == nil || p.root == nil {
		return nil, fmt.Errorf("nil program")
	}
	var f *frame
	if p.scope.current != nil {
		if err := p.scope.current.typ.Validate(input); err != nil {
			return nil, fmt.Errorf("input: %w", err)
		}
		f = &frame{sym: p.scope.current, value: input}
	}
	for _, name := range sortedKeys(p.scope.names) {
		sym := p.scope.names[name]
		v, ok := vars[name]
		if !ok {
			return nil, fmt.Errorf("missing value for $%s", name)
		}
		if err := sym.typ.Validate(v); err != nil {
			return nil, fmt.Errorf("$%s: %w", name, err)
		}
		f = &frame{parent: f, sym: sym, value: v}
	}
	return p.evaluate(&lang.Run{Context: ctx}, p.root, f)
}

func (p *Program) evaluate(run *lang.Run, e expr.Expr, f *frame) (any, error) {
	if err := run.Context.Err(); err != nil {
		return nil, err
	}
	switch n := e.(type) {
	case *expr.Integer:
		return n.N, nil
	case *expr.Number:
		return p.nodes[n].number, nil
	case *expr.String:
		return n.Text, nil
	case *expr.Boolean:
		return n.Value, nil
	case *expr.Null:
		return nil, nil
	case expr.TypeExpr:
		return n.Resolved(), nil
	case *expr.OperatorRef:
		return lang.OperatorValue{ID: n.Op}, nil
	case *expr.Ref:
		sym := p.nodes[n].sym
		if sym.builtin {
			return lang.OperatorValue{ID: n.Name}, nil
		}
		for ; f != nil; f = f.parent {
			if f.sym == sym {
				v, err := lang.Read(run.Context, f.value)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", n.Origin(), err)
				}
				return v, nil
			}
		}
		return nil, fmt.Errorf("%s: no value for $%s", n.Origin(), n.Name)
	case *expr.ArrayExpr:
		items := make(types.Array, len(n.Items))
		for i, item := range n.Items {
			v, err := p.evaluate(run, item, f)
			if err != nil {
				return nil, err
			}
			items[i] = v
		}
		return items, nil
	case *expr.RecordExpr:
		fields := make(types.Record, len(n.Fields))
		for _, name := range sortedKeys(n.Fields) {
			v, err := p.evaluate(run, n.Fields[name], f)
			if err != nil {
				return nil, err
			}
			fields[name] = v
		}
		return fields, nil
	case *expr.Binary:
		args, err := n.Pair.Map(func(child expr.Expr) (any, error) { return p.evaluate(run, child, f) })
		if err != nil {
			return nil, err
		}
		return p.apply(run, n, args.Left, args.Right)
	case *expr.Unary:
		x, err := p.evaluate(run, n.Operand, f)
		if err != nil {
			return nil, err
		}
		return p.apply(run, n, x)
	case *expr.Logical:
		left, err := p.evaluate(run, n.Left, f)
		if err != nil {
			return nil, err
		}
		return p.apply(run, n, left, func() (any, error) { return p.evaluate(run, n.Right, f) })
	case *expr.Field:
		base, err := p.evaluate(run, n.Base, f)
		if err != nil {
			return nil, err
		}
		return p.apply(run, n, base)
	case *expr.Filter:
		return p.evaluateBody(run, f, n, n.Base, n.Predicate)
	case *expr.Projection:
		return p.evaluateBody(run, f, n, n.Base, n.Body)
	case *expr.Ascription:
		return p.evaluateView(run, n.Expr, f, p.nodes[n].view)
	case *expr.Function:
		symbols := p.nodes[n].symbols
		return lang.FunctionValue{Signature: n.Type().(*types.FunctionType), Apply: func(run *lang.Run, _ any, args []any) (any, error) {
			if len(args) != len(symbols) {
				return nil, fmt.Errorf("expected %d arguments", len(symbols))
			}
			inner := f
			for i, sym := range symbols {
				inner = &frame{parent: inner, sym: sym, value: args[i]}
			}
			return p.evaluate(run, n.Body, inner)
		}}, nil
	case *expr.Block:
		a := p.nodes[n]
		for i, b := range n.Bindings {
			v, err := p.evaluateView(run, b.Value, f, a.views[i])
			if err != nil {
				return nil, err
			}
			f = &frame{parent: f, sym: a.symbols[i], value: v}
		}
		return p.evaluate(run, n.Result, f)
	case *expr.Call:
		return p.evaluateCall(run, n, f)
	}
	panic("unexpected planned expression")
}

func (p *Program) apply(run *lang.Run, e expr.Expr, args ...any) (any, error) {
	k := p.nodes[e].code
	v, err := k.Invoke(run, lang.OperatorValue{ID: k.Op}, args...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", e.Origin(), err)
	}
	return v, nil
}

func (p *Program) evaluateBody(run *lang.Run, f *frame, e, base, body expr.Expr) (any, error) {
	src, err := p.evaluate(run, base, f)
	if err != nil {
		return nil, err
	}
	return p.apply(run, e, src, func(v any) (any, error) {
		return p.evaluate(run, body, &frame{parent: f, sym: p.nodes[e].item, value: v})
	})
}

func (p *Program) evaluateView(run *lang.Run, e expr.Expr, f *frame, code *lang.Code) (any, error) {
	v, err := p.evaluate(run, e, f)
	if err != nil || code == nil {
		return v, err
	}
	return code.View(v, types.Signature(code.Args, code.Result)), nil
}

func (p *Program) evaluateCall(run *lang.Run, n *expr.Call, f *frame) (any, error) {
	a := p.nodes[n]
	if a.guard != nil && !a.guard.safe(f) {
		return p.evaluate(run, a.guard.fallback, f)
	}
	callee, err := p.evaluate(run, n.Callee, f)
	if err != nil {
		return nil, err
	}
	args := make([]any, 0, len(n.Args))
	for i, e := range n.Args {
		if _, blank := e.(*expr.Blank); blank {
			continue
		}
		v, err := p.evaluateView(run, e, f, a.views[i])
		if err != nil {
			return nil, err
		}
		args = append(args, v)
	}
	if a.code == nil {
		return lang.PartialValue{Schema: n.Type().(*types.PartialType), Target: callee, Captures: args}, nil
	}
	v, err := a.code.Invoke(run, callee, args...)
	if located, ok := err.(locatedError); ok {
		return nil, located.err
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", n.Origin(), err)
	}
	return v, nil
}

type locatedError struct{ err error }

func (e locatedError) Error() string { return e.err.Error() }
func (e locatedError) Unwrap() error { return e.err }

func atInner(m Match[expr.Expr], fn lang.CallFunc) lang.CallFunc {
	pos := m.Covered[1].Origin()
	return func(run *lang.Run, callee any, args []any) (any, error) {
		v, err := fn(run, callee, args)
		if err != nil {
			return nil, locatedError{fmt.Errorf("%s: %w", pos, err)}
		}
		return v, nil
	}
}

type callGuard struct {
	safe     func(*frame) bool
	fallback expr.Expr
}

// Inspect captures without fetching stored scalars. Keep the original passes
// when a moved capture could otherwise run before a failing source traversal.
func (c *compilation) captureGuard(m Match[expr.Expr], fused *expr.Call) *callGuard {
	var symbols []*symbol
	for _, input := range m.Inputs[1:] {
		if call, ok := input.(*expr.Call); ok {
			input = call.Args[1]
		}
		if ref, ok := input.(*expr.Ref); ok {
			symbols = append(symbols, c.state(ref).sym)
		}
	}
	if len(symbols) == 0 {
		return nil
	}
	scale := m.Covered[1].(*expr.Call)
	first := c.rebuild(scale, []expr.Expr{scale.Callee, fused.Args[0], fused.Args[1]})
	second := c.rebuild(m.Covered[0], []expr.Expr{fused.Callee, first, fused.Args[2]})
	safe := func(f *frame) bool {
		for _, sym := range symbols {
			slot := f
			for slot != nil && slot.sym != sym {
				slot = slot.parent
			}
			if slot == nil {
				return false
			}
			value := slot.value
			if p, ok := value.(lang.PartialValue); ok {
				if len(p.Captures) != 1 {
					return false
				}
				value = p.Captures[0]
			}
			if _, ok := value.(int64); !ok {
				return false
			}
		}
		return true
	}
	return &callGuard{safe: safe, fallback: second}
}
