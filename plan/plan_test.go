package plan_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/types"
)

// This adapter uses a small checked tree to exercise plan independently of
// Jel syntax, compilation and evaluation frames.
type expression struct {
	node    plan.Node[*expression]
	typ     types.Type
	value   int64
	source  *expression
	metrics exec.Metrics
}

func (e *expression) Origin() string        { return "test" }
func (e *expression) Type() types.Type      { return e.typ }
func (e *expression) Metrics() lang.Metrics { return e.metrics }
func (e *expression) Code() *lang.Code      { return e.node.Code.Clone() }

type tree struct{ kernels map[string]exec.CallFunc }

func (tree) Describe(e *expression) plan.Node[*expression] { return e.node }
func (t tree) Rebuild(e *expression, children []*expression, k *exec.Code, m exec.Metrics) *expression {
	if k != nil && k.Call == nil && k.Overload.Eval == nil && t.kernels[k.Kernel.Name] != nil {
		copy := *k
		copy.Call = t.kernels[k.Kernel.Name]
		k = &copy
	}
	out := *e
	out.node.Children, out.node.Code = slices.Clone(children), k
	if e.node.Application != nil {
		app := *e.node.Application
		app.Args = out.node.Children
		out.node.Application = &app
	}
	out.source, out.metrics = e, m
	return &out
}
func (t tree) Replace(m plan.Match[*expression], k *exec.Code, children []*expression) *expression {
	return t.Rebuild(m.Covered[0], children, k, exec.Metrics{})
}
func (tree) Simplify(e *expression, children []*expression) *expression {
	if e.node.Code == nil && len(children) == 1 && e.node.Reference == nil {
		return children[0]
	}
	if !slices.Equal(children, e.node.Children) {
		return tree{}.Rebuild(e, children, e.node.Code, e.metrics)
	}
	return e
}
func leaf(n int64) *expression {
	return &expression{typ: types.IntType, value: n, node: plan.Node[*expression]{Metrics: exec.Metrics{Work: 1}}}
}
func binary(t *testing.T, c lang.Resolver, op lang.Op, left, right *expression) *expression {
	t.Helper()
	k, err := c.Resolve(op, left.Type(), right.Type())
	if err != nil {
		t.Fatal(err)
	}
	args := []*expression{left, right}
	return &expression{typ: k.Result, node: plan.Node[*expression]{Code: k, Children: args, Application: &plan.Application[*expression]{Args: args, Static: true, Fused: true}}}
}
func evaluate(t *testing.T, e *expression) any {
	t.Helper()
	if e.node.Code == nil {
		return e.value
	}
	args := make([]any, len(e.node.Children))
	for i, child := range e.node.Children {
		args[i] = evaluate(t, child)
	}
	got, err := e.node.Code.Invoke(&exec.Run{Context: context.Background()}, exec.OperatorValue{Op: e.node.Code.Op}, args...)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestOverlappingRulesAndIndependentAdapter(t *testing.T) {
	checker := exec.Registry{}.Checker()
	a, b, c := leaf(4), leaf(2), leaf(3)
	product := binary(t, checker, lang.OpMul, a, b)
	root := binary(t, checker, lang.OpAdd, product, c)
	emitted := 0
	times := plan.Pattern{Op: lang.OpMul, Args: []plan.Pattern{{}, {}}}
	fused := plan.Rule[*expression]{Name: "multiply-add", Pattern: plan.Pattern{Op: lang.OpAdd, Args: []plan.Pattern{times, {}}},
		Kernel: func(m plan.Match[*expression]) (lang.Kernel, error) {
			emitted++
			return lang.Kernel{Name: "test.muladd"}, nil
		},
	}
	losing := fused
	losing.Name = "expensive"
	losing.Metrics.Work = 100
	losing.Kernel = func(plan.Match[*expression]) (lang.Kernel, error) {
		t.Fatal("bound a losing rule")
		return lang.Kernel{}, nil
	}
	adapter := tree{kernels: map[string]exec.CallFunc{"test.muladd": func(run *exec.Run, _ any, args []any) (any, error) {
		v, err := product.node.Code.Eval(run, args[0], args[1])
		if err != nil {
			return nil, err
		}
		return root.node.Code.Eval(run, v, args[2])
	}}}
	planner := plan.Planner[*expression]{Tree: adapter, CodeSource: checker, Rules: []plan.Rule[*expression]{losing, fused}}
	out, cost, err := planner.Rewrite(root)
	if err != nil {
		t.Fatal(err)
	}
	if out == root || out.node.Code.Form != "multiply-add" || len(out.node.Code.Children) != 2 || cost.Work != 3 || emitted != 1 || evaluate(t, out) != int64(11) {
		t.Fatal(out, cost, emitted)
	}
	if root.node.Code.Form != "native" || !reflect.DeepEqual(root.node.Children, []*expression{product, c}) {
		t.Fatal("changed checked source")
	}
}

func TestSimplificationKeepsBorrowedChildren(t *testing.T) {
	checker := exec.Registry{}.Checker()
	value := leaf(2)
	group := &expression{typ: types.IntType, node: plan.Node[*expression]{Children: []*expression{value}}}
	root := binary(t, checker, lang.OpAdd, group, leaf(3))
	out, _, err := (plan.Planner[*expression]{Tree: tree{}, CodeSource: checker}).Rewrite(root)
	if err != nil || evaluate(t, out) != int64(5) {
		t.Fatal(out, err)
	}
	if root.node.Children[0] != group || group.node.Children[0] != value {
		t.Fatal("mutated borrowed children during simplification")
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
	checker := exec.Registry{}.Checker()
	root := binary(t, checker, lang.OpAdd, leaf(1), leaf(2))
	failure := errors.New("cannot prepare")
	rule := plan.Rule[*expression]{Name: "custom", Pattern: plan.Pattern{Op: lang.OpAdd}, Kernel: func(plan.Match[*expression]) (lang.Kernel, error) { return lang.Kernel{}, failure }}
	adapter := tree{kernels: map[string]exec.CallFunc{"test.three": func(*exec.Run, any, []any) (any, error) { return int64(3), nil }}}
	planner := plan.Planner[*expression]{Tree: adapter, CodeSource: checker, Rules: []plan.Rule[*expression]{rule}}
	if _, _, err := planner.Rewrite(root); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	emitted := 0
	planner.Rules[0].Kernel = func(plan.Match[*expression]) (lang.Kernel, error) {
		return lang.Kernel{Name: "test.three"}, nil
	}
	planner.Rules[0].Emit = func(m plan.Match[*expression], k *exec.Code, args []*expression) *expression {
		emitted++
		return adapter.Replace(m, k, args)
	}
	out, _, err := planner.Rewrite(root)
	if err != nil || emitted != 1 || evaluate(t, out) != int64(3) {
		t.Fatal(out, err, emitted)
	}
}

type localCodeSource struct{}

func (localCodeSource) Candidates(k *lang.Code) []*lang.Code      { return []*lang.Code{k} }
func (localCodeSource) Fusion(string, ...*lang.Code) *lang.Fusion { return nil }

func TestPlannerAcceptsCodeSourceWithoutResolver(t *testing.T) {
	checker := exec.Registry{}.Checker()
	root := binary(t, checker, lang.OpAdd, leaf(1), leaf(2))
	out, _, err := (plan.Planner[*expression]{Tree: tree{}, CodeSource: localCodeSource{}}).Rewrite(root)
	if err != nil || evaluate(t, out) != int64(3) {
		t.Fatal(out, err)
	}
}

func TestElementCostUsesMetadataInsteadOfForm(t *testing.T) {
	for _, form := range []string{"custom", "ScaleShift", "array.compare"} {
		array := types.ArrayOf(types.FloatType)
		input := &expression{typ: array, node: plan.Node[*expression]{Stats: plan.Stats{Items: plan.Estimate{Value: 10, Source: plan.Exact}}}}
		code := &lang.Code{Form: form, Metrics: lang.Metrics{Traversals: 1}, ElementOps: 3}
		root := &expression{typ: array, node: plan.Node[*expression]{Code: code, Children: []*expression{input}}}
		var operations plan.Estimate
		_, _, err := (plan.Planner[*expression]{Tree: tree{}, CodeSource: localCodeSource{}, Trace: func(d plan.Decision) { operations = d.Local.ElementOps }}).Rewrite(root)
		if err != nil || !operations.Known() || operations.Value != 30 {
			t.Fatal(form, operations, err)
		}
	}
}
