package plan

import (
	"fmt"
	"maps"
	"slices"

	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// Compiler binds syntax, checks types, selects implementations and prepares a
// runnable program. Operations is required. A zero Types resolver uses built-ins.
type Compiler struct {
	Types        types.Resolver
	Operations   lang.Registry
	Provider     lang.Provider
	CallProvider lang.CallProvider
	Rewrites     []Rule[expr.Expr]
	Planning     Snapshot
	Estimate     func(Candidate[expr.Expr]) Cost
	Trace        func(Decision)
}

type symbol struct {
	name         string
	typ          types.Type
	pending      expr.Expr
	builtin      bool
	intrinsicMap bool
	value        any
}

type scope struct {
	resolver types.Resolver
	current  *symbol
	names    map[string]*symbol
}

func (s scope) nested() scope {
	s.names = maps.Clone(s.names)
	return s
}

// Binding and evaluation annotations belong to a compilation. Code is also
// exposed on the tree for inspection. This retains its bound
// identity for engine candidate lookup without exposing that identity to callers.
type annotation struct {
	code     *lang.Code
	sym      *symbol
	symbols  []*symbol
	item     *symbol
	views    []*lang.Code
	view     *lang.Code
	number   float64
	expanded expr.Expr
	value    any
	constant bool
	factory  bool
}

type compilation struct {
	Compiler
	checker      lang.Resolver
	codeSource   lang.CodeSource
	nodes        map[expr.Expr]*annotation
	builtins     map[string]*symbol
	intrinsics   map[string][]lang.Intrinsic
	codeTrees    map[*lang.Code]expr.Expr
	staticValues map[expr.Expr]staticValue
	fresh        int
	used         map[string]bool
}

func (c *compilation) state(e expr.Expr) *annotation {
	if a := c.nodes[e]; a != nil {
		return a
	}
	a := &annotation{code: e.Code()}
	if call, ok := e.(*expr.Call); ok {
		a.views = make([]*lang.Code, len(call.Args))
	}
	c.nodes[e] = a
	return a
}

func (c *compilation) setCode(e expr.Expr, code *lang.Code) {
	c.state(e).code = code
	e.SetCode(code)
}

func (c *compilation) rebuild(e expr.Expr, children []expr.Expr) expr.Expr {
	out := expr.Rebuild(e, children)
	a := *c.state(e)
	a.views = slices.Clone(a.views)
	c.nodes[out] = &a
	return out
}

// Compile uses built-in type names and the supplied operation registry.
// Input and external types must be non-nil. NeverType leaves $ unbound.
func Compile(tree *expr.Tree, input types.Type, names map[string]types.Type, operations lang.Registry) (*Program, error) {
	return (Compiler{Operations: operations}).Compile(tree, input, names)
}

// CompileWithTypes also accepts host type declarations and aliases.
func CompileWithTypes(tree *expr.Tree, input types.Type, names map[string]types.Type, resolver types.Resolver, operations lang.Registry) (*Program, error) {
	return (Compiler{Types: resolver, Operations: operations}).Compile(tree, input, names)
}

// Compile annotates private occurrences. Each call owns its scope, engine
// session, planning caches and runtime annotations. Compiler can be reused.
func (config Compiler) Compile(tree *expr.Tree, input types.Type, names map[string]types.Type) (*Program, error) {
	hasInput := input.Kind() != types.KindNever
	for _, typ := range names {
		typ.Kind()
	}
	syntax, err := expr.EncodeJSON(tree)
	if err != nil {
		return nil, err
	}
	s := scope{resolver: config.Types, names: make(map[string]*symbol, len(names))}
	if hasInput {
		if err := input.Check(); err != nil {
			return nil, fmt.Errorf("input schema: %w", err)
		}
		s.current = &symbol{name: "$", typ: input}
	}
	for _, name := range sortedKeys(names) {
		if !expr.ValidIdentifier(name) {
			return nil, fmt.Errorf("invalid external variable name %q", name)
		}
		if err := names[name].Check(); err != nil {
			return nil, fmt.Errorf("$%s: %w", name, err)
		}
		s.names[name] = &symbol{name: "$" + name, typ: names[name]}
	}
	if config.Operations == nil {
		return nil, fmt.Errorf("operation registry is required")
	}
	session := config.Operations.NewChecker()
	c := compilation{Compiler: config, checker: session, codeSource: session, nodes: make(map[expr.Expr]*annotation)}
	c.used = make(map[string]bool)
	for name := range names {
		c.used[name] = true
	}
	_ = expr.Walk(tree.Root(), func(e expr.Expr) error {
		switch n := e.(type) {
		case *expr.Ref:
			c.used[n.Name] = true
		case *expr.Function:
			for _, p := range n.Params {
				c.used[p.Name] = true
			}
		case *expr.Block:
			for _, b := range n.Bindings {
				c.used[b.Name] = true
			}
		}
		return nil
	})
	if err := c.schemaNames(input, names); err != nil {
		return nil, err
	}
	s.resolver = c.Types
	root, err := c.resolve(tree.Root(), s)
	if err != nil {
		return nil, err
	}
	if _, err := c.check(root); err != nil {
		return nil, err
	}
	root = c.expand(root)
	root, cost, err := c.rewrite(root, s)
	if err != nil {
		return nil, err
	}
	root, err = c.lower(root)
	if err != nil {
		return nil, err
	}
	if err := c.prepare(root); err != nil {
		return nil, err
	}
	if err := c.freezeIntrinsics(); err != nil {
		return nil, err
	}
	return c.program(root, s, syntax, cost), nil
}

func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
