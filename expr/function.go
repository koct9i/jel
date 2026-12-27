package expr

import (
	"fmt"
	"maps"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/types"
)

func (s scope) nested() scope {
	s.names = maps.Clone(s.names)
	return s
}

func (s scope) declare(p Parameter) (Parameter, *symbol, error) {
	sym := &symbol{name: "$" + p.Name, typ: types.UnresolvedType}
	if p.Type != nil {
		annotation, err := ResolveType(p.Type, s.resolver)
		if err != nil {
			return Parameter{}, nil, fmt.Errorf("%s: %w", p.Type.Origin(), err)
		}
		p.Type = annotation
		sym.typ = annotation.Resolved()
	}
	s.names[p.Name] = sym
	return p, sym, nil
}

func (n *Function) resolve(s scope) (Expr, error) {
	s = s.nested()
	out := at(n.origin, &Function{})
	seen := make(map[string]bool)
	for _, param := range n.Params {
		if seen[param.Name] {
			return nil, fmt.Errorf("%s: duplicate parameter $%s", n.origin, param.Name)
		}
		seen[param.Name] = true
		p, sym, err := s.declare(param)
		if err != nil {
			return nil, err
		}
		out.Params = append(out.Params, p)
		out.symbols = append(out.symbols, sym)
	}
	body, err := resolve(n.Body, s)
	if err != nil {
		return nil, err
	}
	out.Body = body
	return out, nil
}

func (n *Function) needsInputs() bool {
	for _, sym := range n.symbols {
		if sym.typ == types.UnresolvedType {
			return true
		}
	}
	return false
}

func (n *Function) check(c *Compiler) (Type, error) { return n.checkInputs(c, nil) }
func (n *Function) checkInputs(c *Compiler, inputs []Type) (Type, error) {
	params := make([]Type, len(n.Params))
	for i, sym := range n.symbols {
		if sym.typ == types.UnresolvedType {
			if len(inputs) != len(params) || inputs[i] == types.BlankType {
				return InvalidType, fmt.Errorf("%s: cannot infer parameter %s", n.origin, sym.name)
			}
			sym.typ = inputs[i]
		}
		params[i] = sym.typ
	}
	result, err := c.check(n.Body)
	if err != nil {
		return InvalidType, err
	}
	sig := types.Signature(params, result)
	if err := sig.Check(); err != nil {
		return InvalidType, err
	}
	n.setType(sig)
	return sig, nil
}

func (n *Function) eval(_ *exec.Run, outer *frame) (Value, error) {
	return exec.FunctionValue{Signature: n.Type().(*types.FunctionType), Apply: func(run *exec.Run, _ Value, args []Value) (Value, error) {
		if len(args) != len(n.symbols) {
			return nil, fmt.Errorf("expected %d arguments", len(n.symbols))
		}
		f := outer
		for i, sym := range n.symbols {
			f = &frame{parent: f, sym: sym, value: args[i]}
		}
		return evaluate(run, n.Body, f)
	}}, nil
}

func (n *Block) resolve(s scope) (Expr, error) {
	s = s.nested()
	out := at(n.origin, &Block{views: make([]*exec.Kernel, len(n.Bindings))})
	for _, b := range n.Bindings {
		x, err := resolve(b.Value, s)
		if err != nil {
			return nil, err
		}
		p, sym, err := s.declare(b.Parameter)
		if err != nil {
			return nil, err
		}
		out.Bindings = append(out.Bindings, Binding{Parameter: p, Value: x})
		out.symbols = append(out.symbols, sym)
	}
	result, err := resolve(n.Result, s)
	if err != nil {
		return nil, err
	}
	out.Result = result
	return out, nil
}

func (n *Block) check(c *Compiler) (Type, error) {
	for i, b := range n.Bindings {
		sym := n.symbols[i]
		var err error
		if b.Type != nil {
			n.views[i], err = c.ascribe(b.Value, sym.typ)
		} else if needsInputs(b.Value) {
			sym.pending = b.Value
		} else {
			sym.typ, err = c.check(b.Value)
		}
		if err != nil {
			return InvalidType, fmt.Errorf("%s: %s: %w", n.origin, sym.name, err)
		}
	}
	t, err := c.check(n.Result)
	if err != nil {
		return InvalidType, err
	}
	for _, sym := range n.symbols {
		if sym.typ == types.UnresolvedType {
			return InvalidType, fmt.Errorf("%s: cannot infer signature of %s", n.origin, sym.name)
		}
	}
	return t, nil
}

func (n *Block) eval(run *exec.Run, f *frame) (Value, error) {
	for i, b := range n.Bindings {
		v, err := evaluateView(run, b.Value, f, n.views[i])
		if err != nil {
			return nil, err
		}
		f = &frame{parent: f, sym: n.symbols[i], value: v}
	}
	return evaluate(run, n.Result, f)
}
