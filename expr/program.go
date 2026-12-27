package expr

import (
	"bytes"
	"context"
	"fmt"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/types"
)

type Value = any
type Record = types.Record
type Array = types.Array

type symbol struct {
	name    string
	typ     Type
	pending Expr
	builtin bool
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
	check(*Compiler) (Type, error)
	eval(*exec.Run, *frame) (Value, error)
}

func resolve(e Expr, s scope) (Expr, error) {
	n, ok := e.(executable)
	if !ok {
		return nil, fmt.Errorf("%s: compilation is not implemented for %T", e.Origin(), e)
	}
	out, err := n.resolve(s)
	if err == nil {
		out.info().original = e
	}
	return out, err
}

func (c *Compiler) check(e Expr) (Type, error) {
	t, err := e.(executable).check(c)
	if err == nil {
		e.setType(t)
	}
	return t, err
}

func evaluate(run *exec.Run, e Expr, f *frame) (Value, error) {
	if err := run.Context.Err(); err != nil {
		return nil, err
	}
	return e.(executable).eval(run, f)
}

// Program is a checked, immutable expression. Eval may be called concurrently
// with independent inputs. Host values and schemas must remain immutable while
// a program uses them.
type Program struct {
	root   executable
	scope  scope
	syntax []byte
	cost   Cost
}

// Compiler configures binding and planning. The zero value uses the built-in
// types and operations with local execution.
type Compiler struct {
	Types        types.Resolver
	Operations   exec.Registry
	Provider     exec.Provider
	CallProvider exec.CallProvider
	// Rewrites extends the built-in expression rules. Estimate can adjust
	// each candidate's local cost before the costs of its inputs are added.
	Rewrites []RewriteRule
	Planning PlanningSnapshot
	Estimate func(Candidate) Cost
	Trace    func(Decision)
	checker  *exec.Checker
}

// Compile binds and checks a private copy of the tree. The execution subset is
// Int, Float, String, Bool and null literals, references, Records, Arrays, one-layer
// field projection, Array and Map filters and projections, Int and Float
// arithmetic, comparisons, Boolean logic, type ascriptions, type values,
// lexical blocks, functions, operator values, calls and partial applications.
// Binary arithmetic and comparisons lift over one Array or Map layer.
// Unary operators also apply to Arrays.
// Type names are resolved using the built-in environment.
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
	return Compiler{Types: resolver}.Compile(t, input, names)
}

// Compile checks a private copy, rewrites it using estimated costs, then
// offers the selected applications to the optional provider.
func (c Compiler) Compile(t *Tree, input Type, names map[string]Type) (*Program, error) {
	// Enforce the non-nil Type contract before reporting syntax or name errors.
	hasInput := input.Kind() != types.KindNever
	for _, typ := range names {
		typ.Kind()
	}
	syntax, err := EncodeJSON(t)
	if err != nil {
		return nil, err
	}
	s := scope{resolver: c.Types, names: make(map[string]*symbol, len(names))}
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
	c.checker = c.Operations.Checker()
	root, err := resolve(t.root, s)
	if err != nil {
		return nil, err
	}
	if _, err := c.check(root); err != nil {
		return nil, err
	}
	root, cost, err := c.rewrite(root, s)
	if err != nil {
		return nil, err
	}
	if c.CallProvider == nil {
		c.CallProvider, _ = c.Provider.(exec.CallProvider)
	}
	if c.Provider != nil || c.CallProvider != nil {
		planned := map[*exec.Kernel]*exec.Kernel{}
		err := Walk(root, func(e Expr) error {
			var slots []**exec.Kernel
			switch n := e.(type) {
			case *Binary:
				slots = append(slots, &n.kernel)
			case *Call:
				slots = append(slots, &n.kernel)
				for i := range n.views {
					slots = append(slots, &n.views[i])
				}
			case *Ascription:
				slots = append(slots, &n.view)
			case *Block:
				for i := range n.views {
					slots = append(slots, &n.views[i])
				}
			}
			for _, slot := range slots {
				k := *slot
				if k == nil {
					continue
				}
				if plan, ok := planned[k]; ok {
					*slot = plan
					continue
				}
				plan, err := k.Plan(c.Provider, c.CallProvider)
				if err != nil {
					return fmt.Errorf("%s: %w", e.Origin(), err)
				}
				planned[k] = plan
				*slot = plan
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return &Program{root: root.(executable), scope: s, syntax: syntax, cost: cost}, nil
}

// Root returns an inspection copy of the rewritten tree. Original links
// point to caller-owned input syntax and are never followed by evaluation.
func (p *Program) Root() Expr            { return copyTree(p.root) }
func (p *Program) Metrics() exec.Metrics { return p.root.Metrics() }

// Cost reports the estimate for the selected plan under the compilation snapshot.
func (p *Program) Cost() Cost { return p.cost }

func (p *Program) Type() Type { return p.root.Type() }

// MarshalJSON emits syntax only, omitting symbols, checked types and operations.
func (p *Program) MarshalJSON() ([]byte, error) {
	if p == nil || p.root == nil {
		return nil, fmt.Errorf("nil program")
	}
	return bytes.Clone(p.syntax), nil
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
	return evaluate(&exec.Run{Context: ctx}, p.root, f)
}
