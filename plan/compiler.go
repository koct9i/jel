package plan

import (
	"fmt"
	"maps"
	"slices"

	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// Compiler binds syntax, checks types and selects executable expressions.
// Compile also delegates preparation to exec. Operations is required; a zero
// Types resolver uses built-ins.
type Compiler struct {
	Types      types.Resolver
	Operations lang.Registry
	Provider   lang.Provider
	Rewrites   []Rule[expr.Expr]
	Planning   Snapshot
	Estimate   func(Candidate[expr.Expr]) Cost
	Trace      func(Decision)
}

type symbol struct {
	name         string
	typ          types.Type
	pending      expr.Expr
	builtin      bool
	intrinsicMap bool
	constant     bool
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

// Bindings and candidate facts belong to a compilation. Executable choices
// live in expression syntax, so programs retain no native binding objects.
type annotation struct {
	implementation *lang.Implementation
	sym            *symbol
	symbols        []*symbol
	item           *symbol
	views          []*lang.Implementation
	view           *lang.Implementation
	number         float64
	expanded       expr.Expr
	intrinsic      *lang.Intrinsic
	expected       types.Type
}

type compilation struct {
	Compiler
	checker             lang.Resolver
	implementations     lang.Implementations
	nodes               map[expr.Expr]*annotation
	builtins            map[string]*symbol
	intrinsics          map[string][]lang.Intrinsic
	implementationTrees map[*lang.Implementation]expr.Expr
	staticValues        map[expr.Expr]staticValue
	fresh               int
	used                map[string]bool
}

func (c *compilation) state(e expr.Expr) *annotation {
	if a := c.nodes[e]; a != nil {
		return a
	}
	a := &annotation{}
	if call, ok := e.(*expr.Call); ok {
		a.views = make([]*lang.Implementation, len(call.Args))
	}
	c.nodes[e] = a
	return a
}

func (c *compilation) setImplementation(e expr.Expr, implementation *lang.Implementation) {
	c.state(e).implementation = implementation
}

func (c *compilation) rebuild(e expr.Expr, children []expr.Expr) expr.Expr {
	out := expr.Rebuild(e, children)
	a := *c.state(e)
	a.views = slices.Clone(a.views)
	c.nodes[out] = &a
	return out
}

// Compile uses built-in type names and the supplied operation registry.
// A nil input schema leaves $ unbound. External types must be non-nil.
func Compile(tree *expr.Tree, input types.Type, names map[string]types.Type, operations lang.Registry) (*Program, error) {
	return (Compiler{Operations: operations}).Compile(tree, input, names)
}

// CompileWithTypes also accepts host type declarations and aliases.
func CompileWithTypes(tree *expr.Tree, input types.Type, names map[string]types.Type, resolver types.Resolver, operations lang.Registry) (*Program, error) {
	return (Compiler{Types: resolver, Operations: operations}).Compile(tree, input, names)
}

// build annotates private occurrences. Each call owns its scope, resolution
// session and planning caches. Compiler can be reused.
func (config Compiler) build(tree *expr.Tree, input types.Type, names map[string]types.Type, optimize bool) (*Plan, error) {
	hasInput := input != nil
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
	c := compilation{Compiler: config, nodes: make(map[expr.Expr]*annotation)}
	c.used = make(map[string]bool)
	for name := range names {
		c.used[name] = true
	}
	_ = expr.Walk(tree.Root(), func(e expr.Expr) error {
		switch n := e.(type) {
		case *expr.Ref:
			c.used[n.Name] = true
		case *expr.Func:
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
	session := config.Operations.NewChecker(c.Types)
	c.checker, c.implementations = session, session
	s.resolver = c.Types
	root, err := c.resolve(tree.Root(), s)
	if err != nil {
		return nil, err
	}
	if _, err := c.check(root); err != nil {
		return nil, err
	}
	root = c.expand(root)
	var cost Cost
	if optimize {
		root, cost, err = c.rewrite(root, s)
		if err != nil {
			return nil, err
		}
	}
	root, err = c.lower(root)
	if err != nil {
		return nil, err
	}
	if err := c.freezeIntrinsics(); err != nil {
		return nil, err
	}
	var intrinsics types.CollectionView
	if sym := c.builtins["intr"]; sym != nil {
		intrinsics, _ = sym.value.(types.CollectionView)
	}
	return &Plan{root: root, input: input, names: maps.Clone(names), types: c.Types, intrinsics: intrinsics, source: syntax, cost: cost}, nil
}

func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
