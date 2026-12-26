package ast

import (
	"context"
	"fmt"

	"github.com/koct9i/jel/types"
)

type Value = any
type Record = types.Record
type Array = types.Array

type symbol struct {
	name string
	typ  Type
}

type scope struct {
	resolver types.Resolver
	current  *symbol
	names    map[string]*symbol
}

type frame struct {
	parent *frame
	sym    *symbol
	value  Value
}

type executable interface {
	Expr
	resolve(scope) (Expr, error)
	check() (Type, error)
	eval(context.Context, *frame) (Value, error)
}

func resolve(e Expr, s scope) (Expr, error) {
	n, ok := e.(executable)
	if !ok {
		return nil, fmt.Errorf("%s: compilation is not implemented for %T", e.Origin(), e)
	}
	return n.resolve(s)
}

func check(e Expr) (Type, error) {
	t, err := e.(executable).check()
	if err == nil {
		e.setType(t)
	}
	return t, err
}

func evaluate(ctx context.Context, e Expr, f *frame) (Value, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return e.(executable).eval(ctx, f)
}

// readValue fetches scalars only when a reference or field is evaluated.
func readValue(ctx context.Context, v Value, pos string) (Value, error) {
	s, ok := types.AsScalar(v)
	if !ok {
		return v, nil
	}
	value, err := s.Get(ctx)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", pos, err)
	}
	return value, nil
}

// Program is a checked, immutable expression. Eval may be called concurrently
// with independent inputs. Host values and schemas must remain immutable while
// a program uses them.
type Program struct {
	root  executable
	scope scope
}

// Compile binds and checks a private copy of the tree. The execution subset is
// int64, String, Bool and null literals, references, Records, Arrays, one-layer
// field projection, Array and Map filters and projections, >= on Int or
// String, Boolean and/or/not, integer negation, type ascriptions and type
// values. Type names are resolved using the built-in environment.
//
// Pass NeverType to leave the root context undeclared. Input and external
// types must be non-nil. Eval requires every declared external name,
// even if the expression does not use it.
func (t *Tree) Compile(input Type, names map[string]Type) (*Program, error) {
	return t.CompileWithTypes(input, names, types.Resolver{})
}

// CompileWithTypes uses resolver for type annotations and type values.
// External variable names and type names have independent scopes.
func (t *Tree) CompileWithTypes(input Type, names map[string]Type, resolver types.Resolver) (*Program, error) {
	// Enforce the non-nil Type contract before reporting syntax or name errors.
	hasInput := input.Kind() != types.KindNever
	for _, typ := range names {
		typ.Kind()
	}
	if _, err := EncodeJSON(t); err != nil {
		return nil, err
	}
	s := scope{resolver: resolver, names: make(map[string]*symbol, len(names))}
	if hasInput {
		if err := input.Check(); err != nil {
			return nil, fmt.Errorf("input schema: %w", err)
		}
		s.current = &symbol{name: "$", typ: input}
	}
	for _, name := range sortedKeys(names) {
		if !ident(name) {
			return nil, fmt.Errorf("invalid external variable name %q", name)
		}
		if err := names[name].Check(); err != nil {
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

func (p *Program) Type() Type { return p.root.Type() }

// MarshalJSON emits syntax only, omitting symbols, checked types and operations.
func (p *Program) MarshalJSON() ([]byte, error) {
	if p == nil || p.root == nil {
		return nil, fmt.Errorf("nil program")
	}
	return EncodeJSON(&Tree{root: p.root})
}

// Eval validates declared inputs, then creates fresh bindings for one run.
func (p *Program) Eval(input Value, vars Record) (Value, error) {
	return p.EvalContext(context.Background(), input, vars)
}

// EvalContext passes ctx to store readers and stops on cancellation.
func (p *Program) EvalContext(ctx context.Context, input Value, vars Record) (Value, error) {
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
	return evaluate(ctx, p.root, f)
}
