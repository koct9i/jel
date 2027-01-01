package plan

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func (s scope) declare(p expr.Parameter) (expr.Parameter, *symbol, error) {
	sym := &symbol{name: "$" + p.Name, typ: types.UnresolvedType}
	if p.Type != nil {
		annotation, err := ResolveType(p.Type, s.resolver)
		if err != nil {
			return expr.Parameter{}, nil, fmt.Errorf("%s: %w", p.Type.Origin(), err)
		}
		p.Type, sym.typ = annotation, annotation.Resolved()
	}
	s.names[p.Name] = sym
	return p, sym, nil
}

// Qualified type declarations share the builtin namespace. Explicit context
// and lexical paths never participate in this lookup.
func builtinPath(e expr.Expr) (string, bool) {
	switch n := e.(type) {
	case *expr.Ref:
		return n.Name, n.Builtin
	case *expr.Field:
		if base, ok := builtinPath(n.Base); ok {
			return base + "." + n.Name, true
		}
	}
	return "", false
}

func (c *compilation) resolve(e expr.Expr, s scope) (expr.Expr, error) {
	var out expr.Expr
	a := &annotation{}
	switch n := e.(type) {
	case *expr.Number:
		if n.Text != "-0" && !strings.ContainsAny(n.Text, ".eE") {
			v, err := strconv.ParseInt(n.Text, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("%s: literal %s overflows int", n.Origin(), n.Text)
			}
			out = &expr.Integer{N: v}
		} else {
			v, err := strconv.ParseFloat(n.Text, 64)
			if err != nil {
				return nil, fmt.Errorf("%s: literal %s overflows float", n.Origin(), n.Text)
			}
			out, a.number = &expr.Number{Text: n.Text}, v
		}
	case *expr.Ref:
		sym := s.current
		if n.Builtin {
			var err error
			sym, err = c.builtin(n.Name)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", n.Origin(), err)
			}
			if sym == nil {
				return nil, fmt.Errorf("%s: unknown builtin %q", n.Origin(), n.Name)
			}
		} else if n.Name != "" {
			sym = s.names[n.Name]
			if sym == nil {
				var err error
				sym, err = c.builtin(n.Name)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", n.Origin(), err)
				}
			}
		}
		if sym == nil {
			return nil, fmt.Errorf("%s: undefined $%s", n.Origin(), n.Name)
		}
		out, a.sym = &expr.Ref{Name: n.Name, Builtin: n.Builtin}, sym
	case *expr.Function:
		s = s.nested()
		fn := &expr.Function{}
		seen := make(map[string]bool)
		contexts := 0
		for _, param := range n.Params {
			if seen[param.Name] {
				return nil, fmt.Errorf("%s: duplicate parameter $%s", n.Origin(), param.Name)
			}
			seen[param.Name] = true
			p, sym, err := s.declare(param)
			if err != nil {
				return nil, err
			}
			fn.Params, a.symbols = append(fn.Params, p), append(a.symbols, sym)
			if p.Context {
				contexts++
				s.current = sym
			}
		}
		if contexts > 1 {
			return nil, fmt.Errorf("%s: multiple context parameters", n.Origin())
		}
		body, err := c.resolve(n.Body, s)
		if err != nil {
			return nil, err
		}
		fn.Body, out = body, fn
	case *expr.Block:
		s = s.nested()
		block := &expr.Block{}
		a.views = make([]*lang.Implementation, len(n.Bindings))
		for _, b := range n.Bindings {
			if b.Context {
				return nil, fmt.Errorf("a block binding cannot bind the context")
			}
			x, err := c.resolve(b.Value, s)
			if err != nil {
				return nil, err
			}
			p, sym, err := s.declare(b.Parameter)
			if err != nil {
				return nil, err
			}
			block.Bindings = append(block.Bindings, expr.Binding{Parameter: p, Value: x})
			a.symbols = append(a.symbols, sym)
		}
		result, err := c.resolve(n.Result, s)
		if err != nil {
			return nil, err
		}
		block.Result, out = result, block
	case *expr.Filter, *expr.Projection:
		children := expr.Children(e)
		base, err := c.resolve(children[0], s)
		if err != nil {
			return nil, err
		}
		a.item = &symbol{name: "$", typ: types.UnresolvedType}
		s.current = a.item
		body, err := c.resolve(children[1], s)
		if err != nil {
			return nil, err
		}
		out = expr.Rebuild(e, []expr.Expr{base, body})
	case *expr.Pipeline:
		input, stages := n.Input, append([]expr.Expr(nil), n.Stages...)
		for {
			previous, ok := input.(*expr.Pipeline)
			if !ok {
				break
			}
			stages = append(append([]expr.Expr(nil), previous.Stages...), stages...)
			input = previous.Input
		}
		base, err := c.resolve(input, s)
		if err != nil {
			return nil, err
		}
		for i, stage := range stages {
			stages[i], err = c.resolve(stage, s)
			if err != nil {
				return nil, err
			}
		}
		out = &expr.Pipeline{Input: base, Stages: stages}
	case *expr.Ascription:
		x, err := c.resolve(n.Expr, s)
		if err != nil {
			return nil, err
		}
		typ, err := ResolveType(n.TypeExpr, s.resolver)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", n.Origin(), err)
		}
		out = &expr.Ascription{Expr: x, TypeExpr: typ}
	case expr.TypeExpr:
		t, err := ResolveType(n, s.resolver)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", n.Origin(), err)
		}
		return t, nil
	case *expr.Field:
		if name, ok := builtinPath(n); ok {
			if typ, err := s.resolver.Resolve(name); err == nil {
				value := typeAt(n.Origin(), &expr.TypeName{Name: name})
				value.SetResolved(typ)
				value.SetOriginal(e)
				return value, nil
			}
		}
		base, err := c.resolve(n.Base, s)
		if err != nil {
			return nil, err
		}
		out = &expr.Field{Base: base, Name: n.Name}
	case *expr.Integer, *expr.String, *expr.Boolean, *expr.Null, *expr.Unit, *expr.OperatorRef, *expr.Blank, *expr.Guard,
		*expr.ArrayExpr, *expr.TupleExpr, *expr.RecordExpr, *expr.Binary, *expr.Unary, *expr.Logical, *expr.Call, *expr.IntrinsicCall:
		children := expr.Children(e)
		for i, child := range children {
			x, err := c.resolve(child, s)
			if err != nil {
				return nil, err
			}
			children[i] = x
		}
		out = expr.Rebuild(e, children)
		if call, ok := out.(*expr.Call); ok {
			a.views = make([]*lang.Implementation, len(call.Args))
		}
		if call, ok := out.(*expr.IntrinsicCall); ok {
			a.views = make([]*lang.Implementation, len(call.Args))
		}
	default:
		return nil, fmt.Errorf("%s: compilation is not implemented for %T", e.Origin(), e)
	}
	out.SetOrigin(e.Origin())
	out.SetType(types.UnresolvedType)
	out.SetOriginal(e)
	out.SetMetrics(lang.Metrics{})
	c.nodes[out] = a
	return out, nil
}
