package plan_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/types"
)

// This adapter has no dependency on the Jel codec or native engine bindings.
type expression struct {
	node    plan.Node[*expression]
	typ     types.Type
	value   int64
	source  *expression
	metrics lang.Metrics
	apply   lang.CallFunc
}

func (e *expression) Origin() string        { return "test" }
func (e *expression) Type() types.Type      { return e.typ }
func (e *expression) Metrics() lang.Metrics { return e.metrics }

type tree struct{}

func (tree) Describe(e *expression) plan.Node[*expression] { return e.node }
func (tree) Rebuild(e *expression, children []*expression, i *lang.Implementation, m lang.Metrics) *expression {
	out := *e
	out.node.Children, out.node.Implementation = slices.Clone(children), i
	if e.node.Application != nil {
		app := *e.node.Application
		app.Args = out.node.Children
		out.node.Application = &app
	}
	out.source, out.metrics = e, m
	return &out
}
func (t tree) Replace(m plan.Match[*expression], i *lang.Implementation, children []*expression) *expression {
	return t.Rebuild(m.Covered[0], children, i, lang.Metrics{})
}
func (t tree) Simplify(e *expression, children []*expression) *expression {
	if e.node.Implementation == nil && len(children) == 1 && e.node.Reference == nil {
		return children[0]
	}
	if !slices.Equal(children, e.node.Children) {
		return t.Rebuild(e, children, e.node.Implementation, e.metrics)
	}
	return e
}
func leaf(n int64) *expression {
	return &expression{typ: types.IntType, value: n, node: plan.Node[*expression]{Metrics: lang.Metrics{Work: 1}}}
}
func testImplementation(form string, op lang.Op, args []types.Type, apply lang.CallFunc) *lang.Implementation {
	fn := &expression{typ: types.Signature(append([]types.Type{op}, args...), types.IntType), apply: apply}
	return &lang.Implementation{Expr: fn, Form: form, Metrics: lang.Metrics{Work: 1}}
}
func binaryNode(op lang.Op, left, right *expression) *expression {
	args := []*expression{left, right}
	i := testImplementation("native", op, []types.Type{left.Type(), right.Type()}, func(_ *lang.Run, _ any, a []any) (any, error) {
		if op == lang.OpMul {
			return a[1].(int64) * a[2].(int64), nil
		}
		return a[1].(int64) + a[2].(int64), nil
	})
	return &expression{typ: types.IntType, node: plan.Node[*expression]{Implementation: i, Children: args, Application: &plan.Application[*expression]{Args: args, Static: true, Fused: true}}}
}
func evaluate(t *testing.T, e *expression) any {
	t.Helper()
	if e.node.Implementation == nil {
		return e.value
	}
	i := e.node.Implementation
	args := []any{lang.OperatorValue{Op: i.Callable().(*types.OperatorType)}}
	for _, child := range e.node.Children {
		args = append(args, evaluate(t, child))
	}
	v, err := i.Expr.(*expression).apply(&lang.Run{Context: context.Background()}, nil, args)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

type localImplementationSource struct{}

func (localImplementationSource) Candidates(i *lang.Implementation) ([]*lang.Implementation, error) {
	return []*lang.Implementation{i}, nil
}
func (localImplementationSource) Fusion(string, string, ...*lang.Implementation) *lang.Implementation {
	return nil
}
func TestOverlappingRulesAndIndependentAdapter(t *testing.T) {
	a, b, c := leaf(4), leaf(2), leaf(3)
	product := binaryNode(lang.OpMul, a, b)
	root := binaryNode(lang.OpAdd, product, c)
	emitted := 0
	fused := plan.Rule[*expression]{Name: "multiply-add", Pattern: plan.Pattern{Op: lang.OpAdd, Args: []plan.Pattern{{Op: lang.OpMul, Args: []plan.Pattern{{}, {}}}, {}}}, Select: func(m plan.Match[*expression]) (*lang.Implementation, error) {
		emitted++
		return testImplementation("multiply-add", lang.OpAdd, []types.Type{types.IntType, types.IntType, types.IntType}, func(_ *lang.Run, _ any, a []any) (any, error) { return a[1].(int64)*a[2].(int64) + a[3].(int64), nil }), nil
	}}
	losing := fused
	losing.Name = "expensive"
	losing.Metrics.Work = 100
	losing.Select = func(plan.Match[*expression]) (*lang.Implementation, error) {
		t.Fatal("selected a losing rule")
		return nil, nil
	}
	out, cost, err := (plan.Planner[*expression]{Tree: tree{}, Implementations: localImplementationSource{}, Rules: []plan.Rule[*expression]{losing, fused}}).Rewrite(root)
	if err != nil {
		t.Fatal(err)
	}
	if out == root || out.node.Implementation.Form != "multiply-add" || len(out.node.Children) != 3 || cost.Work != 3 || emitted != 1 || evaluate(t, out) != int64(11) {
		t.Fatal(out, cost, emitted)
	}
	if root.node.Implementation.Form != "native" || !reflect.DeepEqual(root.node.Children, []*expression{product, c}) {
		t.Fatal("changed checked source")
	}
}
func TestSimplificationKeepsBorrowedChildren(t *testing.T) {
	value := leaf(2)
	group := &expression{typ: types.IntType, node: plan.Node[*expression]{Children: []*expression{value}}}
	root := binaryNode(lang.OpAdd, group, leaf(3))
	out, _, err := (plan.Planner[*expression]{Tree: tree{}, Implementations: localImplementationSource{}}).Rewrite(root)
	if err != nil || evaluate(t, out) != int64(5) {
		t.Fatal(out, err)
	}
	if root.node.Children[0] != group || group.node.Children[0] != value {
		t.Fatal("mutated borrowed children")
	}
}
func TestPlanningBindingsStayLocal(t *testing.T) {
	producer := &expression{typ: types.ArrayOf(types.IntType), node: plan.Node[*expression]{Stats: plan.Stats{Items: plan.Estimate{Value: 8, Source: plan.Exact}}}}
	ref := &expression{typ: producer.Type(), node: plan.Node[*expression]{Reference: "local"}}
	block := &expression{typ: ref.Type(), node: plan.Node[*expression]{Children: []*expression{producer, ref}, Bindings: []any{"local"}, ResultChild: 2}}
	bindings := map[any]plan.Stats{"local": {Items: plan.Estimate{Value: 100, Source: plan.Observed}}}
	var sizes []plan.Estimate
	planner := plan.Planner[*expression]{Tree: tree{}, Bindings: bindings, Estimate: func(c plan.Candidate[*expression]) plan.Cost {
		if c.Expr == ref {
			sizes = append(sizes, c.Stats.Items)
		}
		return c.Local
	}}
	for range 2 {
		if _, _, err := planner.Rewrite(block); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(sizes, []plan.Estimate{{Value: 8, Source: plan.Exact}, {Value: 8, Source: plan.Exact}}) || bindings["local"].Items.Value != 100 {
		t.Fatal(sizes, bindings)
	}
}
func TestSelectedBuilderErrorsAndCustomEmission(t *testing.T) {
	root := binaryNode(lang.OpAdd, leaf(1), leaf(2))
	failure := errors.New("cannot prepare")
	rule := plan.Rule[*expression]{Name: "custom", Pattern: plan.Pattern{Op: lang.OpAdd}, Select: func(plan.Match[*expression]) (*lang.Implementation, error) { return nil, failure }}
	planner := plan.Planner[*expression]{Tree: tree{}, Implementations: localImplementationSource{}, Rules: []plan.Rule[*expression]{rule}}
	if _, _, err := planner.Rewrite(root); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	emitted := 0
	planner.Rules[0].Select = func(plan.Match[*expression]) (*lang.Implementation, error) {
		return testImplementation("three", lang.OpAdd, []types.Type{types.IntType, types.IntType}, func(*lang.Run, any, []any) (any, error) { return int64(3), nil }), nil
	}
	planner.Rules[0].Emit = func(m plan.Match[*expression], i *lang.Implementation, args []*expression) *expression {
		emitted++
		return tree{}.Replace(m, i, args)
	}
	out, _, err := planner.Rewrite(root)
	if err != nil || emitted != 1 || evaluate(t, out) != int64(3) {
		t.Fatal(out, err, emitted)
	}
}
func TestPlannerAcceptsImplementationsWithoutResolver(t *testing.T) {
	root := binaryNode(lang.OpAdd, leaf(1), leaf(2))
	out, _, err := (plan.Planner[*expression]{Tree: tree{}, Implementations: localImplementationSource{}}).Rewrite(root)
	if err != nil || evaluate(t, out) != int64(3) {
		t.Fatal(out, err)
	}
}
func TestElementCostUsesMetadataInsteadOfForm(t *testing.T) {
	for _, form := range []string{"custom", "ScaleShift", "array.compare"} {
		array := types.ArrayOf(types.FloatType)
		input := &expression{typ: array, node: plan.Node[*expression]{Stats: plan.Stats{Items: plan.Estimate{Value: 10, Source: plan.Exact}}}}
		i := &lang.Implementation{Expr: &expression{typ: types.Signature([]types.Type{types.UnitType}, array)}, Form: form, Metrics: lang.Metrics{Traversals: 1}, ElementOps: 3}
		root := &expression{typ: array, node: plan.Node[*expression]{Implementation: i, Children: []*expression{input}}}
		var operations plan.Estimate
		_, _, err := (plan.Planner[*expression]{Tree: tree{}, Implementations: localImplementationSource{}, Trace: func(d plan.Decision) { operations = d.Local.ElementOps }}).Rewrite(root)
		if err != nil || !operations.Known() || operations.Value != 30 {
			t.Fatal(form, operations, err)
		}
	}
}

type failingImplementationSource struct {
	localImplementationSource
	err error
}

func (s failingImplementationSource) Candidates(*lang.Implementation) ([]*lang.Implementation, error) {
	return nil, s.err
}
func TestImplementationSourceErrors(t *testing.T) {
	failure := errors.New("candidate could not be represented")
	root := binaryNode(lang.OpAdd, leaf(1), leaf(2))
	_, _, err := (plan.Planner[*expression]{Tree: tree{}, Implementations: failingImplementationSource{err: failure}}).Rewrite(root)
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
}
