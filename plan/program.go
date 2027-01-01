package plan

import (
	"bytes"
	"fmt"
	"maps"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// Plan is an immutable executable expression and its declaration environment.
// It owns no lexical frames, prepared functions or compiler resolution caches.
type Plan struct {
	root       expr.Expr
	input      types.Type
	names      map[string]types.Type
	types      types.Resolver
	intrinsics types.CollectionView
	source     []byte
	cost       Cost
}

func (p *Plan) Root() expr.Expr       { return expr.Clone(p.root) }
func (p *Plan) Type() types.Type      { return p.root.Type() }
func (p *Plan) Metrics() lang.Metrics { return p.root.Metrics() }
func (p *Plan) Cost() Cost            { return p.cost }
func (p *Plan) SourceJSON() []byte    { return bytes.Clone(p.source) }
func (p *Plan) MarshalJSON() ([]byte, error) {
	if p == nil || p.root == nil {
		return nil, fmt.Errorf("nil plan")
	}
	tree, err := expr.NewTree(p.root)
	if err != nil {
		return nil, err
	}
	return expr.EncodeJSON(tree)
}

// Environment returns the schemas and finite intrinsic snapshot needed to
// prepare this plan. External schema maps are independent inspection copies.
func (p *Plan) Environment() exec.Environment {
	return exec.Environment{Input: p.input, Names: maps.Clone(p.names), Types: p.types, Intrinsics: p.intrinsics}
}

// Prepare delegates constructor evaluation and provider binding to exec.
func (p *Plan) Prepare(provider lang.Provider) (*Program, error) {
	env := p.Environment()
	env.Provider = provider
	program, err := exec.Prepare(p.root, env)
	if err != nil {
		return nil, err
	}
	return &Program{Program: program, plan: p}, nil
}

// Program adds planning diagnostics to an exec.Program. All evaluation is owned
// by exec; this wrapper preserves the compiler convenience API.
type Program struct {
	*exec.Program
	plan *Plan
}

func (p *Program) Cost() Cost         { return p.plan.Cost() }
func (p *Program) SourceJSON() []byte { return p.plan.SourceJSON() }

// Plan checks and optimizes source into a serializable intrinsic expression.
// It does not invoke intrinsic constructors or providers.
func (config Compiler) Plan(tree *expr.Tree, input types.Type, names map[string]types.Type) (*Plan, error) {
	return config.build(tree, input, names, true)
}

// Load checks a saved executable expression without running rewrite selection.
// Preparation remains an explicit, separate step.
func (config Compiler) Load(tree *expr.Tree, input types.Type, names map[string]types.Type) (*Plan, error) {
	if err := expr.Walk(tree.Root(), func(e expr.Expr) error {
		switch e.(type) {
		case *expr.Binary, *expr.Unary, *expr.Logical, *expr.Field, *expr.Filter, *expr.Projection, *expr.Pipeline:
			return fmt.Errorf("%s: source operation %T is not an executable expression", e.Origin(), e)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return config.build(tree, input, names, false)
}

// Compile is the convenience composition of Plan and Prepare.
func (config Compiler) Compile(tree *expr.Tree, input types.Type, names map[string]types.Type) (*Program, error) {
	plan, err := config.Plan(tree, input, names)
	if err != nil {
		return nil, err
	}
	return plan.Prepare(config.Provider)
}
