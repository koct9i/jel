package expr_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/generated"
	"github.com/koct9i/jel/types"
)

func compilePlan(t *testing.T, c expr.Compiler, tree *expr.Tree, input expr.Type) *expr.Program {
	t.Helper()
	p, err := c.Compile(tree, input, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRewriteFusion(t *testing.T) {
	tree := parse(t, "($ * 2) > 3")
	source := tree.Root().(*expr.Binary)
	input := source.Left.(*expr.Binary).Left
	wire := canonical(t, tree)
	p := compilePlan(t, expr.Compiler{}, tree, types.ArrayOf(types.IntType))
	plan, ok := p.Root().(*expr.Call)
	if !ok {
		t.Fatalf("expected fused call, got %T", p.Root())
	}
	k := plan.Kernel()
	if k.Form != "array.compare" || len(k.Children) != 2 || k.Children[0].Op != ">" || k.Children[1].Op != "*" || len(k.Args) != 3 {
		t.Fatal(k)
	}
	if !plan.Type().Equal(types.ArrayOf(types.BoolType)) || plan.Origin() != source.Origin() ||
		plan.Original() != source || plan.Args[0].Original() != input || plan.Args[2].Original() != source.Right {
		t.Fatal("lost source or result type")
	}
	if p.Metrics() != plan.Metrics() || p.Metrics().Traversals != 1 || p.Metrics().Allocations != 1 {
		t.Fatal(p.Metrics())
	}
	if source.Type() != types.UnresolvedType || source.Kernel() != nil || source.Original() != nil || canonical(t, tree) != wire {
		t.Fatal("changed syntax")
	}
	// Editing either the inspection tree or the source cannot modify a program.
	k.Children[0].Overload.Eval = nil
	plan.Args[0] = &expr.Null{}
	source.Right.(*expr.Integer).N = 99
	got, err := p.Eval(expr.Array{int64(1), int64(2)}, nil)
	if err != nil || !reflect.DeepEqual(got, expr.Array{false, true}) {
		t.Fatal(got, err)
	}
	if data, err := json.Marshal(p); err != nil || canonical(t, decode(t, string(data))) != wire {
		t.Fatal(string(data), err)
	}
}

func preferUnfused(c expr.Candidate) expr.Cost {
	if c.Form == "array.compare" {
		c.Local.Traversals = 3
	}
	return c.Local
}

func TestRewriteStoredArray(t *testing.T) {
	schema := types.ArrayOf(types.IntType)
	for _, source := range []string{"($ * 2) > 3", "(>)((*)($,2),3)"} {
		tree := parse(t, source)
		fused := compilePlan(t, expr.Compiler{}, tree, schema)
		regular := compilePlan(t, expr.Compiler{Estimate: preferUnfused}, tree, schema)
		if fused.Metrics().Traversals != 1 || regular.Metrics().Traversals != 2 {
			t.Fatal(fused.Metrics(), regular.Metrics())
		}
		for _, values := range [][]int64{nil, {1, 3}, {1, math.MaxInt64, 2}} {
			var previous string
			for _, p := range []*expr.Program{regular, fused} {
				reads := 0
				src, err := generated.NewArray(schema, len(values), func(_ context.Context, i int) (int64, error) { reads++; return values[i], nil })
				if err != nil {
					t.Fatal(err)
				}
				got, err := p.Eval(src, nil)
				if len(values) == 3 {
					if err == nil || !strings.Contains(err.Error(), "Array index 1") || reads != 2 {
						t.Fatal(got, err, reads)
					}
					if previous != "" && err.Error() != previous {
						t.Fatal(previous, err)
					}
					previous = err.Error()
					continue
				}
				if err != nil || reads != len(values) {
					t.Fatal(got, err, reads)
				}
				out := got.(store.Array[any])
				if !out.Type().Equal(fused.Type()) {
					t.Fatal(out.Type())
				}
				for i, v := range values {
					if x, err := out.At(t.Context(), i); err != nil || x != (v*2 > 3) {
						t.Fatal(x, err)
					}
				}
			}
		}
	}
}

func TestRewriteSafety(t *testing.T) {
	schema := types.ArrayOf(types.IntType)
	// The outer division can fail before an earlier pass would reach its error.
	p := compilePlan(t, expr.Compiler{}, parse(t, "($ * 2) / 0"), schema)
	if p.Metrics().Traversals != 2 {
		t.Fatal(p.Metrics())
	}
	if _, err := p.Eval(expr.Array{int64(1), int64(math.MaxInt64)}, nil); err == nil || !strings.Contains(err.Error(), "overflows") {
		t.Fatal(err)
	}
	tree := parse(t, "($ * 2) > $threshold")
	p, err := tree.Compile(schema, map[string]expr.Type{"threshold": types.IntType})
	if err != nil {
		t.Fatal(err)
	}
	read := false
	threshold, err := generated.NewScalar(types.IntType, func(context.Context) (int64, error) { read = true; return 0, nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Eval(expr.Array{int64(math.MaxInt64)}, expr.Record{"threshold": threshold}); err == nil || read {
		t.Fatal(read, err)
	}
	p = compilePlan(t, expr.Compiler{}, parse(t, "($ + 0) > 9007199254740992.0"), schema)
	if v, err := p.Eval(expr.Array{int64(9007199254740993)}, nil); err != nil || !reflect.DeepEqual(v, expr.Array{true}) {
		t.Fatal(v, err)
	}
}

func TestRewriteLocalChoice(t *testing.T) {
	tree := parse(t, `[$reduce([1,2],(+)), $reduce([1,2,3],(+)), $map([1.5],(*)(_,2))]`)
	c := expr.Compiler{Estimate: func(candidate expr.Candidate) expr.Cost {
		n, ok := candidate.Expr.(*expr.Call)
		if ok && n.Kernel() != nil {
			switch candidate.Form {
			case "ScaleArray":
				candidate.Local.Traversals = 2
			case "SumInt":
				if len(n.Args[0].(*expr.ArrayExpr).Items) == 2 {
					candidate.Local.Traversals = 2
				}
			}
		}
		return candidate.Local
	}}
	p := compilePlan(t, c, tree, types.NeverType)
	for i, n := range p.Root().(*expr.ArrayExpr).Items {
		if got := n.Kernel().Form; got != []string{"Reduce", "SumInt", "MapEach"}[i] {
			t.Fatal(i, got)
		}
	}
	if got, err := p.Eval(nil, nil); err != nil || !reflect.DeepEqual(got, expr.Array{int64(3), int64(6), expr.Array{3.0}}) {
		t.Fatal(got, err)
	}
}

func TestRewriteTreeCover(t *testing.T) {
	// The inner multiplication has a cheap implementation of its own. A
	// larger cover still matches the checked tree and pays only for leaves.
	x := exec.Var("X")
	leaf := expr.Pattern{Type: x}
	mul := expr.Pattern{Op: "*", Form: "native", Type: x, Args: []expr.Pattern{leaf, leaf}}
	fused := expr.Pattern{Op: "+", Type: x, Args: []expr.Pattern{mul, leaf}}
	calls := 0
	build := func(m expr.Match) (exec.CallFunc, error) {
		if m.Bindings["X"] != types.IntType || len(m.Inputs) != 3 {
			t.Fatal(m)
		}
		add, mul := m.Covered[0].Kernel(), m.Covered[1].Kernel()
		return func(run *exec.Run, _ any, args []any) (any, error) {
			calls++
			v, err := mul.Eval(run, args[0], args[1])
			if err != nil {
				return nil, err
			}
			return add.Eval(run, v, args[2])
		}, nil
	}
	cheap := expr.RewriteRule{Name: "times", Pattern: mul, Build: func(m expr.Match) (exec.CallFunc, error) {
		op := m.Covered[0].Kernel()
		return func(r *exec.Run, _ any, a []any) (any, error) { return op.Eval(r, a[0], a[1]) }, nil
	}}
	a := expr.RewriteRule{Name: "A", Pattern: fused, Build: build}
	b := expr.RewriteRule{Name: "B", Pattern: fused, Build: build}
	for index, rules := range [][]expr.RewriteRule{{a, b, cheap}, {cheap, b, a}} {
		seen := []string{}
		c := expr.Compiler{Rewrites: rules, CallProvider: callPlanner(func(k *exec.Kernel) (exec.CallFunc, bool) {
			seen = append(seen, k.Form)
			return nil, false
		})}
		p := compilePlan(t, c, parse(t, "[($ * 2) + 3, $ * 2, ($ * 2) + 3.5]"), types.IntType)
		if !reflect.DeepEqual(seen, []string{[]string{"A", "B"}[index], "times", "native", "times"}) {
			t.Fatal(seen)
		}
		items := p.Root().(*expr.ArrayExpr).Items
		if items[0].Metrics().Work != 3 || items[2].Kernel().Form != "native" {
			t.Fatal(items[0].Metrics())
		}
		if got, err := p.Eval(int64(4), nil); err != nil || !reflect.DeepEqual(got, expr.Array{int64(11), int64(8), 11.5}) {
			t.Fatal(got, err)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
}

func TestRewriteErrorsAndBoundaries(t *testing.T) {
	fail := errors.New("build failed")
	rule := expr.RewriteRule{Name: "custom", Pattern: expr.Pattern{Op: "+"}, Build: func(expr.Match) (exec.CallFunc, error) { return nil, fail }}
	for _, rules := range [][]expr.RewriteRule{{rule, rule}, {{Name: "invalid", Build: rule.Build, Pattern: expr.Pattern{Type: exec.Var("")}}}} {
		if _, err := (expr.Compiler{Rewrites: rules}).Compile(parse(t, "1"), types.NeverType, nil); err == nil {
			t.Fatal(rules)
		}
	}
	c := expr.Compiler{Rewrites: []expr.RewriteRule{rule}}
	if _, err := c.Compile(parse(t, "1 + 2"), types.NeverType, nil); !errors.Is(err, fail) || !strings.Contains(err.Error(), "1:3") {
		t.Fatal(err)
	}
	rule.Pattern = expr.Pattern{Args: []expr.Pattern{{Args: []expr.Pattern{{}, {}}}, {}}}
	c.Rewrites = []expr.RewriteRule{rule}
	// A rule cannot absorb a logical expression or a dynamic callee.
	for _, source := range []string{`$flag:=false; ($flag and (0=1/0)) = false`, `$f:=function($a,$b){$a+$b}; $f(1,2)+3`} {
		p := compilePlan(t, c, parse(t, source), types.NeverType)
		if _, err := p.Eval(nil, nil); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRewritePartialIdentity(t *testing.T) {
	x := exec.Var("X")
	matched := 0
	c := expr.Compiler{Rewrites: []expr.RewriteRule{
		{Name: "add", Pattern: expr.Pattern{Op: "+"}, Build: func(expr.Match) (exec.CallFunc, error) {
			t.Fatal("a partial is a distinct callable")
			return nil, nil
		}},
		{Name: "addPartial", Pattern: expr.Pattern{
			Callable: exec.Partial(exec.OperatorPattern("+"), exec.Blank(), x),
			Type:     x, Args: []expr.Pattern{{Type: x}},
		}, Build: func(m expr.Match) (exec.CallFunc, error) {
			matched++
			if m.Bindings["X"] != types.IntType {
				t.Fatal(m.Bindings)
			}
			return m.Covered[0].Kernel().Call, nil
		}},
	}}
	p := compilePlan(t, c, parse(t, "[(+)(_,2)(4), (+)(_,2)(4.5)]"), types.NeverType)
	if v, err := p.Eval(nil, nil); err != nil || matched != 1 || !reflect.DeepEqual(v, expr.Array{int64(6), 6.5}) {
		t.Fatal(v, matched, err)
	}
}

func TestRewriteInsideScopes(t *testing.T) {
	tree := parse(t, `$f := function($a: Array<Int>){($a * 2) > 3}; [[1, 2], [3]].($f($))`)
	p := compilePlan(t, expr.Compiler{}, tree, types.NeverType)
	source := tree.Root().(*expr.Block).Bindings[0].Value.(*expr.Function)
	fn := p.Root().(*expr.Block).Bindings[0].Value.(*expr.Function)
	if fn.Original() != source || fn.Body.Original() != source.Body || fn.Params[0].Type.Original() != source.Params[0].Type ||
		fn.Body.Kernel().Form != "array.compare" {
		t.Fatal("missing rewrite or original in function")
	}
	fn.Params[0].Type.(*expr.TypeApply).Args[0] = nil
	if p.Root().(*expr.Block).Bindings[0].Value.(*expr.Function).Params[0].Type.(*expr.TypeApply).Args[0] == nil {
		t.Fatal("inspection tree shares mutable type syntax")
	}
	if v, err := p.Eval(nil, nil); err != nil || !reflect.DeepEqual(v, expr.Array{expr.Array{false, true}, expr.Array{true}}) {
		t.Fatal(v, err)
	}
}
