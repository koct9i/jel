package ast

import "fmt"

type Value = any
type Record map[string]Value
type Array []Value

type symbol struct {
	name string
	typ  *Type
}

type scope struct {
	current *symbol
	names   map[string]*symbol
}

type frame struct {
	parent *frame
	sym    *symbol
	value  Value
}

type executable interface {
	Expr
	resolve(scope) (Expr, error)
	check() (*Type, error)
	eval(*frame) (Value, error)
}

func resolve(e Expr, s scope) (Expr, error) {
	n, ok := e.(executable)
	if !ok {
		return nil, fmt.Errorf("%s: compilation is not implemented for %T", e.Origin(), e)
	}
	return n.resolve(s)
}

func check(e Expr) (*Type, error) {
	t, err := e.(executable).check()
	if err == nil {
		e.info().typ = t
	}
	return t, err
}

func evaluate(e Expr, f *frame) (Value, error) { return e.(executable).eval(f) }

// Program is a checked, immutable expression. Eval may be called concurrently
// with independent inputs. Host values and schemas must remain immutable while
// a program uses them.
type Program struct {
	root  executable
	scope scope
}

// Compile binds and checks a private copy of the tree. The execution subset is
// int64, String, Bool and null literals, references, Records, Arrays, one-layer
// field projection, Array filters and contextual projections, >= on Int or
// String, Boolean and/or/not, and integer negation. Other syntax returns an
// explicit unsupported-compilation error. Map algebra, calls, functions,
// bindings and type-expression resolution are left to subsequent stages.
//
// A nil input descriptor means no root context is declared. All declared
// external names are required by Eval, even if the expression does not use them.
func (t *Tree) Compile(input *Type, names map[string]*Type) (*Program, error) {
	if _, err := EncodeJSON(t); err != nil {
		return nil, err
	}
	s := scope{names: make(map[string]*symbol, len(names))}
	if input != nil {
		if err := validateType(input, 0); err != nil {
			return nil, fmt.Errorf("input schema: %w", err)
		}
		s.current = &symbol{name: "$", typ: input}
	}
	for _, name := range sortedKeys(names) {
		if !ident(name) {
			return nil, fmt.Errorf("invalid external variable name %q", name)
		}
		if err := validateType(names[name], 0); err != nil {
			return nil, fmt.Errorf("$%s: %w", name, err)
		}
		s.names[name] = &symbol{name: "$" + name, typ: names[name]}
	}
	root, err := resolve(t.root, s)
	if err != nil {
		return nil, err
	}
	if _, err := check(root); err != nil {
		return nil, err
	}
	return &Program{root: root.(executable), scope: s}, nil
}

func (p *Program) Type() *Type { return p.root.info().typ }

// MarshalJSON emits syntax only, omitting symbols, checked types and operations.
func (p *Program) MarshalJSON() ([]byte, error) {
	if p == nil || p.root == nil {
		return nil, fmt.Errorf("nil program")
	}
	return EncodeJSON(&Tree{root: p.root})
}

// Eval validates declared inputs, then creates fresh bindings for one run.
func (p *Program) Eval(input Value, vars Record) (Value, error) {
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
	return p.root.eval(f)
}
